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
	"time"
)

func kernelZip(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create("ungoogled/" + fpBinaryNames()[0])
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(bytes.Repeat([]byte("stub"), 1<<18))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// offer makes version the only listed kernel, served by h.
func offer(t *testing.T, version string, body []byte, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	if catalog() == nil {
		t.Skip("no tested kernels on this platform")
	}
	srv := httptest.NewServer(h)
	sum := sha256.Sum256(body)
	prev := testedKernels
	testedKernels = []KernelRelease{{Version: version, URL: srv.URL + "/k_windows_x64.zip",
		SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body)), Recommended: true}}
	t.Cleanup(func() { testedKernels = prev; srv.Close() })
	return srv
}

func resetChoice(t *testing.T) {
	t.Cleanup(func() { SetKernelPath(""); SetKernelVersion("") })
}

func noStaging(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(kernelsDir(), stagingDirName)); !os.IsNotExist(err) {
		t.Errorf("the staging directory was left behind (%v)", err)
	}
}

func TestInstallKernelOnce(t *testing.T) {
	withDataRoot(t, t.TempDir())
	resetChoice(t)
	body, hits := kernelZip(t), 0
	offer(t, "9.0.0.1", body, func(w http.ResponseWriter, _ *http.Request) { hits++; _, _ = w.Write(body) })

	for i := 0; i < 2; i++ {
		if err := InstallKernel(context.Background(), "9.0.0.1", nil); err != nil {
			t.Fatal(err)
		}
	}
	if hits != 1 {
		t.Errorf("downloaded %d times, want once", hits)
	}
	if st := GetFPStatus(); !st.Installed || st.Version != "9.0.0.1" {
		t.Errorf("status after install: %+v", st)
	}
	noStaging(t)
	if err := InstallKernel(context.Background(), "8.0.0.1", nil); err == nil {
		t.Error("a version that is not on the list must not be downloadable")
	}
}

// Whatever goes wrong, no new kernel appears and the old one is still in use.
func TestFailedInstallLeavesTheOldKernel(t *testing.T) {
	good := kernelZip(t)
	tampered := append(bytes.Clone(good[:len(good)-1]), good[len(good)-1]^1)
	notZip := []byte("not a zip at all")

	cases := []struct {
		name, want string
		body       []byte // what the list describes
		serve      func(w http.ResponseWriter, r *http.Request, cancel func())
	}{
		{"wrong hash", "err.kernelHash", good, func(w http.ResponseWriter, _ *http.Request, _ func()) { _, _ = w.Write(tampered) }},
		{"too long", "err.kernelHash", good, func(w http.ResponseWriter, _ *http.Request, _ func()) { _, _ = w.Write(append(bytes.Clone(good), 0)) }},
		{"404", "err.kernelDownload|HTTP 404", good, func(w http.ResponseWriter, _ *http.Request, _ func()) { w.WriteHeader(404) }},
		{"connection drops", "err.kernelDownload|", good, func(w http.ResponseWriter, _ *http.Request, _ func()) {
			w.Header().Set("Content-Length", "999999")
			_, _ = w.Write(good[:10])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}},
		{"stalls", "err.kernelStalled", good, func(w http.ResponseWriter, r *http.Request, _ func()) {
			_, _ = w.Write(good[:10])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}},
		{"cancelled", "err.kernelCancelled", good, func(w http.ResponseWriter, r *http.Request, cancel func()) {
			_, _ = w.Write(good[:10])
			w.(http.Flusher).Flush()
			cancel()
			<-r.Context().Done()
		}},
		{"bad archive", "extract:", notZip, func(w http.ResponseWriter, _ *http.Request, _ func()) { _, _ = w.Write(notZip) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withDataRoot(t, t.TempDir())
			resetChoice(t)
			prev := stallTimeout
			stallTimeout = 500 * time.Millisecond
			t.Cleanup(func() { stallTimeout = prev })
			fakeKernel(t, fpDir())
			writeVersion(t, "7.0.0.1")

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			offer(t, "9.0.0.1", c.body, func(w http.ResponseWriter, r *http.Request) { c.serve(w, r, cancel) })

			err := InstallKernel(ctx, "9.0.0.1", nil)
			if err == nil || !strings.HasPrefix(err.Error(), c.want) {
				t.Errorf("error = %v, want %s…", err, c.want)
			}
			if st := GetFPStatus(); !st.Installed || st.Version != "7.0.0.1" {
				t.Errorf("the old kernel is no longer in use: %+v", st)
			}
			if OfficialKernelInstalled("9.0.0.1") {
				t.Error("a failed download counts as installed")
			}
			noStaging(t)
		})
	}
}

// An app update must not swap the kernel under existing windows.
func TestExistingInstallIsKeptAndMarkedUntested(t *testing.T) {
	withDataRoot(t, t.TempDir())
	resetChoice(t)
	body := kernelZip(t)
	offer(t, "9.0.0.1", body, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) })
	fakeKernel(t, fpDir())
	writeVersion(t, "7.0.0.1")

	byVersion := func() map[string]KernelChoice {
		m := map[string]KernelChoice{}
		for _, c := range KernelChoices() {
			m[c.Version] = c
		}
		return m
	}
	got := byVersion()
	if c := got["7.0.0.1"]; !c.Selected || !c.Present || c.Tested || c.Recommended {
		t.Errorf("existing kernel: %+v", c)
	}
	if c := got["9.0.0.1"]; c.Selected || c.Present || !c.Tested || !c.Recommended || c.Size != int64(len(body)) {
		t.Errorf("listed kernel: %+v", c)
	}

	// Switching there and back uses what is on disk.
	if err := InstallKernel(context.Background(), "9.0.0.1", nil); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"9.0.0.1", "7.0.0.1"} {
		SetKernelVersion(v)
		if st := GetFPStatus(); st.Version != v || !byVersion()[v].Selected {
			t.Errorf("chose %s: %+v", v, st)
		}
	}

	// Once the old install turns out to be a listed version it is that version,
	// not a second entry.
	SetKernelVersion("")
	writeVersion(t, "9.0.0.1")
	if n := len(KernelChoices()); n != 1 {
		t.Errorf("%d choices, want 1: %+v", n, KernelChoices())
	}

	// A chosen version whose files are gone is reported, not replaced.
	SetKernelVersion("6.0.0.1")
	if st := GetFPStatus(); st.Installed {
		t.Errorf("a missing kernel fell back to %+v", st)
	}
	if c := byVersion()["6.0.0.1"]; !c.Selected || c.Present {
		t.Errorf("missing kernel: %+v", c)
	}
}
