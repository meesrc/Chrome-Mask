// Package xray runs proxies that Chromium cannot speak itself — VLESS, VMess,
// Trojan and Shadowsocks — through an external Xray program.
//
// A node is stored as the share link the provider hands out (vless://…). At
// launch the link is turned into an Xray config with one local, credential-free
// SOCKS5 listener, an Xray process is started on it, and the browser is pointed
// at that listener. The program is not part of this binary: it lives in the
// data directory (see SetDir).
package xray

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/ghostmask/ghostmask/internal/uierr"
)

// Node is one parsed share link.
type Node struct {
	Protocol string // vless / vmess / trojan / shadowsocks
	Name     string // the label carried by the link, may be empty
	Address  string
	Port     int

	outbound map[string]any
}

// HostPort is the server the node connects to, for display.
func (n *Node) HostPort() string { return net.JoinHostPort(n.Address, strconv.Itoa(n.Port)) }

var schemes = []string{"vless://", "vmess://", "trojan://", "ss://"}

// IsLink reports whether s is a share link this package handles, by scheme
// alone. A link that passes may still fail Parse.
func IsLink(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, p := range schemes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// Errors never quote the link: it carries the node's credentials.
func errBadLink() error                { return uierr.New("xrayLink") }
func errUnsupported(what string) error { return uierr.New("xrayUnsupported", what) }

// Parse reads a share link.
func Parse(link string) (*Node, error) {
	link = strings.TrimSpace(link)
	i := strings.Index(link, "://")
	if i < 0 {
		return nil, errBadLink()
	}
	var (
		n   *Node
		err error
	)
	switch strings.ToLower(link[:i]) {
	case "vless":
		n, err = parseVLESS(link)
	case "trojan":
		n, err = parseTrojan(link)
	case "vmess":
		n, err = parseVMess(link[i+3:])
	case "ss":
		n, err = parseSS(link[i+3:])
	default:
		return nil, errBadLink()
	}
	if err != nil {
		return nil, err
	}
	if n.Address == "" || n.Port < 1 || n.Port > 65535 {
		return nil, errBadLink()
	}
	return n, nil
}

func parseURL(link string) (*url.URL, int, error) {
	u, err := url.Parse(link)
	if err != nil || u.User == nil || u.User.Username() == "" || u.Hostname() == "" {
		return nil, 0, errBadLink()
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		return nil, 0, errBadLink()
	}
	return u, port, nil
}

func parseVLESS(link string) (*Node, error) {
	u, port, err := parseURL(link)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	// "none", or a VLESS Encryption string (mlkem768x25519plus.…), which Xray
	// takes as it is.
	encryption := q.Get("encryption")
	if encryption == "" {
		encryption = "none"
	}
	stream, err := streamSettings(q, "none", u.Hostname())
	if err != nil {
		return nil, err
	}
	user := map[string]any{"id": u.User.Username(), "encryption": encryption}
	if f := q.Get("flow"); f != "" {
		user["flow"] = f
	}
	return &Node{
		Protocol: "vless", Name: u.Fragment, Address: u.Hostname(), Port: port,
		outbound: map[string]any{
			"protocol": "vless",
			"settings": map[string]any{"vnext": []any{map[string]any{
				"address": u.Hostname(), "port": port, "users": []any{user},
			}}},
			"streamSettings": stream,
		},
	}, nil
}

func parseTrojan(link string) (*Node, error) {
	u, port, err := parseURL(link)
	if err != nil {
		return nil, err
	}
	// Trojan is TLS unless the link says otherwise.
	stream, err := streamSettings(u.Query(), "tls", u.Hostname())
	if err != nil {
		return nil, err
	}
	return &Node{
		Protocol: "trojan", Name: u.Fragment, Address: u.Hostname(), Port: port,
		outbound: map[string]any{
			"protocol": "trojan",
			"settings": map[string]any{"servers": []any{map[string]any{
				"address": u.Hostname(), "port": port, "password": u.User.Username(),
			}}},
			"streamSettings": stream,
		},
	}, nil
}

// b64 decodes the base64 found in share links: standard or URL alphabet, with
// or without padding.
func b64(s string) ([]byte, bool) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, true
		}
	}
	return nil, false
}

// parseVMess reads the common form: base64 of a JSON object. Its fields come as
// strings or numbers depending on which client exported the link.
func parseVMess(body string) (*Node, error) {
	raw, ok := b64(body)
	if !ok {
		return nil, errBadLink()
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errBadLink()
	}
	get := func(k string) string {
		switch v := m[k].(type) {
		case string:
			return strings.TrimSpace(v)
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
		return ""
	}
	port, err := strconv.Atoi(get("port"))
	if err != nil || get("id") == "" {
		return nil, errBadLink()
	}
	q := url.Values{}
	q.Set("type", get("net"))
	q.Set("headerType", get("type"))
	q.Set("host", get("host"))
	q.Set("path", get("path"))
	q.Set("sni", get("sni"))
	q.Set("alpn", get("alpn"))
	q.Set("fp", get("fp"))
	if get("net") == "grpc" {
		q.Set("serviceName", get("path"))
	}
	if t := get("tls"); t != "" && t != "none" {
		q.Set("security", t)
	}
	stream, err := streamSettings(q, "none", get("add"))
	if err != nil {
		return nil, err
	}
	sec := get("scy")
	if sec == "" {
		sec = "auto"
	}
	return &Node{
		Protocol: "vmess", Name: get("ps"), Address: get("add"), Port: port,
		outbound: map[string]any{
			"protocol": "vmess",
			"settings": map[string]any{"vnext": []any{map[string]any{
				"address": get("add"), "port": port,
				"users": []any{map[string]any{"id": get("id"), "security": sec}},
			}}},
			"streamSettings": stream,
		},
	}, nil
}

// parseSS reads both layouts in use: base64(method:password)@host:port and
// base64(method:password@host:port). The first part may also be plain,
// percent-encoded text, which is how the 2022 ciphers are written.
func parseSS(body string) (*Node, error) {
	name := ""
	if i := strings.IndexByte(body, '#'); i >= 0 {
		name, _ = url.PathUnescape(body[i+1:])
		body = body[:i]
	}
	if i := strings.IndexByte(body, '?'); i >= 0 {
		q, _ := url.ParseQuery(body[i+1:])
		if q.Get("plugin") != "" {
			return nil, errUnsupported("plugin")
		}
		body = body[:i]
	}
	body = strings.TrimRight(body, "/")
	if !strings.Contains(body, "@") {
		raw, ok := b64(body)
		if !ok {
			return nil, errBadLink()
		}
		body = string(raw)
	}
	at := strings.LastIndexByte(body, '@')
	if at < 0 {
		return nil, errBadLink()
	}
	userinfo, hostport := body[:at], body[at+1:]
	if raw, ok := b64(userinfo); ok && strings.Contains(string(raw), ":") {
		userinfo = string(raw)
	} else if s, err := url.PathUnescape(userinfo); err == nil {
		userinfo = s
	}
	method, password, ok := strings.Cut(userinfo, ":")
	if !ok || method == "" || password == "" {
		return nil, errBadLink()
	}
	host, portStr, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, errBadLink()
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, errBadLink()
	}
	return &Node{
		Protocol: "shadowsocks", Name: name, Address: host, Port: port,
		outbound: map[string]any{
			"protocol": "shadowsocks",
			"settings": map[string]any{"servers": []any{map[string]any{
				"address": host, "port": port, "method": method, "password": password,
			}}},
		},
	}, nil
}

func splitList(s string) []any {
	var out []any
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// streamSettings builds the transport and its security layer from a link's
// parameters. Only what was tested against a real Xray is accepted; anything
// else is refused by name rather than passed on to fail somewhere less clear.
func streamSettings(q url.Values, defaultSecurity, address string) (map[string]any, error) {
	network := strings.ToLower(q.Get("type"))
	switch network {
	case "", "tcp", "raw":
		network = "tcp"
	case "splithttp":
		network = "xhttp"
	case "ws", "grpc", "httpupgrade", "xhttp":
	default:
		return nil, errUnsupported("type=" + network)
	}
	host, path := q.Get("host"), q.Get("path")
	s := map[string]any{"network": network}
	switch network {
	case "tcp":
		switch h := q.Get("headerType"); h {
		case "", "none":
		case "http":
			req := map[string]any{}
			if path != "" {
				req["path"] = splitList(path)
			}
			if host != "" {
				req["headers"] = map[string]any{"Host": splitList(host)}
			}
			s["tcpSettings"] = map[string]any{"header": map[string]any{"type": "http", "request": req}}
		default:
			return nil, errUnsupported("headerType=" + h)
		}
	case "ws":
		s["wsSettings"] = pathHost(path, host)
	case "httpupgrade":
		s["httpupgradeSettings"] = pathHost(path, host)
	case "xhttp":
		x := pathHost(path, host)
		if m := q.Get("mode"); m != "" {
			x["mode"] = m
		}
		s["xhttpSettings"] = x
	case "grpc":
		g := map[string]any{"serviceName": q.Get("serviceName")}
		if a := q.Get("authority"); a != "" {
			g["authority"] = a
		}
		if q.Get("mode") == "multi" {
			g["multiMode"] = true
		}
		s["grpcSettings"] = g
	}

	security := strings.ToLower(q.Get("security"))
	if security == "" {
		security = defaultSecurity
	}
	sni := q.Get("sni")
	if sni == "" {
		sni = q.Get("peer")
	}
	switch security {
	case "none":
		s["security"] = "none"
	case "tls":
		t := map[string]any{}
		if sni == "" && host != "" && network != "tcp" {
			sni = host
		}
		if sni == "" && net.ParseIP(address) == nil {
			sni = address
		}
		if sni != "" {
			t["serverName"] = sni
		}
		if a := splitList(q.Get("alpn")); len(a) > 0 {
			t["alpn"] = a
		}
		if fp := q.Get("fp"); fp != "" {
			t["fingerprint"] = fp
		}
		// Xray removed "skip certificate verification" (26.x). Passing it on
		// makes the program refuse the whole config; dropping it would leave a
		// node that silently never connects. Pinning took its place.
		for _, k := range []string{"allowInsecure", "insecure"} {
			if v := q.Get(k); v == "1" || v == "true" {
				return nil, errUnsupported("allowInsecure")
			}
		}
		if v := q.Get("pcs"); v != "" {
			t["pinnedPeerCertSha256"] = v
		}
		if v := q.Get("vcn"); v != "" {
			t["verifyPeerCertByName"] = v
		}
		s["security"] = "tls"
		s["tlsSettings"] = t
	case "reality":
		if q.Get("pbk") == "" {
			return nil, errBadLink()
		}
		fp := q.Get("fp")
		if fp == "" {
			fp = "chrome"
		}
		r := map[string]any{"serverName": sni, "fingerprint": fp, "publicKey": q.Get("pbk"), "shortId": q.Get("sid")}
		if spx := q.Get("spx"); spx != "" {
			r["spiderX"] = spx
		}
		// Post-quantum verification key of the REALITY server.
		if pqv := q.Get("pqv"); pqv != "" {
			r["mldsa65Verify"] = pqv
		}
		s["security"] = "reality"
		s["realitySettings"] = r
	default:
		return nil, errUnsupported("security=" + security)
	}
	return s, nil
}

func pathHost(path, host string) map[string]any {
	m := map[string]any{}
	if path != "" {
		m["path"] = path
	}
	if host != "" {
		m["host"] = host
	}
	return m
}

// Config is the Xray configuration for this node: one SOCKS5 listener on
// 127.0.0.1:port without authentication, everything sent through the node.
func (n *Node) Config(port int) ([]byte, error) {
	if n.outbound == nil {
		return nil, fmt.Errorf("xray: node has no outbound")
	}
	return json.Marshal(map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{map[string]any{
			"listen": "127.0.0.1", "port": port, "protocol": "socks",
			"settings": map[string]any{"auth": "noauth", "udp": false},
		}},
		"outbounds": []any{n.outbound},
	})
}
