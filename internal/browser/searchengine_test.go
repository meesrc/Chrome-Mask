package browser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEnsureInitialPreferencesWritesGoogleNextToBinary(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "chrome.exe")

	if err := ensureInitialPreferences(binary); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "initial_preferences"))
	if err != nil {
		t.Fatalf("initial_preferences not written beside binary: %v", err)
	}
	var prefs map[string]any
	if err := json.Unmarshal(b, &prefs); err != nil {
		t.Fatalf("initial_preferences is not valid JSON: %v", err)
	}

	// default_search_provider_data.template_url_data.url — what Chromium reads
	// on first run to route omnibox queries.
	dsp, ok := prefs["default_search_provider_data"].(map[string]any)
	if !ok {
		t.Fatal("missing default_search_provider_data")
	}
	tpl, ok := dsp["template_url_data"].(map[string]any)
	if !ok {
		t.Fatal("missing template_url_data")
	}
	if got := tpl["url"]; got != "https://www.google.com/search?q={searchTerms}" {
		t.Fatalf("search url = %v, want Google with {searchTerms}", got)
	}

	// The distribution block must suppress first-run UI, since the launcher no
	// longer passes --no-first-run.
	dist, ok := prefs["distribution"].(map[string]any)
	if !ok {
		t.Fatal("missing distribution block")
	}
	if dist["suppress_first_run_default_browser_prompt"] != true {
		t.Fatal("first-run default-browser prompt not suppressed")
	}

	// "Offer to save passwords and passkeys" must be seeded on: ungoogled ships
	// it off, and a browser that silently never offers to save a login is a
	// papercut every new profile would repeat.
	if prefs["credentials_enable_service"] != true {
		t.Fatal("credentials_enable_service not seeded to true")
	}
}

func TestEnsureInitialPreferencesEmptyPathIsNoop(t *testing.T) {
	// resolveBrowserPath can return "" when nothing is installed; seeding must
	// not panic or error in that case (the launch will fail separately).
	if err := ensureInitialPreferences(""); err != nil {
		t.Fatalf("empty path should be a no-op, got %v", err)
	}
}

func TestBaseChromiumArgsKeepsNoFirstRun(t *testing.T) {
	// Without it, ungoogled-chromium opens chrome://ungoogled-first-run/ on a
	// profile's first launch. initial_preferences still gets applied, because
	// primeProfile performs the first run separately and without a window.
	var found bool
	for _, a := range baseChromiumArgs("/tmp/x") {
		if a == "--no-first-run" {
			found = true
		}
	}
	if !found {
		t.Fatal("baseChromiumArgs must pass --no-first-run (else the ungoogled first-run tab opens)")
	}
}

// The Web Store's install button cannot work on ungoogled-chromium (the
// private install API is stripped), so navigating to a .crx is the only way to
// install an extension — and without this switch the .crx just downloads as a
// regular file with no hint of why nothing happened.
func TestBaseChromiumArgsPromptForCRXInstall(t *testing.T) {
	for _, a := range baseChromiumArgs("/tmp/x") {
		if a == "--extension-mime-request-handling=always-prompt-for-install" {
			return
		}
	}
	t.Fatal("baseChromiumArgs must make .crx navigation prompt for install")
}

// One-click installs from the real Chrome Web Store need webstorePrivate/
// management granted to the store origin (--apps-gallery-url, via the delegated
// availability check) and the CRX download pointed back at the live Google
// endpoint (--apps-gallery-update-url). Both kernels are ungoogled, whose
// domain substitution otherwise leaves the store's install button dead.
func TestBaseChromiumArgsReenablesWebStore(t *testing.T) {
	args := baseChromiumArgs("/tmp/x")
	want := map[string]string{
		"--apps-gallery-url":        "https://chromewebstore.google.com",
		"--apps-gallery-update-url": "https://clients2.google.com/service/update2/crx",
	}
	for flag, expected := range want {
		got, ok := flagValue(args, flag)
		if !ok {
			t.Errorf("missing %s: the store install button stays dead without it", flag)
			continue
		}
		if got != expected {
			t.Errorf("%s = %q, want %q", flag, got, expected)
		}
	}
}

// No translate switches, and nothing from Chromium's unsupported-switch list.
// Built-in translation cannot be made to work in this kernel (see the comment
// on baseChromiumArgs for what was tried), and --translate-security-origin in
// particular makes the browser hang a yellow "unsupported command-line flag"
// banner over every window.
func TestBaseChromiumArgsCarriesNoTranslateFlags(t *testing.T) {
	for _, a := range baseChromiumArgs("/tmp/x") {
		low := strings.ToLower(a)
		if strings.Contains(low, "translate") || strings.Contains(low, "optimization-guide") {
			t.Fatalf("translate cannot work in this kernel; drop the flag: %q", a)
		}
	}
}

// TestPrimeProfileWithRealKernel exercises the priming run against the actual
// fingerprint-chromium binary: it must apply initial_preferences (giving the
// profile a Google default search engine) and exit on its own without ever
// showing a window. Point CM_E2E_KERNEL at chrome.exe to enable:
//
//	CM_E2E_KERNEL=...\fp-chromium\...\chrome.exe go test ./internal/browser/ -run RealKernel -v
func TestPrimeProfileWithRealKernel(t *testing.T) {
	kernel := os.Getenv("CM_E2E_KERNEL")
	if kernel == "" {
		t.Skip("set CM_E2E_KERNEL to a fingerprint-chromium chrome.exe to run this")
	}
	if _, err := os.Stat(kernel); err != nil {
		t.Fatalf("kernel not found: %v", err)
	}
	if err := ensureInitialPreferences(kernel); err != nil {
		t.Fatalf("write initial_preferences: %v", err)
	}

	udd := t.TempDir()
	start := time.Now()
	if err := primeProfile(kernel, udd); err != nil {
		t.Fatalf("prime: %v", err)
	}
	t.Logf("priming run finished on its own in %s", time.Since(start).Round(time.Millisecond))

	prefs := filepath.Join(udd, "Default", "Preferences")
	b, err := os.ReadFile(prefs)
	if err != nil {
		t.Fatalf("priming did not produce Preferences: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("Preferences is not valid JSON: %v", err)
	}
	dsp, _ := got["default_search_provider_data"].(map[string]any)
	tpl, _ := dsp["template_url_data"].(map[string]any)
	if tpl == nil || tpl["url"] != "https://www.google.com/search?q={searchTerms}" {
		t.Fatalf("priming did not apply the Google search engine: %v", dsp)
	}
	// Chromium only rewrites protected prefs it distrusts; a reset here would
	// mean the seed was rejected.
	if strings.Contains(string(b), "preferences_reset") {
		t.Error("Preferences records a reset — the seeded engine was rejected")
	}

	// A second call must be a no-op now that the profile has had its first run.
	if err := primeProfile(filepath.Join(udd, "no-such-browser.exe"), udd); err != nil {
		t.Fatalf("second prime should short-circuit, got %v", err)
	}
	t.Log("real kernel: primed headlessly, Google DSE applied, re-prime skipped")
}

func TestPrimeProfileSkipsAlreadyPrimedProfile(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "Default"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Default", "Preferences"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	// A bogus browser path proves nothing was executed: an already-primed
	// profile must return before touching the binary.
	if err := primeProfile(filepath.Join(dir, "no-such-browser.exe"), dir); err != nil {
		t.Fatalf("primed profile should be a no-op, got %v", err)
	}
}
