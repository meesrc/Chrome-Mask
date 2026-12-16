package model

type Proxy struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	URL        string `json:"url"`         // http://user:pass@host:port or socks5://...
	Type       string `json:"type"`        // http / https / socks5
	Note       string `json:"note"`
	LastTested int64  `json:"lastTested"`  // unix seconds, 0 if never
	LastOK     bool   `json:"lastOk"`
	LastIP     string `json:"lastIp"`
	LastGeo    string `json:"lastGeo"`     // "United States / New York"
	LastMs     int    `json:"lastMs"`
	LastError  string `json:"lastError"`
}
