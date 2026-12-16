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
	if err := NewApp().SetKernelPath("somewhere"); err != nil {
		t.Fatal(err)
	}
}
