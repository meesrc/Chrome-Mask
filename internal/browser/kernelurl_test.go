package browser

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func serveBytes(t *testing.T, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(srv.Close)
	return srv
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
	if _, err := InstallKernelFromURL(context.Background(), srv.URL, "", nil); err == nil {
		t.Fatal("plain http without a checksum was accepted")
	}
	again, err := InstallKernelFromURL(context.Background(), srv.URL, sumOf(body), nil)
	if err != nil || again.Path != k.Path || findBrowserBinary(again.Path) == "" {
		t.Fatalf("%+v %v", again, err)
	}
	entries, _ := os.ReadDir(downloadedDir())
	if len(entries) != 1 {
		t.Errorf("%d entries under custom-kernels, want 1", len(entries))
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
	_, err := InstallKernelFromURL(ctx, good.URL, "", nil)
	wantErr(t, err, "kernelUrlPlain")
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

	missing := httptest.NewServer(http.NotFoundHandler())
	defer missing.Close()
	_, err = InstallKernelFromURL(ctx, missing.URL, strings.Repeat("0", 64), nil)
	wantErr(t, err, "kernelDownload")

	old := maxCustomKernelSize
	maxCustomKernelSize = 10
	_, err = InstallKernelFromURL(ctx, good.URL, sumOf(body), nil)
	maxCustomKernelSize = old
	if err == nil {
		t.Fatal("a download past the size ceiling was accepted")
	}

	// None of that left anything behind or on offer.
	noDownloadStaging(t)
	if entries, _ := os.ReadDir(downloadedDir()); len(entries) != 0 {
		t.Errorf("failed downloads left %d entries", len(entries))
	}
}

func TestInstallKernelFromURLCancelled(t *testing.T) {
	withDataRoot(t, t.TempDir())
	resetChoice(t)
	ctx, cancel := context.WithCancel(context.Background())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), 1<<16))
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
	}))
	defer srv.Close()
	_, err := InstallKernelFromURL(ctx, srv.URL, strings.Repeat("0", 64), nil)
	if err != ErrKernelCancelled {
		t.Fatalf("got %v", err)
	}
	noDownloadStaging(t)
}
