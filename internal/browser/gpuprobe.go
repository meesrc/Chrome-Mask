package browser

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ghostmask/ghostmask/internal/fsutil"
)

// Spoofing a discrete GPU is only safe when the host actually has one.
//
// The kernel replaces the WebGL vendor/renderer STRINGS from the --fingerprint
// seed, but every measurable capability — MAX_TEXTURE_SIZE, the extension list,
// shader precision, sample counts — still comes from the real driver. Measured
// on a VMware host with no GPU: the browser claimed "NVIDIA GeForce RTX 4080"
// while all 19 capability parameters were byte-identical to Microsoft Basic
// Render Driver (WARP software rendering). Detectors compare exactly that, and
// browserscan flags it.
//
// So: on a machine with a real GPU, spoof. On a machine without one, do not —
// a claimed RTX with software-renderer limits is a louder signal than honestly
// reporting the software renderer.
//
// The check has to ask the browser rather than the OS. This host DOES enumerate
// a display adapter ("VMware SVGA 3D"), yet ANGLE still falls back to WARP, so
// a WMI/registry lookup would answer the wrong question. What matters is what
// ANGLE ends up using, and only the kernel knows that.

// softwareRenderers matches the renderer strings ANGLE reports when nothing is
// accelerating it. Substring match, case-insensitive.
var softwareRenderers = []string{
	"microsoft basic render",  // WARP, the Windows software rasterizer
	"swiftshader",             // Chromium's own software GL
	"llvmpipe", "softpipe",    // Mesa software paths
	"vmware svga", "virtualbox", "qemu", "virgl", // paravirtual adapters
	"generic renderer",
}

// gpuVerdict is cached on disk: probing costs a browser launch (~2s) and the
// answer only changes when the machine or its drivers do.
type gpuVerdict struct {
	// Renderer is the host's true UNMASKED_RENDERER_WEBGL, read with GPU
	// spoofing turned off. Kept for the settings page and for diagnosing a
	// verdict that looks wrong.
	Renderer string `json:"renderer"`
	// Accelerated is false when the string matched a software renderer, or when
	// no WebGL context could be created at all.
	Accelerated bool `json:"accelerated"`
	// Binary is the kernel the probe ran against. A different kernel can reach
	// a different conclusion (different ANGLE defaults), so the cache is keyed
	// by it.
	Binary  string    `json:"binary"`
	ProbedAt time.Time `json:"probedAt"`
}

var gpuCache struct {
	mu sync.Mutex
	v  *gpuVerdict
}

const gpuProbeFile = "gpu-probe.json"

// HostGPUAccelerated reports whether WebGL on this machine is hardware
// accelerated. The first call launches the kernel once; later calls read a
// cached answer. Returns true on any failure to probe: spoofing is the normal
// behaviour, and a probe that could not run is not evidence against it.
func HostGPUAccelerated() bool {
	v := hostGPUVerdict()
	if v == nil {
		return true
	}
	return v.Accelerated
}

// HostGPURenderer returns the host's true renderer string, or "" if unprobed.
func HostGPURenderer() string {
	if v := hostGPUVerdict(); v != nil {
		return v.Renderer
	}
	return ""
}

func hostGPUVerdict() *gpuVerdict {
	gpuCache.mu.Lock()
	defer gpuCache.mu.Unlock()
	if gpuCache.v != nil {
		return gpuCache.v
	}

	bin := selectedBinaryPath()
	if bin == "" {
		return nil
	}
	path := filepath.Join(dataRoot, gpuProbeFile)
	if b, err := os.ReadFile(path); err == nil {
		var v gpuVerdict
		if json.Unmarshal(fsutil.TrimBOM(b), &v) == nil && v.Binary == bin {
			gpuCache.v = &v
			return gpuCache.v
		}
	}

	v := probeHostGPU(bin)
	if v == nil {
		return nil
	}
	if b, err := json.MarshalIndent(v, "", "  "); err == nil {
		_ = fsutil.WriteFileAtomic(path, b, 0o644)
	}
	gpuCache.v = v
	return gpuCache.v
}

// probeRendererRE pulls the renderer out of the probe page's output.
var probeRendererRE = regexp.MustCompile(`CMGPU:([^<\n]*)`)

// probeHostGPU launches the kernel once, with GPU spoofing explicitly OFF, and
// reads back the real renderer string.
func probeHostGPU(bin string) *gpuVerdict {
	dir, err := os.MkdirTemp("", "cm-gpu-probe-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)

	page := filepath.Join(dir, "probe.html")
	const html = `<html><body><script>
var c=document.createElement('canvas'),g=null;
try{g=c.getContext('webgl2')||c.getContext('webgl');}catch(e){}
var s='none';
if(g){var d=g.getExtension('WEBGL_debug_renderer_info');
 s=d?g.getParameter(d.UNMASKED_RENDERER_WEBGL):g.getParameter(g.RENDERER);}
document.title='CMGPU:'+s;document.body.textContent='CMGPU:'+s;
</script></body></html>`
	if err := os.WriteFile(page, []byte(html), 0o644); err != nil {
		return nil
	}

	// Hard deadline: this runs on the launch path, and a kernel that hangs must
	// never wedge a profile launch. Without it cmd.Output() waits forever — it
	// did, once.
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	// --disable-spoofing=gpu is the whole point: we want the host's truth, not
	// the seed-derived lie the profile would normally get.
	cmd := exec.CommandContext(ctx, bin,
		"--headless", "--disable-spoofing=gpu", "--dump-dom",
		"--virtual-time-budget=4000",
		"--no-first-run", "--no-default-browser-check",
		"--user-data-dir="+filepath.Join(dir, "ud"),
		"file:///"+filepath.ToSlash(page),
	)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		log.Printf("gpu probe timed out; assuming a real GPU and leaving spoofing on")
		return nil
	}
	if err != nil && len(out) == 0 {
		log.Printf("gpu probe failed: %v", err)
		return nil
	}
	m := probeRendererRE.FindSubmatch(out)
	if m == nil {
		log.Printf("gpu probe produced no renderer string")
		return nil
	}
	renderer := strings.TrimSpace(string(m[1]))

	v := &gpuVerdict{
		Renderer:    renderer,
		Accelerated: isAcceleratedRenderer(renderer),
		Binary:      bin,
		ProbedAt:    time.Now(),
	}
	log.Printf("gpu probe: renderer=%q accelerated=%v", v.Renderer, v.Accelerated)
	return v
}

// isAcceleratedRenderer decides the verdict from the renderer string. "none"
// means no WebGL context at all, which is even worse than software rendering.
func isAcceleratedRenderer(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	if l == "" || l == "none" {
		return false
	}
	for _, sw := range softwareRenderers {
		if strings.Contains(l, sw) {
			return false
		}
	}
	return true
}

// ResetGPUProbe drops the cached verdict so the next call re-probes. Used when
// the kernel selection changes — a different build can reach a different
// answer.
func ResetGPUProbe() {
	gpuCache.mu.Lock()
	gpuCache.v = nil
	gpuCache.mu.Unlock()
}
