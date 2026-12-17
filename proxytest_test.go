package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The lookup request must go through the proxy, and a reply that is not a real
// answer must not be reported as a working proxy.
func TestTestProxyReadsTheLookupReply(t *testing.T) {
	status, body, seen := 200, "", ""
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.String()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer proxy.Close()
	old := ipCheckURL
	ipCheckURL = "http://lookup.invalid/"
	defer func() { ipCheckURL = old }()

	for _, c := range []struct {
		status        int
		body          string
		ok            bool
		country, city string
		err           string
	}{
		{200, `{"ip":"1.2.3.4","country":"US","city":"Denver"}`, true, "US", "Denver", ""},
		{200, `{"ip":"1.2.3.4","country":"US"}`, true, "US", "", ""},
		{429, `{"error":{"code":429}}`, false, "", "", "err.ipService|429"},
		{200, `<html>blocked</html>`, false, "", "", "err.ipService|200"},
		{200, `{}`, false, "", "", "err.ipService|200"},
	} {
		status, body = c.status, c.body
		r := (&App{}).TestProxy(proxy.URL)
		if r.OK != c.ok || r.Country != c.country || r.City != c.city || r.Error != c.err {
			t.Errorf("%d %s: got %+v", c.status, c.body, r)
		}
		if seen != "http://lookup.invalid/" {
			t.Errorf("the request did not go through the proxy: %q", seen)
		}
	}
}
