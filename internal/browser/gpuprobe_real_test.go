package browser

import (
	"os"
	"path/filepath"
	"testing"
)

// Opt-in: probes the kernel actually installed under a real data root, so it
// answers "what does WebGL do on THIS machine" rather than exercising the
// string matching. Run with:
//
//	CM_DATA_ROOT="$PWD/build/bin/chrome-mask-data" go test ./internal/browser/ -run RealGPUProbe -v
func TestRealGPUProbe(t *testing.T) {
	root := os.Getenv("CM_DATA_ROOT")
	if root == "" {
		t.Skip("set CM_DATA_ROOT to probe the real install")
	}
	SetDataRoot(root)
	SetKernelPath(filepath.Join(root, "chromium-kernel"))
	ResetGPUProbe()

	renderer := HostGPURenderer()
	accel := HostGPUAccelerated()
	t.Logf("host renderer = %q", renderer)
	t.Logf("hardware accelerated = %v", accel)
	if renderer == "" {
		t.Fatal("probe produced no renderer string — the kernel could not be launched")
	}
	// Whatever the verdict, it must agree with the classifier; a mismatch means
	// the cache and the rule drifted apart.
	if accel != isAcceleratedRenderer(renderer) {
		t.Errorf("verdict %v disagrees with classification of %q", accel, renderer)
	}
}
