package xray

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const uuid = "b831381d-6324-4d53-ad4f-8cda48b30811"

func vmessLink(m map[string]any) string {
	b, _ := json.Marshal(m)
	return "vmess://" + base64.StdEncoding.EncodeToString(b)
}

func outboundOf(t *testing.T, link string) map[string]any {
	t.Helper()
	n, err := Parse(link)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	b, err := n.Config(1080)
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Inbounds  []map[string]any `json:"inbounds"`
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c.Inbounds[0]["listen"] != "127.0.0.1" {
		t.Fatal("the local listener must not be reachable from other machines")
	}
	return c.Outbounds[0]
}

func at(m map[string]any, path ...string) any {
	var cur any = m
	for _, k := range path {
		switch v := cur.(type) {
		case map[string]any:
			cur = v[k]
		case []any:
			cur = v[0].(map[string]any)[k]
		default:
			return nil
		}
	}
	return cur
}

func TestParseVLESSReality(t *testing.T) {
	link := "vless://" + uuid + "@example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.site.test&fp=firefox&pbk=PUBKEY&sid=ab12&spx=%2Fx&type=tcp#%E9%A6%99%E6%B8%AF%2001"
	n, err := Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if n.Protocol != "vless" || n.Name != "香港 01" || n.HostPort() != "example.com:443" {
		t.Fatalf("%+v", n)
	}
	o := outboundOf(t, link)
	for path, want := range map[string]any{
		"settings/vnext/users/id":                    uuid,
		"settings/vnext/users/flow":                  "xtls-rprx-vision",
		"streamSettings/security":                    "reality",
		"streamSettings/realitySettings/serverName":  "www.site.test",
		"streamSettings/realitySettings/publicKey":   "PUBKEY",
		"streamSettings/realitySettings/shortId":     "ab12",
		"streamSettings/realitySettings/fingerprint": "firefox",
		"streamSettings/realitySettings/spiderX":     "/x",
	} {
		if got := at(o, strings.Split(path, "/")...); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
}

func TestParseVLESSEncryptionAndPostQuantumKey(t *testing.T) {
	o := outboundOf(t, "vless://"+uuid+"@1.2.3.4:443?encryption=mlkem768x25519plus.native.0rtt.KEY&security=reality&sni=a.example.org&pbk=PUBKEY&pqv=VERIFYKEY&type=tcp&headerType=none")
	if got := at(o, "settings", "vnext", "users", "encryption"); got != "mlkem768x25519plus.native.0rtt.KEY" {
		t.Fatalf("encryption %v", got)
	}
	if got := at(o, "streamSettings", "realitySettings", "mldsa65Verify"); got != "VERIFYKEY" {
		t.Fatalf("mldsa65Verify %v", got)
	}
}

func TestParseTrojanDefaultsToTLS(t *testing.T) {
	o := outboundOf(t, "trojan://p%40ss%3Aword@node.example.net:8443?type=ws&host=cdn.example.net&path=%2Fray#n")
	if got := at(o, "settings", "servers", "password"); got != "p@ss:word" {
		t.Fatalf("password %v", got)
	}
	if at(o, "streamSettings", "security") != "tls" {
		t.Fatal("trojan without a security parameter is TLS")
	}
	if got := at(o, "streamSettings", "tlsSettings", "serverName"); got != "cdn.example.net" {
		t.Fatalf("sni %v", got)
	}
	if at(o, "streamSettings", "wsSettings", "path") != "/ray" || at(o, "streamSettings", "wsSettings", "host") != "cdn.example.net" {
		t.Fatalf("ws %v", at(o, "streamSettings", "wsSettings"))
	}
}

func TestParseVMess(t *testing.T) {
	// Port as a number in one, a string in the other: both are in circulation.
	for _, port := range []any{443, "443"} {
		link := vmessLink(map[string]any{"v": "2", "ps": "节点", "add": "1.2.3.4", "port": port, "id": uuid,
			"aid": 0, "net": "grpc", "path": "svc", "tls": "tls", "sni": "a.example.com", "alpn": "h2,http/1.1"})
		n, err := Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		if n.Name != "节点" || n.HostPort() != "1.2.3.4:443" {
			t.Fatalf("%+v", n)
		}
		o := outboundOf(t, link)
		if at(o, "streamSettings", "grpcSettings", "serviceName") != "svc" ||
			at(o, "streamSettings", "tlsSettings", "serverName") != "a.example.com" ||
			at(o, "settings", "vnext", "users", "security") != "auto" {
			t.Fatalf("%v", o)
		}
	}
	// URL-safe alphabet without padding.
	raw, _ := json.Marshal(map[string]any{"add": "h.example.com", "port": "80", "id": uuid, "net": "ws", "path": "/?ed=2048"})
	if _, err := Parse("vmess://" + base64.RawURLEncoding.EncodeToString(raw)); err != nil {
		t.Fatalf("url-safe base64: %v", err)
	}
}

func TestParseShadowsocksLayouts(t *testing.T) {
	enc := base64.StdEncoding.EncodeToString
	for _, link := range []string{
		"ss://" + enc([]byte("aes-256-gcm:pa:ss")) + "@9.9.9.9:8388#name%20x",
		"ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:pa:ss")) + "@9.9.9.9:8388/#name%20x",
		"ss://" + enc([]byte("aes-256-gcm:pa:ss@9.9.9.9:8388")) + "#name%20x",
		"ss://aes-256-gcm:pa%3Ass@9.9.9.9:8388#name%20x",
	} {
		n, err := Parse(link)
		if err != nil {
			t.Fatalf("%s: %v", link[:12], err)
		}
		o := outboundOf(t, link)
		if n.Name != "name x" || n.HostPort() != "9.9.9.9:8388" ||
			at(o, "settings", "servers", "method") != "aes-256-gcm" || at(o, "settings", "servers", "password") != "pa:ss" {
			t.Fatalf("%+v %v", n, o)
		}
	}
	if n, err := Parse("ss://" + enc([]byte("aes-128-gcm:k")) + "@[2001:db8::1]:443"); err != nil || n.Address != "2001:db8::1" {
		t.Fatalf("ipv6: %v %+v", err, n)
	}
}

func TestBadAndUnsupportedLinks(t *testing.T) {
	secret := "SECRET-" + uuid
	for link, want := range map[string]string{
		"vless://" + secret + "@host":                                 "xrayLink",
		"vless://" + secret + "@host:99999":                           "xrayLink",
		"vless://@host:443":                                           "xrayLink",
		"vmess://not base64 at all":                                   "xrayLink",
		"ss://" + secret:                                              "xrayLink",
		"http://user:" + secret + "@host:80":                          "xrayLink",
		"vless://" + secret + "@h.example.com:443?type=kcp":           "xrayUnsupported|type=kcp",
		"vless://" + secret + "@h.example.com:443?type=h2":            "xrayUnsupported|type=h2",
		"vless://" + secret + "@h.example.com:443?security=xtls":      "xrayUnsupported|security=xtls",
		"vless://" + secret + "@h.example.com:443?security=reality":   "xrayLink",
		"ss://YWVzLTI1Ni1nY206cGFzcw@9.9.9.9:1?plugin=obfs-local%3Bx": "xrayUnsupported|plugin",
		"trojan://" + secret + "@h.example.com:443?allowInsecure=1":   "xrayUnsupported|allowInsecure",
	} {
		_, err := Parse(link)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.20s…: got %v, want %s", link, err, want)
			continue
		}
		if strings.Contains(err.Error(), "SECRET") {
			t.Errorf("the error quotes the link: %v", err)
		}
	}
}

func TestIsLink(t *testing.T) {
	for s, want := range map[string]bool{
		" VLESS://x": true, "vmess://x": true, "trojan://x": true, "ss://x": true,
		"socks5://h:1": false, "http://h:1": false, "h:1": false, "": false,
	} {
		if IsLink(s) != want {
			t.Errorf("IsLink(%q) = %v", s, !want)
		}
	}
}

// ---- against the real program ----
//
// CM_XRAY_DIR=<folder holding xray.exe> go test ./internal/xray/ -run Real -v

func realDir(t *testing.T) string {
	t.Helper()
	d := os.Getenv("CM_XRAY_DIR")
	if d == "" {
		t.Skip("set CM_XRAY_DIR to the folder holding the Xray program")
	}
	old := dir
	SetDir(d)
	t.Cleanup(func() { SetDir(old) })
	if !Installed() {
		t.Fatalf("no Xray program in %s", d)
	}
	return d
}

func TestStartWithoutTheProgram(t *testing.T) {
	old := dir
	SetDir(t.TempDir())
	t.Cleanup(func() { SetDir(old) })
	_, err := Start("vless://" + uuid + "@127.0.0.1:1")
	if err == nil || !strings.Contains(err.Error(), "xrayMissing") {
		t.Fatalf("got %v", err)
	}
}

// Links whose transport needs a certificate or a REALITY key pair cannot be
// carried end to end here; that the real program accepts the config is checked.
func TestRealProgramAcceptsTheConfigs(t *testing.T) {
	realDir(t)
	links := map[string]string{
		"vless reality vision": "vless://" + uuid + "@example.com:443?flow=xtls-rprx-vision&security=reality&sni=www.example.org&fp=chrome&pbk=Z84J2IelR9ch3k8VtlVhhs5ycBUlXA7wHBWcBrjqnAw&sid=6ba85179e30d4fc2&type=tcp",
		"vless ws tls":         "vless://" + uuid + "@example.com:443?security=tls&sni=example.com&fp=chrome&alpn=h2%2Chttp%2F1.1&type=ws&host=example.com&path=%2Fws",
		"vless grpc tls":       "vless://" + uuid + "@example.com:443?security=tls&type=grpc&serviceName=g&mode=multi",
		"vless xhttp reality":  "vless://" + uuid + "@example.com:443?security=reality&sni=www.example.org&pbk=Z84J2IelR9ch3k8VtlVhhs5ycBUlXA7wHBWcBrjqnAw&sid=6ba85179&type=xhttp&path=%2Fx&mode=auto",
		"vless httpupgrade":    "vless://" + uuid + "@example.com:443?security=tls&type=httpupgrade&host=example.com&path=%2Fh",
		"vless tcp http":       "vless://" + uuid + "@10.0.0.9:80?type=tcp&headerType=http&host=a.example.com&path=%2F",
		"trojan tls":           "trojan://secret@example.com:443?sni=example.com&pcs=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855&vcn=a.example.com",
		"vmess ws tls": vmessLink(map[string]any{"add": "example.com", "port": "443", "id": uuid, "net": "ws",
			"host": "example.com", "path": "/v", "tls": "tls", "scy": "aes-128-gcm"}),
		"ss 2022": "ss://2022-blake3-aes-128-gcm:" + url.PathEscape(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 16))) + "@example.com:8388",
	}
	for name, link := range links {
		n, err := Parse(link)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		cfg, _ := n.Config(1080)
		cmd := exec.Command(BinaryPath(), "run", "-test", "-c", "stdin:")
		cmd.Stdin = bytes.NewReader(cfg)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: refused: %v\n%s", name, err, out)
		}
	}
}

// One Xray as the server with every protocol and transport that works without
// a certificate, one Xray per link as the client, and a page fetched through.
func TestRealEndToEnd(t *testing.T) {
	realDir(t)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "through:"+r.URL.Path)
	}))
	defer target.Close()

	ssKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 16))
	vlessIn := func(port int, stream map[string]any) map[string]any {
		return map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "vless",
			"settings":       map[string]any{"clients": []any{map[string]any{"id": uuid}}, "decryption": "none"},
			"streamSettings": stream}
	}
	vmessIn := func(port int, stream map[string]any) map[string]any {
		return map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "vmess",
			"settings": map[string]any{"clients": []any{map[string]any{"id": uuid}}}, "streamSettings": stream}
	}
	ports := make([]int, 10)
	for i := range ports {
		p, err := freePort()
		if err != nil {
			t.Fatal(err)
		}
		ports[i] = p
	}
	server := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{
			vlessIn(ports[0], map[string]any{"network": "tcp"}),
			vlessIn(ports[1], map[string]any{"network": "ws", "wsSettings": map[string]any{"path": "/ws"}}),
			vlessIn(ports[2], map[string]any{"network": "grpc", "grpcSettings": map[string]any{"serviceName": "svc"}}),
			vlessIn(ports[3], map[string]any{"network": "httpupgrade", "httpupgradeSettings": map[string]any{"path": "/hu"}}),
			vlessIn(ports[4], map[string]any{"network": "xhttp", "xhttpSettings": map[string]any{"path": "/xh"}}),
			vmessIn(ports[5], map[string]any{"network": "tcp"}),
			vmessIn(ports[6], map[string]any{"network": "ws", "wsSettings": map[string]any{"path": "/vm"}}),
			map[string]any{"listen": "127.0.0.1", "port": ports[7], "protocol": "trojan",
				"settings": map[string]any{"clients": []any{map[string]any{"password": "tr-pass"}}}},
			map[string]any{"listen": "127.0.0.1", "port": ports[8], "protocol": "shadowsocks",
				"settings": map[string]any{"method": "aes-256-gcm", "password": "ss-pass", "network": "tcp"}},
			map[string]any{"listen": "127.0.0.1", "port": ports[9], "protocol": "shadowsocks",
				"settings": map[string]any{"method": "2022-blake3-aes-128-gcm", "password": ssKey, "network": "tcp"}},
		},
		// Xray refuses private targets on its way out unless told otherwise,
		// and the page being fetched is on this machine.
		"outbounds": []any{map[string]any{"protocol": "freedom", "settings": map[string]any{
			"finalRules": []any{map[string]any{"action": "allow", "ip": []any{"127.0.0.0/8"}}}}}},
	}
	cfg, _ := json.Marshal(server)
	var srvOut bytes.Buffer
	srv := exec.Command(BinaryPath(), "run", "-c", "stdin:")
	srv.Stdin = bytes.NewReader(cfg)
	srv.Stdout, srv.Stderr = &srvOut, &srvOut
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Process.Kill(); _ = srv.Wait() }()
	time.Sleep(1500 * time.Millisecond)

	addr := func(i int) string { return fmt.Sprintf("127.0.0.1:%d", ports[i]) }
	links := []struct{ name, link string }{
		{"vless tcp", "vless://" + uuid + "@" + addr(0) + "?encryption=none&type=tcp#a"},
		{"vless ws", "vless://" + uuid + "@" + addr(1) + "?type=ws&path=%2Fws"},
		{"vless grpc", "vless://" + uuid + "@" + addr(2) + "?type=grpc&serviceName=svc"},
		{"vless httpupgrade", "vless://" + uuid + "@" + addr(3) + "?type=httpupgrade&path=%2Fhu"},
		{"vless xhttp", "vless://" + uuid + "@" + addr(4) + "?type=xhttp&path=%2Fxh"},
		{"vmess tcp", vmessLink(map[string]any{"add": "127.0.0.1", "port": ports[5], "id": uuid, "net": "tcp", "type": "none"})},
		{"vmess ws", vmessLink(map[string]any{"add": "127.0.0.1", "port": fmt.Sprint(ports[6]), "id": uuid, "net": "ws", "path": "/vm"})},
		{"trojan", "trojan://tr-pass@" + addr(7) + "?security=none"},
		{"shadowsocks", "ss://" + base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:ss-pass")) + "@" + addr(8) + "#s"},
		{"shadowsocks 2022", "ss://2022-blake3-aes-128-gcm:" + url.PathEscape(ssKey) + "@" + addr(9)},
	}
	for _, c := range links {
		t.Run(c.name, func(t *testing.T) {
			p, err := Start(c.link)
			if err != nil {
				t.Fatalf("start: %v", err)
			}
			defer p.Close()
			pu, _ := url.Parse(p.Addr())
			client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}, Timeout: 15 * time.Second}
			r, err := client.Get(target.URL + "/hello")
			if err != nil {
				t.Fatalf("fetch: %v\nserver said:\n%s", err, srvOut.String())
			}
			body, _ := io.ReadAll(r.Body)
			r.Body.Close()
			if string(body) != "through:/hello" {
				t.Fatalf("body %q", body)
			}
			if err := p.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := client.Get(target.URL + "/again"); err == nil {
				t.Fatal("the local listener outlived Close")
			}
		})
	}

	// A wrong credential must fail the fetch, or the passes above prove nothing.
	p, err := Start("trojan://wrong@" + addr(7) + "?security=none")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	pu, _ := url.Parse(p.Addr())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}, Timeout: 8 * time.Second}
	if r, err := client.Get(target.URL + "/x"); err == nil {
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if strings.HasPrefix(string(b), "through:") {
			t.Fatal("a wrong password got through")
		}
	}
}

func TestRealStartReportsARefusedConfig(t *testing.T) {
	realDir(t)
	// A REALITY public key that is not a key: the program quits at once.
	_, err := Start("vless://" + uuid + "@example.com:443?security=reality&sni=a.example.org&pbk=not-a-key&type=tcp")
	if err == nil || !strings.Contains(err.Error(), "xrayStart") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), uuid) {
		t.Fatalf("the error carries the credential: %v", err)
	}
}

// A link opened in the form and saved again must describe the same node: the
// config Xray would be given is compared, not the text of the link.
func TestFieldsRoundTrip(t *testing.T) {
	ssKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 16))
	for name, link := range map[string]string{
		"vless reality": "vless://" + uuid + "@example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.site.test&fp=firefox&pbk=PUBKEY&sid=ab12&spx=%2Fx&type=tcp#%E9%A6%99%E6%B8%AF",
		"vless pq":      "vless://" + uuid + "@1.2.3.4:443?encryption=mlkem768x25519plus.native.0rtt.KEY&security=reality&sni=a.example.org&fp=chrome&pbk=PUBKEY&sid=ab&pqv=VERIFYKEY&type=tcp&headerType=none#n",
		"vless ws tls":  "vless://" + uuid + "@example.com:443?security=tls&sni=s.example.com&alpn=h2%2Chttp%2F1.1&type=ws&host=h.example.com&path=%2Fws%3Fed%3D2048&pcs=abcd",
		"vless grpc":    "vless://" + uuid + "@[2001:db8::1]:443?security=tls&type=grpc&serviceName=svc&mode=multi&authority=a.example.com",
		"vless xhttp":   "vless://" + uuid + "@example.com:443?security=tls&type=xhttp&path=%2Fx&mode=packet-up",
		"vless http":    "vless://" + uuid + "@10.0.0.9:80?type=tcp&headerType=http&host=a.example.com&path=%2F",
		"trojan":        "trojan://p%40ss%3Aword@node.example.net:8443?type=ws&host=cdn.example.net&path=%2Fray#n",
		"trojan plain":  "trojan://pw@127.0.0.1:1234?security=none",
		"vmess": vmessLink(map[string]any{"v": "2", "ps": "节点", "add": "1.2.3.4", "port": 443, "id": uuid, "aid": 0,
			"net": "ws", "host": "h.example.com", "path": "/v", "tls": "tls", "sni": "a.example.com", "scy": "aes-128-gcm"}),
		"vmess grpc": vmessLink(map[string]any{"add": "1.2.3.4", "port": "443", "id": uuid, "net": "grpc", "path": "svc", "tls": "tls"}),
		"vmess http": vmessLink(map[string]any{"add": "1.2.3.4", "port": "80", "id": uuid, "net": "tcp", "type": "http", "host": "a.example.com"}),
		"ss":         "ss://" + base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:pa:ss")) + "@9.9.9.9:8388#name%20x",
		"ss 2022":    "ss://2022-blake3-aes-128-gcm:" + url.PathEscape(ssKey) + "@example.com:8388",
	} {
		f, err := ToFields(link)
		if err != nil {
			t.Errorf("%s: to fields: %v", name, err)
			continue
		}
		// Through JSON, as it travels to the form and back.
		b, _ := json.Marshal(f)
		var back Fields
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		again, err := back.ToLink()
		if err != nil {
			t.Errorf("%s: to link: %v", name, err)
			continue
		}
		a, _ := Parse(link)
		z, _ := Parse(again)
		ca, _ := a.Config(1)
		cz, _ := z.Config(1)
		if string(ca) != string(cz) || a.Name != z.Name {
			t.Errorf("%s: the node changed\n was %s\n now %s", name, ca, cz)
		}
	}
}

func TestFieldsTypedByHand(t *testing.T) {
	f := Fields{Protocol: "vless", Name: "我的节点", Address: " example.com ", Port: 443, ID: uuid, Flow: "xtls-rprx-vision",
		Network: "tcp", Security: "reality", SNI: "www.site.test", PublicKey: "PUBKEY", ShortID: "ab"}
	link, err := f.ToLink()
	if err != nil {
		t.Fatal(err)
	}
	o := outboundOf(t, link)
	if at(o, "streamSettings", "realitySettings", "publicKey") != "PUBKEY" || at(o, "settings", "vnext", "address") != "example.com" {
		t.Fatalf("%v", o)
	}
	if n, _ := Parse(link); n.Name != "我的节点" {
		t.Fatalf("name %q", n.Name)
	}
	// The two newer settings, typed in.
	pq := f
	pq.Encryption, pq.MLDSA65Verify = "mlkem768x25519plus.native.0rtt.KEY", "VERIFYKEY"
	link, err = pq.ToLink()
	if err != nil {
		t.Fatal(err)
	}
	o = outboundOf(t, link)
	if at(o, "settings", "vnext", "users", "encryption") != "mlkem768x25519plus.native.0rtt.KEY" ||
		at(o, "streamSettings", "realitySettings", "mldsa65Verify") != "VERIFYKEY" {
		t.Fatalf("%v", o)
	}
	back, err := ToFields(link)
	if err != nil || back.Encryption != pq.Encryption || back.MLDSA65Verify != "VERIFYKEY" || len(back.Extra) != 0 {
		t.Fatalf("%+v %v", back, err)
	}
	// Trojan with nothing chosen for security is TLS, as in a link.
	tr := Fields{Protocol: "trojan", Address: "h.example.com", Port: 443, ID: "pw"}
	link, err = tr.ToLink()
	if err != nil || at(outboundOf(t, link), "streamSettings", "security") != "tls" {
		t.Fatalf("%v %s", err, link)
	}
	for name, bad := range map[string]Fields{
		"no address":     {Protocol: "vless", Port: 443, ID: uuid},
		"no id":          {Protocol: "vless", Address: "h", Port: 443},
		"port":           {Protocol: "vless", Address: "h", Port: 70000, ID: uuid},
		"reality no key": {Protocol: "vless", Address: "h", Port: 443, ID: uuid, Security: "reality"},
		"ss no cipher":   {Protocol: "ss", Address: "h", Port: 443, ID: "pw"},
		"protocol":       {Protocol: "wireguard", Address: "h", Port: 443, ID: "x"},
	} {
		if _, err := bad.ToLink(); err == nil || !strings.Contains(err.Error(), "xrayIncomplete") {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := (&Fields{Protocol: "vless", Address: "h", Port: 443, ID: uuid, Network: "kcp"}).ToLink(); err == nil || !strings.Contains(err.Error(), "xrayUnsupported") {
		t.Errorf("kcp: %v", err)
	}
}

// The app passes a folder relative to its working directory.
func TestSetDirMakesTheProgramPathAbsolute(t *testing.T) {
	old := dir
	t.Cleanup(func() { dir = old })
	SetDir(filepath.Join("chrome-mask-data", "xray"))
	if !filepath.IsAbs(BinaryPath()) {
		t.Fatalf("program path is relative: %s", BinaryPath())
	}
}
