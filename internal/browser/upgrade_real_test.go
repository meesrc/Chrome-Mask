package browser

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ghostmask/ghostmask/internal/fsutil"
	"github.com/ghostmask/ghostmask/internal/model"
)

// The page each window opens: it reports what a website would read, from the
// page and from a worker, and posts it back.
const upgradeProbePage = `<!doctype html><meta charset="utf-8"><title>probe</title><script>
(async () => {
  const r = {};
  try {
    const n = navigator;
    Object.assign(r, {ua: n.userAgent, platform: n.platform, language: n.language,
      languages: n.languages.join(","), hwc: n.hardwareConcurrency, mem: n.deviceMemory,
      touch: n.maxTouchPoints, vendor: n.vendor, pdf: n.pdfViewerEnabled, dnt: n.doNotTrack,
      tz: Intl.DateTimeFormat().resolvedOptions().timeZone,
      locale: Intl.DateTimeFormat().resolvedOptions().locale,
      screen: [screen.width, screen.height, screen.availWidth, screen.availHeight, screen.colorDepth].join("x"),
      dpr: devicePixelRatio});
    const h = await n.userAgentData.getHighEntropyValues(["platform","platformVersion","architecture",
      "bitness","model","uaFullVersion","fullVersionList"]);
    r.chPlatform = h.platform; r.chPlatformVersion = h.platformVersion; r.chArch = h.architecture;
    r.chBitness = h.bitness; r.chModel = h.model; r.chFull = h.uaFullVersion;
    r.chBrands = h.fullVersionList.map(b => b.brand + "/" + b.version).join(",");
    const gl = document.createElement("canvas").getContext("webgl");
    if (gl) { const d = gl.getExtension("WEBGL_debug_renderer_info");
      r.glVendor = d ? gl.getParameter(d.UNMASKED_VENDOR_WEBGL) : "";
      r.glRenderer = d ? gl.getParameter(d.UNMASKED_RENDERER_WEBGL) : ""; } else r.glVendor = "no webgl";
    const c = document.createElement("canvas"); c.width = 240; c.height = 60;
    const x = c.getContext("2d"); x.font = "18px Arial"; x.fillStyle = "#f60"; x.fillRect(10, 5, 60, 20);
    x.fillStyle = "#069"; x.fillText("Cwm fjordbank glyphs vext quiz", 4, 40);
    const buf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(c.toDataURL()));
    r.canvas = [...new Uint8Array(buf)].slice(0, 8).map(b => b.toString(16).padStart(2, "0")).join("");
    const w = new Worker(URL.createObjectURL(new Blob(["postMessage([navigator.userAgent, navigator.platform," +
      "navigator.language, navigator.hardwareConcurrency, navigator.deviceMemory," +
      "Intl.DateTimeFormat().resolvedOptions().timeZone])"])));
    const a = await new Promise(ok => { w.onmessage = e => ok(e.data); setTimeout(() => ok(["timeout"]), 5000); });
    r.workerUA = a[0]; r.worker = a.slice(1).join("|");
  } catch (e) { r.error = String(e); }
  fetch("/r", {method: "POST", body: JSON.stringify(r)});
})();
</script>`

// fieldsThatFollowTheKernel change on purpose when the kernel is upgraded: the
// version, and the canvas noise (030 changed how it is computed).
var fieldsThatFollowTheKernel = map[string]bool{"ua": true, "workerUA": true, "chFull": true, "chBrands": true, "canvas": true}

// TestRealKernelUpgrade takes a COPY of a user's data root, opens every profile
// with the old kernel, then twice with the new one, and compares what websites
// read. The proxy of every profile is replaced with a dead local port, so no
// page leaves the machine: restored tabs fail to load and logged-in sessions are
// never touched from a second place. Cookies are checked separately (they need
// the profile's DPAPI-sealed key).
//
//	CM_UPGRADE_ROOT=<copy>/chrome-mask-data CM_UPGRADE_FROM=chromium-kernel CM_UPGRADE_TO=chromium-kernel-159 \
//	  go test ./internal/browser/ -run RealKernelUpgrade -v -timeout 30m
//
// Never point it at the data the app is using: the launches write to it.
func TestRealKernelUpgrade(t *testing.T) {
	root := os.Getenv("CM_UPGRADE_ROOT")
	from, to := os.Getenv("CM_UPGRADE_FROM"), os.Getenv("CM_UPGRADE_TO")
	if root == "" || from == "" || to == "" || os.Getenv("OS") != "Windows_NT" {
		t.Skip("set CM_UPGRADE_ROOT (a copy of chrome-mask-data), CM_UPGRADE_FROM and CM_UPGRADE_TO (Windows)")
	}
	root, _ = filepath.Abs(root)
	withDataRoot(t, root)
	t.Cleanup(func() { SetKernelPath("") })

	raw, err := os.ReadFile(filepath.Join(root, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	var profiles map[string]*model.Profile
	if err := json.Unmarshal(fsutil.TrimBOM(raw), &profiles); err != nil {
		t.Fatalf("profiles.json (an encrypted one is not supported here): %v", err)
	}
	ids := make([]string, 0, len(profiles))
	for id := range profiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	results := make(chan map[string]any, 1)
	web, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go http.Serve(web, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var m map[string]any
			b, _ := io.ReadAll(r.Body)
			if json.Unmarshal(b, &m) == nil {
				select {
				case results <- m:
				default:
				}
			}
			return
		}
		switch r.URL.Path {
		case "/set", "/get":
			fmt.Fprint(w, `<script>if(location.pathname=="/set")document.cookie="cm_session=1; path=/";`+
				`fetch("/r",{method:"POST",body:JSON.stringify({cookie:document.cookie})})</script>`)
		default:
			fmt.Fprint(w, upgradeProbePage)
		}
	}))
	defer web.Close()
	dead, _ := net.Listen("tcp", "127.0.0.1:0") // accepts nothing useful: nothing reads it
	defer dead.Close()

	// One launch: the kernel chosen, the profile pointed inside the copy and
	// offline, a fresh probe address so the restored session never already
	// holds it.
	run := func(id, kernel string, n int) (map[string]any, error) {
		SetKernelPath(filepath.Join(root, kernel))
		p := *profiles[id]
		p.UserDataDir = filepath.Join(root, "user-data", id)
		p.Proxy = "http://" + dead.Addr().String()
		p.StartURL = fmt.Sprintf("http://127.0.0.1:%d/probe?%s-%d", web.Addr().(*net.TCPAddr).Port, kernel, n)
		select {
		case <-results:
		default:
		}
		if err := Launch(&p); err != nil {
			return nil, err
		}
		defer func() {
			if err := Stop(id); err != nil {
				t.Errorf("%s: stop: %v", id, err)
			}
		}()
		select {
		case m := <-results:
			return m, nil
		case <-time.After(60 * time.Second):
			return nil, fmt.Errorf("the probe page never reported")
		}
	}

	// CM_UPGRADE_PLAIN=1: open each profile once with the new kernel exactly as
	// the app would — its own start page, no probe — then quit. What the cookie
	// check should look at: a start address on the command line changes what a
	// browser does with the previous session.
	// CM_UPGRADE_SESSION=<profile id>: does a session cookie (no expiry) set
	// under the new kernel survive the next restart of that kernel? 151 keeps
	// them across --restore-last-session restarts, as Chrome does with
	// "continue where you left off".
	if id := os.Getenv("CM_UPGRADE_SESSION"); id != "" {
		SetKernelPath(filepath.Join(root, to))
		base := fmt.Sprintf("http://127.0.0.1:%d/", web.Addr().(*net.TCPAddr).Port)
		for i, page := range []string{"set", "get"} {
			p := *profiles[id]
			p.UserDataDir = filepath.Join(root, "user-data", id)
			p.Proxy = "http://" + dead.Addr().String()
			p.StartURL = fmt.Sprintf("%s%s?%d", base, page, time.Now().UnixNano())
			select {
			case <-results:
			default:
			}
			if err := Launch(&p); err != nil {
				t.Fatal(err)
			}
			m := <-results
			time.Sleep(2 * time.Second)
			if err := Stop(id); err != nil {
				t.Fatal(err)
			}
			t.Logf("launch %d (%s): document.cookie = %q", i+1, page, m["cookie"])
		}
		return
	}

	if os.Getenv("CM_UPGRADE_PLAIN") == "1" {
		SetKernelPath(filepath.Join(root, to))
		for _, id := range ids {
			p := *profiles[id]
			p.UserDataDir = filepath.Join(root, "user-data", id)
			p.Proxy = "http://" + dead.Addr().String()
			if err := Launch(&p); err != nil {
				t.Errorf("%s %q: %v", id, p.Name, err)
				continue
			}
			time.Sleep(8 * time.Second)
			if err := Stop(id); err != nil {
				t.Errorf("%s: stop: %v", id, err)
			}
		}
		return
	}

	for _, id := range ids {
		name := profiles[id].Name
		before, err := run(id, from, 1)
		if err != nil {
			t.Logf("%s %q: old kernel: %v", id, name, err)
		}
		after, err := run(id, to, 1)
		if err != nil {
			t.Errorf("%s %q: new kernel, first launch: %v", id, name, err)
			continue
		}
		again, err := run(id, to, 2)
		if err != nil {
			t.Errorf("%s %q: new kernel, second launch: %v", id, name, err)
			continue
		}
		if e, ok := after["error"]; ok {
			t.Errorf("%s %q: the probe failed: %v", id, name, e)
		}
		if after["workerUA"] != after["ua"] {
			t.Errorf("%s %q: a worker sees another UA: %v", id, name, after["workerUA"])
		}
		for k, v := range after {
			if fmt.Sprint(again[k]) != fmt.Sprint(v) {
				t.Errorf("%s %q: %s differs between two launches of the new kernel: %v / %v", id, name, k, v, again[k])
			}
		}
		var changed []string
		for k, v := range before {
			if fmt.Sprint(after[k]) != fmt.Sprint(v) {
				line := fmt.Sprintf("%s: %v -> %v", k, v, after[k])
				if !fieldsThatFollowTheKernel[k] {
					t.Errorf("%s %q: %s", id, name, line)
				}
				changed = append(changed, line)
			}
		}
		t.Logf("%s %q: new kernel %v / %v / %v / tz %v / %v cores / mem %v / screen %v / gl %v\n  changed: %s",
			id, name, after["chFull"], after["chPlatform"], after["platform"], after["tz"], after["hwc"],
			after["mem"], after["screen"], after["glRenderer"], strings.Join(changed, "; "))
	}
}
