package xray

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/ghostmask/ghostmask/internal/uierr"
)

// Fields is a node spelled out for a form: what a share link says, one value
// per input. The stored form of a node stays the link — Fields exists only to
// fill the form from a link and to build a link from the form.
//
// Extra carries whatever the link held that has no input of its own, so that
// opening a pasted node in the form and saving it does not drop a parameter.
type Fields struct {
	Protocol string `json:"protocol"` // vless / vmess / trojan / ss
	Name     string `json:"name"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	ID       string `json:"id"`     // UUID (vless, vmess) or password (trojan, ss)
	Method   string `json:"method"` // ss cipher, or the vmess "security"
	Flow     string `json:"flow"`   // vless only
	// Encryption is the VLESS Encryption string (mlkem768x25519plus.…); empty
	// means "none".
	Encryption string `json:"encryption"`

	Network string `json:"network"` // tcp / ws / grpc / httpupgrade / xhttp
	Host    string `json:"host"`
	Path    string `json:"path"` // for grpc: the service name

	Security    string `json:"security"` // none / tls / reality
	SNI         string `json:"sni"`
	Fingerprint string `json:"fingerprint"`
	ALPN        string `json:"alpn"`
	PublicKey   string `json:"publicKey"`
	ShortID     string `json:"shortId"`
	SpiderX     string `json:"spiderX"`
	// MLDSA65Verify is REALITY's post-quantum verification key ("pqv" in links).
	MLDSA65Verify string `json:"mldsa65Verify"`

	Extra map[string]string `json:"extra"`
}

func errIncomplete() error { return uierr.New("xrayIncomplete") }

func normalNetwork(n string) string {
	switch n = strings.ToLower(n); n {
	case "", "raw":
		return "tcp"
	case "splithttp":
		return "xhttp"
	}
	return n
}

// ToFields reads a share link into form values. The link must be one Parse
// accepts.
func ToFields(link string) (*Fields, error) {
	link = strings.TrimSpace(link)
	node, err := Parse(link)
	if err != nil {
		return nil, err
	}
	f := &Fields{Name: node.Name, Address: node.Address, Port: node.Port, Extra: map[string]string{}}
	i := strings.Index(link, "://")
	switch strings.ToLower(link[:i]) {
	case "vless", "trojan":
		u, _ := url.Parse(link)
		f.Protocol = strings.ToLower(u.Scheme)
		f.ID = u.User.Username()
		q := u.Query()
		take := func(k string) string { v := q.Get(k); q.Del(k); return v }
		f.Flow = take("flow")
		f.Network = normalNetwork(take("type"))
		f.Host, f.Path = take("host"), take("path")
		if sn := take("serviceName"); f.Network == "grpc" {
			f.Path = sn
		}
		f.Security = strings.ToLower(take("security"))
		if f.Security == "" {
			f.Security = map[string]string{"vless": "none", "trojan": "tls"}[f.Protocol]
		}
		f.SNI, f.Fingerprint, f.ALPN = take("sni"), take("fp"), take("alpn")
		f.PublicKey, f.ShortID, f.SpiderX = take("pbk"), take("sid"), take("spx")
		f.MLDSA65Verify = take("pqv")
		// "none" is what a link without it means.
		if f.Encryption = take("encryption"); f.Encryption == "none" {
			f.Encryption = ""
		}
		for k := range q {
			f.Extra[k] = q.Get(k)
		}
	case "vmess":
		raw, _ := b64(link[i+3:])
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		take := func(k string) string {
			v := m[k]
			delete(m, k)
			switch v := v.(type) {
			case string:
				return strings.TrimSpace(v)
			case float64:
				return strconv.FormatFloat(v, 'f', -1, 64)
			}
			return ""
		}
		f.Protocol = "vmess"
		f.ID = take("id")
		f.Method = take("scy")
		f.Network = normalNetwork(take("net"))
		f.Host, f.Path = take("host"), take("path")
		f.Security = "none"
		if t := take("tls"); t != "" && t != "none" {
			f.Security = t
		}
		f.SNI, f.Fingerprint, f.ALPN = take("sni"), take("fp"), take("alpn")
		for _, k := range []string{"v", "ps", "add", "port", "aid"} {
			delete(m, k)
		}
		for k := range m {
			if v := take(k); v != "" && !(k == "type" && v == "none") {
				f.Extra[k] = v
			}
		}
	case "ss":
		s := node.outbound["settings"].(map[string]any)["servers"].([]any)[0].(map[string]any)
		f.Protocol = "ss"
		f.Method, _ = s["method"].(string)
		f.ID, _ = s["password"].(string)
	}
	return f, nil
}

// ToLink builds the share link for form values, and checks it the way a
// pasted link is checked.
func (f *Fields) ToLink() (string, error) {
	addr := strings.Trim(strings.TrimSpace(f.Address), "[]")
	id := strings.TrimSpace(f.ID)
	if addr == "" || id == "" || f.Port < 1 || f.Port > 65535 {
		return "", errIncomplete()
	}
	hostport := net.JoinHostPort(addr, strconv.Itoa(f.Port))
	network := normalNetwork(f.Network)
	security := strings.ToLower(f.Security)
	var link string
	switch strings.ToLower(f.Protocol) {
	case "vless", "trojan":
		q := url.Values{}
		for k, v := range f.Extra {
			q.Set(k, v)
		}
		set := func(k, v string) {
			if v = strings.TrimSpace(v); v != "" {
				q.Set(k, v)
			}
		}
		if strings.EqualFold(f.Protocol, "vless") {
			q.Set("encryption", "none")
			set("encryption", f.Encryption)
			set("flow", f.Flow)
		}
		q.Set("type", network)
		// Host and path are kept for tcp as well: with an HTTP camouflage
		// header (headerType=http) they are part of the node.
		if network == "grpc" {
			set("serviceName", f.Path)
		} else {
			set("host", f.Host)
			set("path", f.Path)
		}
		if security == "" {
			security = map[string]string{"vless": "none", "trojan": "tls"}[strings.ToLower(f.Protocol)]
		}
		q.Set("security", security)
		if security != "none" {
			set("sni", f.SNI)
			set("fp", f.Fingerprint)
		}
		switch security {
		case "tls":
			set("alpn", f.ALPN)
		case "reality":
			if strings.TrimSpace(f.PublicKey) == "" {
				return "", errIncomplete()
			}
			set("pbk", f.PublicKey)
			set("sid", f.ShortID)
			set("spx", f.SpiderX)
			set("pqv", f.MLDSA65Verify)
		}
		u := url.URL{Scheme: strings.ToLower(f.Protocol), User: url.User(id), Host: hostport,
			RawQuery: q.Encode(), Fragment: strings.TrimSpace(f.Name)}
		link = u.String()
	case "vmess":
		m := map[string]string{}
		for k, v := range f.Extra {
			m[k] = v
		}
		m["v"], m["ps"], m["add"], m["port"], m["id"], m["aid"] = "2", strings.TrimSpace(f.Name), addr, strconv.Itoa(f.Port), id, "0"
		m["net"] = network
		if m["type"] == "" {
			m["type"] = "none"
		}
		m["scy"] = strings.TrimSpace(f.Method)
		if m["scy"] == "" {
			m["scy"] = "auto"
		}
		m["host"], m["path"] = strings.TrimSpace(f.Host), strings.TrimSpace(f.Path)
		m["tls"] = ""
		if security != "" && security != "none" {
			m["tls"] = security
			m["sni"], m["fp"], m["alpn"] = strings.TrimSpace(f.SNI), strings.TrimSpace(f.Fingerprint), strings.TrimSpace(f.ALPN)
		}
		b, err := json.Marshal(m)
		if err != nil {
			return "", err
		}
		link = "vmess://" + base64.StdEncoding.EncodeToString(b)
	case "ss", "shadowsocks":
		method := strings.TrimSpace(f.Method)
		if method == "" {
			return "", errIncomplete()
		}
		link = "ss://" + base64.RawURLEncoding.EncodeToString([]byte(method+":"+id)) + "@" + hostport
		if n := strings.TrimSpace(f.Name); n != "" {
			link += "#" + url.PathEscape(n)
		}
	default:
		return "", errIncomplete()
	}
	if _, err := Parse(link); err != nil {
		return "", err
	}
	return link, nil
}
