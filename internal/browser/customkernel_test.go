package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// withDataRoot points the package at a scratch data directory for one test.
// dataRoot is package-level state, so it has to be restored.
func withDataRoot(t *testing.T, dir string) {
	t.Helper()
	prev := dataRoot
	dataRoot = dir
	t.Cleanup(func() { dataRoot = prev })
}

func fakeKernel(t *testing.T, dir string) {
	t.Helper()
	sub := filepath.Join(dir, "chromium_144.0.7559.132_windows_x64")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	name := "chrome"
	if runtime.GOOS == "windows" {
		name = "chrome.exe"
	}
	if err := os.WriteFile(filepath.Join(sub, name), []byte("stub"), 0755); err != nil {
		t.Fatal(err)
	}
}

// The managed install is the default and a self-built kernel sitting on disk
// must NOT displace it — that choice is the user's, made in settings. Silently
// switching engines would also switch the claimed Chrome version under every
// profile.
func TestCustomKernelIsNotUsedUntilSelected(t *testing.T) {
	root := t.TempDir()
	withDataRoot(t, root)

	custom := filepath.Join(root, customDirName)
	fakeKernel(t, custom)
	if err := os.WriteFile(filepath.Join(custom, fpVersionFil),
		[]byte("144.0.7559.132\n"), 0644); err != nil {
		t.Fatal(err)
	}

	managed := filepath.Join(root, fpDirName)
	fakeKernel(t, managed)
	if err := os.WriteFile(filepath.Join(managed, fpVersionFil),
		[]byte("148.0.7778.215\n"), 0644); err != nil {
		t.Fatal(err)
	}

	SetKernelPath("")
	t.Cleanup(func() { SetKernelPath("") })

	st := GetFPStatus()
	if !st.Installed {
		t.Fatal("the managed install should be reported")
	}
	if st.Custom {
		t.Errorf("nothing was selected, yet a custom kernel is reported: %+v", st)
	}
	if !hasPrefixPath(st.Path, filepath.Join(root, fpDirName)) {
		t.Errorf("binary %q should come from the managed install", st.Path)
	}
	if st.Version != "148.0.7778.215" {
		t.Errorf("version = %q, want the managed 148.0.7778.215", st.Version)
	}

	// Selecting it switches the binary AND the version together: the claimed
	// Chrome version has to follow the engine actually running.
	SetKernelPath(custom)
	st = GetFPStatus()
	if !st.Custom || !hasPrefixPath(st.Path, custom) {
		t.Errorf("after selecting, expected the custom kernel, got %+v", st)
	}
	if st.Version != "144.0.7559.132" {
		t.Errorf("version = %q, want the selected kernel's 144.0.7559.132", st.Version)
	}

	// A path that does not resolve reports nothing rather than quietly falling
	// back to a different browser than the one that was chosen.
	SetKernelPath(filepath.Join(root, "nope"))
	if st := GetFPStatus(); st.Installed {
		t.Errorf("a broken kernel path must not resolve to something else: %+v", st)
	}
}

func hasPrefixPath(path, prefix string) bool {
	rel, err := filepath.Rel(prefix, path)
	return err == nil && rel != ".." && !filepath.IsAbs(rel) &&
		len(rel) > 0 && rel[0] != '.'
}

// Capabilities are declared by the kernel, never guessed from its version: our
// 144 build spoofs screen.* and the official 148 does not.
func TestKernelCapsParsing(t *testing.T) {
	root := t.TempDir()
	withDataRoot(t, root)
	custom := filepath.Join(root, customDirName)
	if err := os.MkdirAll(custom, 0755); err != nil {
		t.Fatal(err)
	}
	SetKernelPath(custom)
	t.Cleanup(func() { SetKernelPath("") })

	// No file at all: an upstream release, no extra capabilities.
	if got := KernelCaps(); got != (Caps{}) {
		t.Errorf("without a capabilities file, caps must be empty, got %+v", got)
	}

	body := "# comment line\nscreen-spoofing\n\n  TRANSLATE  \nnot-a-capability\n"
	if err := os.WriteFile(filepath.Join(custom, capsFileName), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	got := KernelCaps()
	if !got.ScreenSpoofing || !got.Translate {
		t.Errorf("caps = %+v, want both set (comments, blanks, case and padding ignored)", got)
	}
}

// TestRealDataRootWiring checks the actual installed layout rather than a
// synthetic one: the directory names, the capabilities file and the version
// file all have to line up with what the app writes on disk, and a typo in any
// of them fails silently (the kernel just looks like an upstream release).
//
//	CM_DATA_ROOT=build/bin/chrome-mask-data go test ./internal/browser/ -run RealDataRoot -v
func TestRealDataRootWiring(t *testing.T) {
	root := os.Getenv("CM_DATA_ROOT")
	if root == "" {
		t.Skip("set CM_DATA_ROOT to the app's chrome-mask-data directory")
	}
	withDataRoot(t, root)
	SetKernelPath(filepath.Join(root, customDirName))
	t.Cleanup(func() { SetKernelPath("") })

	st := GetFPStatus()
	t.Logf("installed=%v custom=%v version=%q caps=%+v\n  path=%s",
		st.Installed, st.Custom, st.Version, st.Caps, st.Path)
	if !st.Installed {
		t.Fatal("no kernel found under the real data root")
	}
	if !st.Custom {
		t.Fatal("the self-built kernel was not picked up; check the chromium-kernel/ directory name")
	}
	// Only screen spoofing is asserted. Translate is deliberately left off in
	// the shipped capabilities file: the kernel patch lifts the API-key gates
	// so the menu appears, but the backend still needs a Google API key and
	// answers 403 without one — an offer that does nothing is worse than none.
	if !st.Caps.ScreenSpoofing {
		t.Fatalf("capabilities not read: %+v (check chromium-kernel/capabilities.txt)", st.Caps)
	}

	// And the flags that reach the browser as a result.
	p := sampleProfile()
	p.ScreenW, p.ScreenH = 2560, 1440
	args := buildFingerprintFlags(p, InstalledMajor(), st.Caps, true).Args
	w, ok := flagValue(args, "--fingerprint-screen-width")
	if !ok || w != "2560" {
		t.Errorf("--fingerprint-screen-width = %q (present=%v), want 2560", w, ok)
	}
	_, sent := flagValue(baseChromiumArgs("/tmp/x"), "--translate-script-url")
	if sent != st.Caps.Translate {
		t.Errorf("--translate-script-url sent=%v but the kernel declares translate=%v",
			sent, st.Caps.Translate)
	}
	t.Logf("flags: %v", args)
}

// A managed install alone must behave exactly as it did before this feature
// existed — no capabilities, so no new flags reach the browser.
func TestManagedKernelDeclaresNoCaps(t *testing.T) {
	root := t.TempDir()
	withDataRoot(t, root)
	SetKernelPath("")
	fakeKernel(t, filepath.Join(root, fpDirName))

	st := GetFPStatus()
	if st.Custom {
		t.Error("a managed install must not be reported as custom")
	}
	if st.Caps != (Caps{}) {
		t.Errorf("managed install must declare no capabilities, got %+v", st.Caps)
	}
	// Baseline flags (user-data-dir, no-first-run, no-default-browser-check,
	// disable-session-crashed-bubble, extension-mime-request-handling, and the
	// two --apps-gallery-* webstore flags) with nothing capability-gated on top.
	if got := len(baseChromiumArgs("/tmp/x")); got != 7 {
		t.Errorf("no capabilities means no capability-gated flags, got %d: %v", got, baseChromiumArgs("/tmp/x"))
	}
}
