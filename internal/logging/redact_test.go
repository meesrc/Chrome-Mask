package logging

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"
	"testing"
)

const secret = "S3cretPw"

// A numeric password makes user:pass look like host:port, in either order.
func TestRedactNumericPassword(t *testing.T) {
	for _, m := range []string{
		"http://bob:48151@1.2.3.4:1080",
		"bob:48151@1.2.3.4:1080",
		"1.2.3.4:1080@bob:48151",
		"http://1.2.3.4:1080@bob:48151",
		"http://1.2.3.4:1080@bob.smith:48151",
	} {
		if got := Redact(m); strings.Contains(got, "48151") {
			t.Errorf("leaked: %q -> %q", m, got)
		}
	}
}

func leakyMessages() []string {
	_, malformed := url.Parse("http://bob:" + secret + " x@1.2.3.4:8080")
	return []string{
		"--proxy-server=http://bob:" + secret + "@1.2.3.4:8080 --lang=en",
		"socks5://bob:" + secret + "@1.2.3.4:1080",
		"HTTPS://bob:" + secret + "@proxy.example.com:443",
		"http://:" + secret + "@1.2.3.4:8080",
		"http://bob:p@" + secret + "@1.2.3.4:8080",        // "@" inside the password
		"http://bob:a/b" + secret + "@1.2.3.4:8080",       // "/" inside the password
		"http://bob:%40" + secret + "%2F@1.2.3.4:8080",    // percent-encoded
		"1.2.3.4:1080@bob:" + secret,                      // import shorthand
		"1.2.3.4:1080:bob:" + secret,                      // four-field shorthand
		"socks5://1.2.3.4:1080@bob:" + secret + " {note}", // scheme + shorthand
		"Proxy-Authorization: Basic " + secret,
		fmt.Sprintf("proxy setup: %v", malformed),
		"first line\n  args: --proxy-server=http://bob:" + secret + "@h:1",
	}
}

func TestRedactMasksEveryCredentialShape(t *testing.T) {
	for _, m := range leakyMessages() {
		if got := Redact(m); strings.Contains(got, secret) {
			t.Errorf("leaked: %q -> %q", m, got)
		}
	}
}

func TestRedactKeepsUsefulDetail(t *testing.T) {
	for _, m := range []string{
		"profile p1: proxy bridge http://127.0.0.1:51234 -> upstream with credentials",
		"--proxy-server=http://1.2.3.4:8080 --window-size=1280,800",
		"[onerror] boom @ http://wails.localhost/app.js:754:12 at f (app.js:10:5)",
		"--apps-gallery-url=https://chromewebstore.google.com",
	} {
		if got := Redact(m); got != m {
			t.Errorf("altered a harmless line: %q -> %q", m, got)
		}
	}
	if got := Redact("mail bob@example.com"); got != "mail bob@example.com" {
		t.Errorf("altered a plain e-mail address: %q", got)
	}
	got := Redact("http://bob:" + secret + "@1.2.3.4:8080")
	if !strings.Contains(got, "1.2.3.4:8080") {
		t.Errorf("host was lost, the line is useless for debugging: %q", got)
	}
}

// Every route onto disk, checked on the real file rather than on Redact alone.
func TestNoCredentialReachesTheFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetEnabled(false) })
	for _, m := range leakyMessages() {
		log.Printf("[JS] %s", m)
		Emergency("with log open: %s", m)
	}
	if err := SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	for _, m := range leakyMessages() {
		Emergency("with log closed: %v", errors.New(m))
	}
	b, err := os.ReadFile(FileName)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "***") {
		t.Fatal("nothing was logged; the test proves nothing")
	}
	if strings.Contains(string(b), secret) {
		t.Fatalf("credential on disk:\n%s", b)
	}
}
