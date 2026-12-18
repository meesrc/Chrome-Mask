package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/ghostmask/ghostmask/internal/logging"
	"github.com/ghostmask/ghostmask/internal/model"
	"github.com/ghostmask/ghostmask/internal/xray"
)

const nodeID = "0b1c2d3e-aaaa-4bbb-8ccc-123456789abc"

func vlessNode(host, name string) string {
	return "vless://" + nodeID + "@" + host + "?security=tls&type=ws&path=%2Fw#" + name
}

func vmessNode(host string, port int) string {
	b, _ := json.Marshal(map[string]any{"add": host, "port": port, "id": nodeID, "net": "tcp", "tls": "tls"})
	return "vmess://" + base64.StdEncoding.EncodeToString(b)
}

func TestXrayNodeInThePool(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()

	link := vlessNode("hk.example.com:443", "%E9%A6%99%E6%B8%AF")
	p, err := app.AddProxyParts("", "xray", " "+link+" ", "ignored", "ignored")
	if err != nil {
		t.Fatal(err)
	}
	if p.Type != "xray" || p.URL != link || p.Name != "香港" {
		t.Fatalf("%+v", p)
	}
	// The type picked in the form does not matter once a link is pasted.
	if q, err := app.AddProxyParts("mine", "http", vmessNode("9.9.9.9", 8443), "", ""); err != nil || q.Type != "xray" || q.Name != "mine" {
		t.Fatalf("%+v %v", q, err)
	}
	if q, err := app.AddProxy("", vmessNode("9.9.9.9", 8443), ""); err != nil || q.Name != "9.9.9.9:8443" {
		t.Fatalf("a node without a label is named after its server: %+v %v", q, err)
	}
	if _, err := app.AddProxyParts("", "xray", "vless://"+nodeID+"@nowhere", "", ""); err == nil ||
		!strings.Contains(err.Error(), "xrayLink") || strings.Contains(err.Error(), nodeID) {
		t.Fatalf("bad link: %v", err)
	}

	// Editing: a link that does not parse leaves the entry alone; a good one
	// repoints the windows that used the old node.
	if err := app.store.Put(&model.Profile{ID: "w1", Proxy: link}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateProxyParts(p.ID, "x", "xray", "trojan://", "", ""); err == nil {
		t.Fatal("a broken link was saved")
	}
	if got, _ := app.proxies.Get(p.ID); got.URL != link || got.Name != "香港" {
		t.Fatalf("a refused edit changed the entry: %+v", got)
	}
	next := "trojan://pw@jp.example.com:443#jp"
	res, err := app.UpdateProxyParts(p.ID, "", "xray", next, "", "")
	if err != nil || res.Synced != 1 || res.Proxy.Name != "jp" {
		t.Fatalf("%+v %v", res, err)
	}
	if w, _ := app.store.Get("w1"); w.Proxy != next {
		t.Fatal("the window still points at the old node")
	}
}

func TestBulkImportTakesShareLinks(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()
	r := app.ImportProxiesBulk(strings.Join([]string{
		vlessNode("a.example.com:443", "A"),
		vmessNode("1.1.1.1", 443) + " {备注}",
		"ss://not-a-node",
		"1.2.3.4:8080@u:p",
	}, "\n"))
	if r.Added != 3 || r.Skipped != 1 {
		t.Fatalf("%+v", r)
	}
	names := map[string]string{}
	for _, p := range app.proxies.List() {
		names[p.Name] = p.Type
	}
	if names["A"] != "xray" || names["备注"] != "xray" || names["1.2.3.4:8080"] != "http" {
		t.Fatalf("%v", names)
	}
}

func TestShareLinkNeverReachesTheLog(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()
	if err := app.SetLogEnabled(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logging.SetEnabled(false) })
	vmess := vmessNode("9.9.9.9", 443)
	blob := strings.TrimPrefix(vmess, "vmess://")
	app.JSLog("launch failed for " + vlessNode("a.example.com:443", "x"))
	app.JSLog(`proxy "` + vmess + `" refused`)
	app.JSLog("ss://" + base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:SsPass99@9.9.9.9:1")))
	app.JSLog("trojan://TrPass99@b.example.com:443?sni=b.example.com")
	if err := app.SetLogEnabled(false); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(logging.FileName)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{nodeID, blob, "TrPass99", base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:SsPass99@9.9.9.9:1"))} {
		if strings.Contains(string(b), secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
	if !strings.Contains(string(b), "vmess://***") {
		t.Errorf("expected the masked form in:\n%s", b)
	}
}

// CM_XRAY_DIR=<folder holding xray.exe> go test . -run RealXray -v
func TestRealXrayNodeIsTestedThroughXray(t *testing.T) {
	dir := os.Getenv("CM_XRAY_DIR")
	if dir == "" {
		t.Skip("set CM_XRAY_DIR to the folder holding the Xray program")
	}
	inTempWorkdir(t)
	app := NewApp()
	xray.SetDir(dir)

	lookup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ip":"203.0.113.7","country":"HK","city":"Hong Kong"}`)
	}))
	defer lookup.Close()
	old := ipCheckURL
	ipCheckURL = lookup.URL
	defer func() { ipCheckURL = old }()

	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cfg, _ := json.Marshal(map[string]any{
		"inbounds": []any{map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "trojan",
			"settings": map[string]any{"clients": []any{map[string]any{"password": "pw"}}}}},
		"outbounds": []any{map[string]any{"protocol": "freedom", "settings": map[string]any{
			"finalRules": []any{map[string]any{"action": "allow", "ip": []any{"127.0.0.0/8"}}}}}},
	})
	srv := exec.Command(xray.BinaryPath(), "run", "-c", "stdin:")
	srv.Stdin = bytes.NewReader(cfg)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Process.Kill(); _ = srv.Wait() }()
	time.Sleep(1500 * time.Millisecond)

	good := fmt.Sprintf("trojan://pw@127.0.0.1:%d?security=none#local", port)
	p, err := app.AddProxyParts("", "xray", good, "", "")
	if err != nil {
		t.Fatal(err)
	}
	res := app.TestProxyByID(p.ID)
	if !res.OK || res.IP != "203.0.113.7" || res.Country != "HK" {
		t.Fatalf("%+v", res)
	}
	if got, _ := app.proxies.Get(p.ID); !got.LastOK || got.LastIP != "203.0.113.7" {
		t.Fatalf("the result was not saved: %+v", got)
	}
	bad := app.TestProxy(fmt.Sprintf("trojan://wrong@127.0.0.1:%d?security=none", port))
	if bad.OK || !strings.Contains(bad.Error, "xrayNoReply") {
		t.Fatalf("a wrong password: %+v", bad)
	}
}
