package proxybridge

import (
	"bufio"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testUser = "alice"
	testPass = "s3cr3t:with:colons"
)

// fakeUpstream is an HTTP proxy that refuses anything without the right
// Proxy-Authorization. It handles both plain forwarding and CONNECT, which is
// exactly the contract Chromium would otherwise need to satisfy itself.
func fakeUpstream(t *testing.T, gotAuth *atomic.Bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(upstreamHandler(gotAuth))
	t.Cleanup(srv.Close)
	return srv
}

// fakeTLSUpstream is the same proxy reached over TLS, i.e. an https:// proxy.
// The bridge is made to trust its self-signed certificate for this test.
func fakeTLSUpstream(t *testing.T, gotAuth *atomic.Bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(upstreamHandler(gotAuth))
	t.Cleanup(srv.Close)
	upstreamRoots = x509.NewCertPool()
	upstreamRoots.AddCert(srv.Certificate())
	t.Cleanup(func() { upstreamRoots = nil })
	return srv
}

func upstreamHandler(gotAuth *atomic.Bool) http.Handler {
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(testUser+":"+testPass))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != want {
			w.Header().Set("Proxy-Authenticate", `Basic realm="test"`)
			http.Error(w, "bad credentials", http.StatusProxyAuthRequired)
			return
		}
		gotAuth.Store(true)

		if r.Method == http.MethodConnect {
			target, err := net.DialTimeout("tcp", r.Host, 3*time.Second)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			defer target.Close()
			client, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			defer client.Close()
			_, _ = io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
			splice(client, target)
			return
		}

		outReq := r.Clone(r.Context())
		outReq.RequestURI = ""
		resp, err := http.DefaultTransport.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vv := range resp.Header {
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}

// upstreamURLWithCreds builds "http://user:pass@host:port" from a test server.
func upstreamURLWithCreds(srv *httptest.Server) string {
	u, _ := url.Parse(srv.URL)
	u.User = url.UserPassword(testUser, testPass)
	return u.String()
}

func TestBridgeAttachesCredentialsForPlainHTTP(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "hello from origin")
	}))
	defer target.Close()

	var gotAuth atomic.Bool
	upstream := fakeUpstream(t, &gotAuth)

	b, err := Start(upstreamURLWithCreds(upstream))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer b.Close()

	// The browser sees a credential-free local proxy.
	bridgeURL, _ := url.Parse(b.Addr())
	if bridgeURL.User != nil {
		t.Fatalf("bridge address must not carry credentials, got %s", b.Addr())
	}
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(bridgeURL)},
		Timeout:   5 * time.Second,
	}

	resp, err := client.Get(target.URL)
	if err != nil {
		t.Fatalf("GET through bridge: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", resp.StatusCode, body)
	}
	if string(body) != "hello from origin" {
		t.Fatalf("body = %q, want %q", body, "hello from origin")
	}
	if !gotAuth.Load() {
		t.Fatal("upstream never saw valid credentials — bridge did not attach them")
	}
}

func TestBridgeTunnelsConnect(t *testing.T) {
	// A raw TCP echo server stands in for an HTTPS origin: it lets us assert
	// bytes survive the tunnel without dragging TLS certs into the test.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()

	var gotAuth atomic.Bool
	upstream := fakeUpstream(t, &gotAuth)

	b, err := Start(upstreamURLWithCreds(upstream))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer b.Close()

	bridgeHost := strings.TrimPrefix(b.Addr(), "http://")
	conn, err := net.DialTimeout("tcp", bridgeHost, 3*time.Second)
	if err != nil {
		t.Fatalf("dial bridge: %v", err)
	}
	defer conn.Close()

	target := ln.Addr().String()
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatalf("read CONNECT response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT status = %d, want 200", resp.StatusCode)
	}

	const payload = "ping through the tunnel"
	if _, err := io.WriteString(conn, payload); err != nil {
		t.Fatalf("write through tunnel: %v", err)
	}
	buf := make([]byte, len(payload))
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadFull(br, buf); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(buf) != payload {
		t.Fatalf("echo = %q, want %q", buf, payload)
	}
	if !gotAuth.Load() {
		t.Fatal("upstream never saw valid credentials on CONNECT")
	}
}

func TestStartSkipsBridgeWhenNoCredentials(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:8080",
		"socks5://127.0.0.1:1080",
	} {
		if _, err := Start(raw); !errors.Is(err, ErrNoAuthNeeded) {
			t.Fatalf("Start(%q) error = %v, want ErrNoAuthNeeded", raw, err)
		}
	}
}

func TestStartRejectsUnsupportedScheme(t *testing.T) {
	_, err := Start("quic://user:pass@127.0.0.1:443")
	if err == nil || errors.Is(err, ErrNoAuthNeeded) {
		t.Fatalf("Start with unsupported scheme error = %v, want a real failure", err)
	}
}

// An HTTPS site through an https:// proxy that needs a password: the exact
// combination that failed, because CONNECT went out in plaintext to a TLS port.
func TestBridgeTunnelsThroughHTTPSProxy(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "hello over https")
	}))
	defer origin.Close()

	var gotAuth atomic.Bool
	upstream := fakeTLSUpstream(t, &gotAuth)

	b, err := Start(upstreamURLWithCreds(upstream))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer b.Close()

	client := origin.Client()
	bridgeURL, _ := url.Parse(b.Addr())
	client.Transport.(*http.Transport).Proxy = http.ProxyURL(bridgeURL)
	client.Timeout = 5 * time.Second

	resp, err := client.Get(origin.URL)
	if err != nil {
		t.Fatalf("GET https site through https proxy: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello over https" {
		t.Fatalf("status %d body %q", resp.StatusCode, body)
	}
	if !gotAuth.Load() {
		t.Fatal("upstream never saw valid credentials")
	}
}

func TestBridgeForwardsPlainHTTPThroughHTTPSProxy(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "hello over http")
	}))
	defer origin.Close()
	var gotAuth atomic.Bool
	b, err := Start(upstreamURLWithCreds(fakeTLSUpstream(t, &gotAuth)))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	bridgeURL, _ := url.Parse(b.Addr())
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(bridgeURL)}, Timeout: 5 * time.Second,
	}
	resp, err := client.Get(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); string(body) != "hello over http" || !gotAuth.Load() {
		t.Fatalf("status %d body %q auth %v", resp.StatusCode, body, gotAuth.Load())
	}
}

// A proxy whose certificate does not verify must never receive the password.
func TestBridgeRefusesUntrustedHTTPSProxy(t *testing.T) {
	var gotAuth atomic.Bool
	upstream := fakeTLSUpstream(t, &gotAuth)
	upstreamRoots = x509.NewCertPool() // trusts nothing
	b, err := Start(upstreamURLWithCreds(upstream))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if conn, err := b.dialTunnel(t.Context(), "example.com:443"); err == nil {
		conn.Close()
		t.Fatal("tunnel opened through a proxy with an untrusted certificate")
	}
	if gotAuth.Load() {
		t.Fatal("credentials were sent to an unverified proxy")
	}
}
