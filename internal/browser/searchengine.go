package browser

import (
	"encoding/json"
	"path/filepath"

	"github.com/ghostmask/ghostmask/internal/fsutil"
)

// defaultSearchTemplateURL is the Google entry seeded as every new profile's
// default search provider. Fields mirror Chromium's TemplateURLData dictionary.
//
//   - prepopulate_id 0 marks it a fully custom engine, so Chromium doesn't try
//     to reconcile it against the prepopulated table ungoogled-chromium strips.
//   - is_active 1 (ActiveStatus::kTrue) is required for the engine to be default.
//   - {searchTerms} is Chromium's query placeholder.
var defaultSearchTemplateURL = map[string]any{
	"short_name":           "Google",
	"keyword":              "google.com",
	"url":                  "https://www.google.com/search?q={searchTerms}",
	"suggestions_url":      "https://www.google.com/complete/search?output=chrome&q={searchTerms}",
	"favicon_url":          "https://www.google.com/favicon.ico",
	"safe_for_autoreplace": false,
	"id":                   "1",
	"prepopulate_id":       0,
	"is_active":            1,
	"input_encodings":      []string{"UTF-8"},
	"sync_guid":            "chrome-mask-google-default-0001",
	"date_created":         "0",
	"last_modified":        "0",
}

// initialPreferences is the first-run seed Chromium reads from an
// `initial_preferences` file next to its binary. The distribution block
// suppresses the first-run UI (welcome tab, shortcut/default-browser prompts) so
// dropping --no-first-run doesn't spam the user.
func initialPreferences() map[string]any {
	return map[string]any{
		"distribution": map[string]any{
			"suppress_first_run_bubble":                 true,
			"suppress_first_run_default_browser_prompt": true,
			"do_not_create_desktop_shortcut":            true,
			"do_not_create_quick_launch_shortcut":       true,
			"do_not_create_taskbar_shortcut":            true,
			"make_chrome_default":                       false,
			"import_search_engine":                      false,
			"import_history":                            false,
			"import_bookmarks":                          false,
			"import_home_page":                          false,
		},
		"default_search_provider_data": map[string]any{
			"template_url_data": defaultSearchTemplateURL,
		},
		// "Offer to save passwords and passkeys" — ungoogled-chromium ships with
		// it off, so every new profile silently never prompts. Seeded here the
		// same way as the search engine: applied through Chromium's own
		// PrefService on the profile's first run, and only then, so a user who
		// later turns it off stays off.
		"credentials_enable_service": true,
	}
}

// ensureInitialPreferences gives fresh profiles a working Google omnibox search.
//
// Why this indirection instead of writing the profile's Preferences directly:
// fingerprint-chromium is ungoogled-chromium, which ships NO search engines and
// no default provider, so a typed query is treated as a hostname —
// "浏览器环境检测" navigates to http://xn--m7rw2cl5z6ieqa709gm32b/ instead of
// searching. The default search provider is a *protected* preference: writing it
// into Default/Preferences ourselves gets reset by Chromium 148's tamper
// protection (the hash is DPAPI-encrypted, not forgeable). The supported path is
// an `initial_preferences` file next to the binary — Chromium applies it through
// its own PrefService on a profile's first run and computes the valid protection
// hash itself, so the engine sticks (it lands in the profile's Web Data keyword
// DB with default_search_provider.guid pointing at it).
//
// The file lives beside whatever binary resolveBrowserPath picked and is
// rewritten each launch (idempotent, and it must be recreated after a kernel
// upgrade re-extracts the install). It only takes effect on a profile's first
// run, so existing profiles keep whatever engine the user has chosen.
//
// IMPORTANT: this only works because the launcher does NOT pass --no-first-run —
// that flag skips initial_preferences processing entirely.
func ensureInitialPreferences(binaryPath string) error {
	if binaryPath == "" {
		return nil
	}
	dst := filepath.Join(filepath.Dir(binaryPath), "initial_preferences")
	b, err := json.Marshal(initialPreferences())
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(dst, b, 0644)
}
