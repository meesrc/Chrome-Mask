package browser

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// serveTLS starts an https server whose certificate the kernel downloader
// trusts for the rest of the test. httptest gives every TLS server the same
// certificate, so one trusted pool covers them all.
func serveTLS(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	old := downloadClient
	downloadClient = &http.Client{Transport: srv.Client().Transport, CheckRedirect: noDowngrade}
	t.Cleanup(func() { downloadClient = old })
	return srv
}

func serveBytes(t *testing.T, body []byte) *httptest.Server {
	t.Helper()
	return serveTLS(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
}

func sumOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func noDownloadStaging(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(downloadedDir(), stagingDirName)); !os.IsNotExist(err) {
		t.Errorf("the staging directory was left behind (%v)", err)
	}
}

func wantErr(t *testing.T, err error, name string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), name) {
		t.Fatalf("got %v, want %s", err, name)
	}
}

func TestInstallKernelFromURL(t *testing.T) {
	withDataRoot(t, t.TempDir())
	resetChoice(t)
	body := kernelZip(t)
	srv := serveBytes(t, body)

	var phases []string
	k, err := InstallKernelFromURL(context.Background(), " "+srv.URL+"/any-name?token=x ", strings.ToUpper(sumOf(body)),
		func(phase string, _, _ int64) { phases = append(phases, phase) })
	if err != nil {
		t.Fatal(err)
	}
	if findBrowserBinary(k.Path) == "" || !strings.HasPrefix(k.Path, downloadedDir()) {
		t.Fatalf("installed at %q", k.Path)
	}
	if phases[0] != "download" || phases[len(phases)-1] != "done" {
		t.Errorf("phases %v", phases)
	}
	noDownloadStaging(t)

	// Downloading does not select it, and it is offered afterwards.
	if KernelPath() != "" {
		t.Error("the download was selected")
	}
	var seen *KernelChoice
	for _, c := range KernelChoices() {
		if c.Path == k.Path {
			c := c
			seen = &c
		}
	}
	if seen == nil || seen.Kind != "custom" || !seen.Present || seen.Selected {
		t.Fatalf("not offered as expected: %+v", seen)
	}
	SetKernelPath(k.Path)
	n := 0
	for _, c := range KernelChoices() {
		if c.Path == k.Path {
			n++
			if !c.Selected {
				t.Error("not shown as selected")
			}
		}
	}
	if n != 1 {
		t.Errorf("listed %d times once selected, want 1", n)
	}

	// The same kernel again replaces the copy rather than failing or piling up.
	again, err := InstallKernelFromURL(context.Background(), srv.URL, sumOf(body), nil)
	if err != nil || again.Path != k.Path || findBrowserBinary(again.Path) == "" {
		t.Fatalf("%+v %v", again, err)
	}
	entries, _ := os.ReadDir(downloadedDir())
	if len(entries) != 1 {
		t.Errorf("%d entries under custom-kernels, want 1", len(entries))
	}

	// The checksum is optional over https.
	bare, err := InstallKernelFromURL(context.Background(), srv.URL, "", nil)
	if err != nil || bare.Path != k.Path || findBrowserBinary(bare.Path) == "" {
		t.Fatalf("without a checksum: %+v %v", bare, err)
	}
}

func TestInstallKernelFromURLRefusals(t *testing.T) {
	withDataRoot(t, t.TempDir())
	resetChoice(t)
	body := kernelZip(t)
	good := serveBytes(t, body)
	ctx := context.Background()

	for _, bad := range []string{"", "not a url", "ftp://h/k.zip", "file:///c:/k.zip", "https://"} {
		_, err := InstallKernelFromURL(ctx, bad, "", nil)
		wantErr(t, err, "kernelUrl")
	}
	// Plain http, even with a checksum: refused before anything is fetched.
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer plain.Close()
	_, err := InstallKernelFromURL(ctx, plain.URL, sumOf(body), nil)
	wantErr(t, err, "kernelUrl")
	// Nor may an https address hand the download on to plain http.
	hop := serveTLS(t, http.RedirectHandler(plain.URL+"/k.zip", http.StatusFound))
	_, err = InstallKernelFromURL(ctx, hop.URL, sumOf(body), nil)
	wantErr(t, err, "kernelDownload")
	_, err = InstallKernelFromURL(ctx, good.URL, "abc", nil)
	wantErr(t, err, "kernelSha")
	_, err = InstallKernelFromURL(ctx, good.URL, strings.Repeat("0", 64), nil)
	wantErr(t, err, "kernelHash")

	junk := []byte("<html>404</html>")
	_, err = InstallKernelFromURL(ctx, serveBytes(t, junk).URL, sumOf(junk), nil)
	wantErr(t, err, "kernelNotZip")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("readme.txt")
	_, _ = w.Write([]byte("no browser here"))
	_ = zw.Close()
	_, err = InstallKernelFromURL(ctx, serveBytes(t, buf.Bytes()).URL, sumOf(buf.Bytes()), nil)
	wantErr(t, err, "kernelNoExe")

	missing := serveTLS(t, http.NotFoundHandler())
	_, err = InstallKernelFromURL(ctx, missing.URL, strings.Repeat("0", 64), nil)
	wantErr(t, err, "kernelDownload")

	old := maxCustomKernelSize
	maxCustomKernelSize = 10
	_, err = InstallKernelFromURL(ctx, good.URL, sumOf(body), nil)
	maxCustomKernelSize = old
	if err == nil {
		t.Fatal("a download past the size ceiling was accepted")
	}

	// None of that left anything behind or on offer, not even the empty
	// custom-kernels directory.
	noDownloadStaging(t)
	if _, err := os.Stat(downloadedDir()); !os.IsNotExist(err) {
		t.Errorf("failed downloads left %s behind (%v)", downloadedDir(), err)
	}
}

func TestInstallKernelFromURLCancelled(t *testing.T) {
	withDataRoot(t, t.TempDir())
	resetChoice(t)
	ctx, cancel := context.WithCancel(context.Background())
	srv := serveTLS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), 1<<16))
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
	}))
	_, err := InstallKernelFromURL(ctx, srv.URL, strings.Repeat("0", 64), nil)
	if err != ErrKernelCancelled {
		t.Fatalf("got %v", err)
	}
	noDownloadStaging(t)
	if _, err := os.Stat(downloadedDir()); !os.IsNotExist(err) {
		t.Errorf("a cancelled download left %s behind (%v)", downloadedDir(), err)
	}
}

// Replacing a kernel that fails at the last step keeps the one already there.
func TestInstallKernelFromURLKeepsTheOldKernelWhenTheSwapFails(t *testing.T) {
	withDataRoot(t, t.TempDir())
	resetChoice(t)
	body := kernelZip(t)
	srv := serveBytes(t, body)
	k, err := InstallKernelFromURL(context.Background(), srv.URL, sumOf(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(k.Path, "mine.txt")
	if err := os.WriteFile(marker, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	oldRetry := renameRetry
	renameRetry = func(from, to string) error {
		if strings.HasSuffix(from, "kernel") {
			return errors.New("simulated: the new kernel cannot be moved in")
		}
		return oldRetry(from, to)
	}
	defer func() { renameRetry = oldRetry }()
	if _, err := InstallKernelFromURL(context.Background(), srv.URL, sumOf(body), nil); err == nil {
		t.Fatal("the failed swap reported success")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("the kernel that was there is gone: %v", err)
	}
	noDownloadStaging(t)
}
