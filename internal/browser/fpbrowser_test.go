package browser

import (
	"os"
	"path/filepath"
	"testing"
)

func writeVersion(t *testing.T, v string) {
	t.Helper()
	if err := os.MkdirAll(fpDir(), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fpDir(), fpVersionFil), []byte(v), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestInstalledMajorParsesVersionFile(t *testing.T) {
	dir := t.TempDir()
	old := dataRoot
	dataRoot = dir
	t.Cleanup(func() { dataRoot = old })

	if got := InstalledMajor(); got != 0 {
		t.Errorf("InstalledMajor with no install = %d, want 0", got)
	}

	fakeKernel(t, fpDir())
	writeVersion(t, "148.0.7778.215")
	if got := InstalledMajor(); got != 148 {
		t.Errorf("InstalledMajor = %d, want 148", got)
	}
	if got := InstalledVersion(); got != "148.0.7778.215" {
		t.Errorf("InstalledVersion = %q, want %q", got, "148.0.7778.215")
	}

	// A malformed file must degrade to "unknown" rather than a bogus number,
	// because the flag builder treats 0 as "stay conservative".
	writeVersion(t, "not-a-version")
	if got := InstalledMajor(); got != 0 {
		t.Errorf("InstalledMajor on malformed version = %d, want 0", got)
	}
}
