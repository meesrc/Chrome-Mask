package browser

import (
	"os"
	"path/filepath"
	"runtime"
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

// Real asset names from adryfish/fingerprint-chromium release 148.0.7778.215.
// Picking the wrong one is a silent failure that only shows up as a 190MB
// download that cannot be launched, so pin the choice down here.
var releaseAssets = []string{
	"ungoogled-chromium-148.0.7778.215-1-x86_64.AppImage",
	"ungoogled-chromium-148.0.7778.215-1-x86_64_linux.tar.xz",
	"ungoogled-chromium_148.0.7778.215-1.1_installer_x64.exe",
	"ungoogled-chromium_148.0.7778.215-1.1_macos.dmg",
	"ungoogled-chromium_148.0.7778.215-1.1_windows_x64.zip",
}

func TestAssetPatternPicksExactlyOneAsset(t *testing.T) {
	pat := fpAssetPattern()

	var matched []string
	for _, name := range releaseAssets {
		if pat.MatchString(name) {
			matched = append(matched, name)
		}
	}
	if len(matched) != 1 {
		t.Fatalf("pattern %s matched %d assets (%v), want exactly 1", pat, len(matched), matched)
	}

	want := map[string]string{
		"windows": "ungoogled-chromium_148.0.7778.215-1.1_windows_x64.zip",
		"linux":   "ungoogled-chromium-148.0.7778.215-1-x86_64.AppImage",
		"darwin":  "ungoogled-chromium_148.0.7778.215-1.1_macos.dmg",
	}[runtime.GOOS]
	if want == "" {
		t.Skipf("no expectation recorded for GOOS=%s", runtime.GOOS)
	}
	if matched[0] != want {
		t.Errorf("selected %q, want %q", matched[0], want)
	}
}

// The Windows installer .exe must never be selected: it is an interactive
// installer, not an extractable archive.
func TestAssetPatternRejectsInstaller(t *testing.T) {
	if fpAssetPattern().MatchString("ungoogled-chromium_148.0.7778.215-1.1_installer_x64.exe") {
		t.Error("installer .exe must not be selected")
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
