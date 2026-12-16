package main

import "testing"

// A 7-character line used to panic here: the guard was
// `len(line) >= 7 && (line[:7] == "http://" || line[:8] == "https://")`,
// so any 7-char input that wasn't exactly "http://" fell through to line[:8]
// and sliced out of range. Bulk proxy import made that reachable from the UI.
func TestNormalizeProxyLineDoesNotPanicOnShortInput(t *testing.T) {
	for _, in := range []string{
		"", "h", "1.2.3.4", "http://", "https:/", "socks5:/", "a:b:c:d:e",
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("normalizeProxyLine(%q) panicked: %v", in, r)
				}
			}()
			normalizeProxyLine(in)
		}()
	}
}

func TestNormalizeProxyLine(t *testing.T) {
	cases := []struct{ in, want string }{
		{"http://h:1", "http://h:1"},
		{"https://h:1", "https://h:1"},
		{"socks5://h:1", "socks5://h:1"},
		{"socks5h://h:1", "socks5h://h:1"},
		{"1.2.3.4:8080", "http://1.2.3.4:8080"},
		{"1.2.3.4:8080:bob:pw", "http://bob:pw@1.2.3.4:8080"},
		{"1.2.3.4", ""},
		{"", ""},

		// The promoted shorthand: address first, credentials after the '@'.
		{"1.2.3.4:1080@user:pass", "http://user:pass@1.2.3.4:1080"},
		{"socks5://1.2.3.4:1080@user:pass", "socks5://user:pass@1.2.3.4:1080"},
		// The standard URL order keeps working, with and without a scheme.
		{"user:pass@1.2.3.4:1080", "http://user:pass@1.2.3.4:1080"},
		{"http://user:pass@1.2.3.4:1080", "http://user:pass@1.2.3.4:1080"},
		// Numeric password makes both sides look like host:port; the dotted
		// side is the address, whichever side it is on.
		{"1.2.3.4:1080@user:1234", "http://user:1234@1.2.3.4:1080"},
		{"http://user:1234@1.2.3.4:1080", "http://user:1234@1.2.3.4:1080"},
		// '@' but no address on either side: rejected, not mangled.
		{"user:pass@other:creds", ""},
	}
	for _, c := range cases {
		if got := normalizeProxyLine(c.in); got != c.want {
			t.Errorf("normalizeProxyLine(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
