package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghostmask/ghostmask/internal/browser"
	"github.com/ghostmask/ghostmask/internal/fingerprint"
	"github.com/ghostmask/ghostmask/internal/model"
)

func writeKernel(t *testing.T, dir, version string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"version.txt": version, "bin/chrome.exe": "stub"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

// Switching kernels used to leave loaded profiles on the old version until a
// restart: the UA said 151 while client hints said 148.
func TestSwitchingKernelUpdatesLoadedProfiles(t *testing.T) {
	inTempWorkdir(t)
	_, prev := fingerprint.KernelVersion()
	t.Cleanup(func() { fingerprint.SetKernelVersion(prev); browser.SetKernelPath("") })

	writeKernel(t, filepath.Join(dataDir, "fp-chromium"), "148.0.7778.215")
	custom := filepath.Join(dataDir, "chromium-kernel")
	writeKernel(t, custom, "151.0.7922.71")

	app := NewApp()
	p := fingerprint.Random("w")
	if p.BrowserFullVersion != "148.0.7778.215" {
		t.Fatalf("setup: new profile claims %s", p.BrowserFullVersion)
	}
	if err := app.store.Put(p); err != nil {
		t.Fatal(err)
	}

	check := func(when, full, major string, p *model.Profile) {
		t.Helper()
		if p.BrowserFullVersion != full || p.BrowserVersion != major ||
			!strings.Contains(p.UserAgent, "Chrome/"+major+".0.0.0") {
			t.Errorf("%s: full=%s major=%s ua=%s, want all %s", when,
				p.BrowserFullVersion, p.BrowserVersion, p.UserAgent, full)
		}
	}
	if err := app.SetKernelPath(custom); err != nil {
		t.Fatal(err)
	}
	check("after switching", "151.0.7922.71", "151", app.GetProfiles()[0])
	check("after a restart", "151.0.7922.71", "151", NewApp().GetProfiles()[0])
	if err := app.SetKernelPath(""); err != nil {
		t.Fatal(err)
	}
	check("after switching back", "148.0.7778.215", "148", app.GetProfiles()[0])
}

func TestSwitchingKernelWhileLockedDoesNotCrash(t *testing.T) {
	inTempWorkdir(t)
	_, prev := fingerprint.KernelVersion()
	t.Cleanup(func() { fingerprint.SetKernelVersion(prev); browser.SetKernelPath("") })
	app := NewApp()
	if err := app.SetAccessPassword("", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := NewApp().SetKernelPath(filepath.Join(dataDir, "somewhere")); err != nil {
		t.Fatal(err)
	}
}

func TestKernelPathMustBeInsideTheDataDirectory(t *testing.T) {
	inTempWorkdir(t)
	_, prev := fingerprint.KernelVersion()
	t.Cleanup(func() { fingerprint.SetKernelVersion(prev); browser.SetKernelPath("") })
	app := NewApp()
	outside, _ := filepath.Abs("elsewhere")
	for _, p := range []string{"elsewhere", outside, dataDir, filepath.Join(dataDir, ".."), filepath.Join(dataDir, "..", "elsewhere"), `C:\Program Files\Chromium`} {
		if err := app.SetKernelPath(p); err == nil || !strings.Contains(err.Error(), "kernelOutside") {
			t.Errorf("%q: got %v", p, err)
		}
	}
	if browser.KernelPath() != "" {
		t.Errorf("a refused path was applied: %q", browser.KernelPath())
	}
	inside, _ := filepath.Abs(filepath.Join(dataDir, "custom-kernels", "1.2.3.4"))
	for _, p := range []string{filepath.Join(dataDir, "chromium-kernel"), inside} {
		if err := app.SetKernelPath(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	if err := app.SetKernelPath(""); err != nil {
		t.Fatal(err)
	}
}

// The choice survives a restart, changes the version profiles claim, and a
// refused switch changes nothing.
func TestSelectingAnOfficialKernel(t *testing.T) {
	inTempWorkdir(t)
	_, prev := fingerprint.KernelVersion()
	t.Cleanup(func() {
		fingerprint.SetKernelVersion(prev)
		browser.SetKernelPath("")
		browser.SetKernelVersion("")
	})
	writeKernel(t, filepath.Join(dataDir, "fp-chromium"), "148.0.0.1")
	writeKernel(t, filepath.Join(dataDir, "fp-kernels", "150.0.0.1"), "150.0.0.1")

	app := NewApp()
	p := fingerprint.Random("Shop A")
	p.UserDataDir = filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(p.UserDataDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := app.store.Put(p); err != nil {
		t.Fatal(err)
	}
	claims := func(when, want string) {
		t.Helper()
		for _, a := range []*App{app, NewApp()} {
			if got := a.GetProfiles()[0].BrowserFullVersion; got != want {
				t.Errorf("%s: profile claims %s, want %s", when, got, want)
			}
		}
	}
	claims("before any choice", "148.0.0.1")
	if err := app.SelectKernel("150.0.0.1"); err != nil {
		t.Fatal(err)
	}
	claims("after switching", "150.0.0.1")

	if err := os.WriteFile(filepath.Join(p.UserDataDir, "Last Version"), []byte("150.0.0.1"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := app.KernelConflicts("", "148.0.0.1"); len(got) != 1 || got[0] != "Shop A" {
		t.Errorf("conflicts with 148 = %v, want the window", got)
	}
	if got := app.KernelConflicts(filepath.Join(dataDir, "fp-chromium"), ""); len(got) != 1 {
		t.Errorf("conflicts by path = %v, want the window", got)
	}
	if got := app.KernelConflicts("", "150.0.0.1"); len(got) != 0 {
		t.Errorf("conflicts with 150 = %v, want none", got)
	}

	if app.SelectKernel("151.0.0.1") == nil || app.InstallKernel("151.0.0.1") == nil {
		t.Error("an unknown version was accepted")
	}
	claims("after refused switches", "150.0.0.1")
}
