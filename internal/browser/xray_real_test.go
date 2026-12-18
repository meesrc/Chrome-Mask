package browser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ghostmask/ghostmask/internal/xray"
)

func xrayProcesses(t *testing.T) int {
	t.Helper()
	out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq xray.exe", "/NH").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(strings.ToLower(string(out)), "xray.exe")
}

// A real window through a real node: the page is on a host name that only the
// Xray server can resolve, so a request arriving at all went the whole way —
// browser, local Xray, the node — and not around it.
//
//	CM_DATA_ROOT="$PWD/build/bin/chrome-mask-data" go test ./internal/browser/ -run RealXrayLaunch -v
func TestRealXrayLaunch(t *testing.T) {
	root := os.Getenv("CM_DATA_ROOT")
	if root == "" || os.Getenv("OS") != "Windows_NT" {
		t.Skip("set CM_DATA_ROOT to the app's chrome-mask-data directory (Windows)")
	}
	withDataRoot(t, root)
	SetKernelPath(filepath.Join(root, customDirName))
	t.Cleanup(func() { SetKernelPath("") })
	xray.SetDir(filepath.Join(root, "xray"))
	if !xray.Installed() {
		t.Fatal("no Xray program under the data root")
	}

	hit := make(chan string, 4)
	web, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go http.Serve(web, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case hit <- r.Host + r.URL.Path:
		default:
		}
		fmt.Fprint(w, "<title>through xray</title>ok")
	}))
	defer web.Close()
	webPort := web.Addr().(*net.TCPAddr).Port

	l, _ := net.Listen("tcp", "127.0.0.1:0")
	nodePort := l.Addr().(*net.TCPAddr).Port
	l.Close()
	const name = "cm-xray-test.example"
	cfg, _ := json.Marshal(map[string]any{
		"dns": map[string]any{"hosts": map[string]any{name: "127.0.0.1"}},
		"inbounds": []any{map[string]any{"listen": "127.0.0.1", "port": nodePort, "protocol": "trojan",
			"settings": map[string]any{"clients": []any{map[string]any{"password": "pw"}}}}},
		"outbounds": []any{map[string]any{"protocol": "freedom", "settings": map[string]any{
			"domainStrategy": "UseIP",
			"finalRules":     []any{map[string]any{"action": "allow", "ip": []any{"127.0.0.0/8"}}}}}},
	})
	var srvOut bytes.Buffer
	srv := exec.Command(xray.BinaryPath(), "run", "-c", "stdin:")
	srv.Stdin = bytes.NewReader(cfg)
	srv.Stdout, srv.Stderr = &srvOut, &srvOut
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Process.Kill(); _ = srv.Wait() }()
	time.Sleep(1500 * time.Millisecond)
	before := xrayProcesses(t)

	p := sampleProfile()
	p.ID = "xray-real-test"
	p.UserDataDir = t.TempDir()
	p.Proxy = fmt.Sprintf("trojan://pw@127.0.0.1:%d?security=none", nodePort)
	p.StartURL = fmt.Sprintf("http://%s:%d/hit", name, webPort)
	if err := Launch(p); err != nil {
		t.Fatalf("launch: %v", err)
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = Stop(p.ID)
		}
	}()
	if n := xrayProcesses(t); n != before+1 {
		t.Errorf("xray processes while the window is open: %d, want %d", n, before+1)
	}
	select {
	case got := <-hit:
		t.Logf("the page was requested through the node: %s", got)
	case <-time.After(40 * time.Second):
		t.Fatalf("no request arrived through the node\nnode said:\n%s", srvOut.String())
	}

	if err := Stop(p.ID); err != nil {
		t.Fatalf("stop: %v", err)
	}
	stopped = true
	deadline := time.Now().Add(10 * time.Second)
	for xrayProcesses(t) != before && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	if n := xrayProcesses(t); n != before {
		t.Fatalf("the window's xray process outlived it: %d running, want %d", n, before)
	}
}
