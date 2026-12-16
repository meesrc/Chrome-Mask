// Package proxybridge runs a credential-free local HTTP proxy in front of an
// upstream proxy that requires authentication.
//
// Why this exists: Chromium's --proxy-server flag silently DISCARDS inline
// credentials. Passing http://user:pass@host:port makes the browser pop a
// native auth dialog on the first request, which is unusable for a profile
// manager that launches many windows unattended. The industry-standard fix is
// to bridge: listen on 127.0.0.1 with no auth, and attach the credentials
// on the way out. Commercial fingerprint browsers embed Xray or Mihomo to do
// this; we only need auth forwarding, so a small pure-Go bridge avoids
// shipping a second binary.
//
// Supported upstreams: http, https, socks5 (all with or without credentials).
package proxybridge

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	xproxy "golang.org/x/net/proxy"
)

// ErrNoAuthNeeded is returned by Start when the upstream carries no
// credentials — the caller should hand the original URL straight to Chromium
// instead of paying for a bridge.
var ErrNoAuthNeeded = errors.New("upstream proxy has no credentials; bridge not needed")

var errInvalidURL = errors.New("proxy address is not valid; check host, port and any special characters in the password")

// Bridge is a running local proxy. Close it when the profile stops.
type Bridge struct {
	ln        net.Listener
	srv       *http.Server
	transport *http.Transport

	// dialTunnel opens a raw TCP connection to `target` (host:port) through
	// the upstream proxy. Used to service CONNECT.
	dialTunnel func(ctx context.Context, target string) (net.Conn, error)

	closeOnce sync.Once
}

// Start parses proxyURL and, when it carries credentials, starts a local
// bridge. Returns ErrNoAuthNeeded for credential-free upstreams.
func Start(proxyURL string) (*Bridge, error) {
	u, err := url.Parse(strings.TrimSpace(proxyURL))
	if err != nil {
		// Not wrapped: url.Parse errors quote the input, and for a malformed URL
		// even the inner error can carry a slice of the password (an unescaped
		// "/" makes it report the password as an "invalid port").
		return nil, errInvalidURL
	}
	if u.Host == "" {
		return nil, errInvalidURL
	}
	if u.User == nil || u.User.Username() == "" {
		return nil, ErrNoAuthNeeded
	}

	b := &Bridge{}
	switch strings.ToLower(u.Scheme) {
	case "socks5", "socks5h", "socks":
		pass, _ := u.User.Password()
		auth := &xproxy.Auth{User: u.User.Username(), Password: pass}
		d, derr := xproxy.SOCKS5("tcp", u.Host, auth, xproxy.Direct)
		if derr != nil {
			return nil, fmt.Errorf("socks5 dialer: %w", derr)
		}
		cd, ok := d.(xproxy.ContextDialer)
		if !ok {
			return nil, errors.New("socks5 dialer does not support contexts")
		}
		b.dialTunnel = func(ctx context.Context, target string) (net.Conn, error) {
			return cd.DialContext(ctx, "tcp", target)
		}
		b.transport = &http.Transport{DialContext: cd.DialContext}
	case "http", "https", "":
		// net/http derives Proxy-Authorization from the URL's userinfo, so
		// plain HTTP forwarding needs no extra handling.
		b.transport = &http.Transport{Proxy: http.ProxyURL(u), TLSClientConfig: upstreamTLS("")}
		b.dialTunnel = func(ctx context.Context, target string) (net.Conn, error) {
			return dialViaHTTPProxy(ctx, u, target)
		}
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", u.Scheme)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	b.ln = ln
	b.srv = &http.Server{Handler: b}
	go func() { _ = b.srv.Serve(ln) }()
	return b, nil
}

// Addr returns the URL to hand to Chromium's --proxy-server.
func (b *Bridge) Addr() string {
	return "http://" + b.ln.Addr().String()
}

func (b *Bridge) Close() error {
	var err error
	b.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		err = b.srv.Shutdown(ctx)
		b.transport.CloseIdleConnections()
	})
	return err
}

func (b *Bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		b.serveConnect(w, r)
		return
	}
	b.servePlain(w, r)
}

// serveConnect tunnels HTTPS. We hijack the client connection, open a matching
// connection through the upstream, then splice the two.
func (b *Bridge) serveConnect(w http.ResponseWriter, r *http.Request) {
	upstream, err := b.dialTunnel(r.Context(), r.Host)
	if err != nil {
		http.Error(w, "bridge: upstream connect failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer upstream.Close()

	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "bridge: hijacking unsupported", http.StatusInternalServerError)
		return
	}
	client, _, err := hj.Hijack()
	if err != nil {
		http.Error(w, "bridge: hijack failed", http.StatusInternalServerError)
		return
	}
	defer client.Close()

	if _, err := io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	splice(client, upstream)
}

// servePlain forwards non-CONNECT requests. The client addresses us as a
// proxy, so r.URL is already absolute.
func (b *Bridge) servePlain(w http.ResponseWriter, r *http.Request) {
	if !r.URL.IsAbs() {
		http.Error(w, "bridge: expected absolute-URI proxy request", http.StatusBadRequest)
		return
	}
	outReq := r.Clone(r.Context())
	outReq.RequestURI = "" // must be empty for client-side requests

	resp, err := b.transport.RoundTrip(outReq)
	if err != nil {
		http.Error(w, "bridge: upstream request failed: "+err.Error(), http.StatusBadGateway)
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
}

// upstreamRoots overrides the trusted roots in tests; nil means the system's.
var upstreamRoots *x509.CertPool

func upstreamTLS(serverName string) *tls.Config {
	return &tls.Config{ServerName: serverName, RootCAs: upstreamRoots}
}

// dialUpstream connects to the proxy itself. An https:// proxy expects TLS from
// the first byte, before CONNECT — and the handshake also has to verify the
// proxy's certificate before the credentials are sent to it.
func dialUpstream(ctx context.Context, proxyURL *url.URL) (net.Conn, error) {
	secure := strings.EqualFold(proxyURL.Scheme, "https")
	addr := proxyURL.Host
	if proxyURL.Port() == "" {
		port := "80"
		if secure {
			port = "443"
		}
		addr = net.JoinHostPort(proxyURL.Hostname(), port)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil || !secure {
		return conn, err
	}
	tc := tls.Client(conn, upstreamTLS(proxyURL.Hostname()))
	if err := tc.HandshakeContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("TLS to upstream proxy: %w", err)
	}
	return tc, nil
}

// dialViaHTTPProxy performs an RFC 7231 CONNECT handshake against an upstream
// HTTP proxy, carrying credentials in Proxy-Authorization.
func dialViaHTTPProxy(ctx context.Context, proxyURL *url.URL, target string) (net.Conn, error) {
	conn, err := dialUpstream(ctx, proxyURL)
	if err != nil {
		return nil, err
	}
	connReq := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Opaque: target},
		Host:   target,
		Header: make(http.Header),
	}
	if proxyURL.User != nil {
		pass, _ := proxyURL.User.Password()
		connReq.Header.Set("Proxy-Authorization",
			"Basic "+basicAuth(proxyURL.User.Username(), pass))
	}
	if err := connReq.Write(conn); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, connReq)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		conn.Close()
		return nil, fmt.Errorf("upstream proxy refused CONNECT: %s", resp.Status)
	}
	// Deliberately do NOT touch resp.Body on success: for a 200 reply to
	// CONNECT, Go models the body as "read until EOF", so draining or closing
	// it would consume the tunnelled stream we are about to hand back.
	//
	// If the reader buffered anything past the header, splice it back in front
	// of the raw connection so those bytes are not lost.
	if n := br.Buffered(); n > 0 {
		head, _ := br.Peek(n)
		return &bufferedConn{Conn: conn, r: io.MultiReader(bytes.NewReader(head), conn)}, nil
	}
	return conn, nil
}

// bufferedConn re-attaches bytes that were read ahead of the tunnel handshake.
type bufferedConn struct {
	net.Conn
	r io.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func basicAuth(user, pass string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
}

func splice(a, b net.Conn) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(a, b); done <- struct{}{} }()
	go func() { _, _ = io.Copy(b, a); done <- struct{}{} }()
	<-done
}
