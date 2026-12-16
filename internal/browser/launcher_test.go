package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghostmask/ghostmask/internal/model"
)

func has(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func TestStartupArgs(t *testing.T) {
	cases := []struct {
		name        string
		profile     model.Profile
		wantRestore bool
		wantURL     string // "" means no URL argument at all
	}{
		{
			name:        "restore on, no start url: hand the window to the session",
			profile:     model.Profile{RestoreTabs: true},
			wantRestore: true,
			wantURL:     "",
		},
		{
			name:        "restore off, no start url: explicit blank tab",
			profile:     model.Profile{RestoreTabs: false},
			wantRestore: false,
			wantURL:     "about:blank",
		},
		{
			name:        "start url is opened alongside a restored session",
			profile:     model.Profile{RestoreTabs: true, StartURL: "https://example.com"},
			wantRestore: true,
			wantURL:     "https://example.com",
		},
		{
			name:        "start url only",
			profile:     model.Profile{StartURL: "https://example.com"},
			wantRestore: false,
			wantURL:     "https://example.com",
		},
		{
			name:        "whitespace-only start url counts as empty",
			profile:     model.Profile{RestoreTabs: true, StartURL: "   "},
			wantRestore: true,
			wantURL:     "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			args := startupArgs(&c.profile)
			if got := has(args, "--restore-last-session"); got != c.wantRestore {
				t.Errorf("--restore-last-session = %v, want %v (args %v)", got, c.wantRestore, args)
			}
			var urls []string
			for _, a := range args {
				if !strings.HasPrefix(a, "--") {
					urls = append(urls, a)
				}
			}
			if c.wantURL == "" {
				if len(urls) != 0 {
					t.Errorf("expected no URL argument, got %v", urls)
				}
				return
			}
			if len(urls) != 1 || urls[0] != c.wantURL {
				t.Errorf("URL args = %v, want [%s]", urls, c.wantURL)
			}
		})
	}
}

// The fingerprint-test page used to be the default start URL, so every launch
// announced what the profile was for. Nothing should reintroduce it.
func TestStartupArgsHasNoBuiltInStartPage(t *testing.T) {
	args := startupArgs(&model.Profile{RestoreTabs: true})
	for _, a := range args {
		if strings.Contains(a, "creepjs") || strings.Contains(a, "http") {
			t.Fatalf("unexpected default page in launch args: %v", args)
		}
	}
}

func TestAlignVersionNeverMixesMajors(t *testing.T) {
	const kernel = "151.0.7922.71"
	stale := &model.Profile{ID: "p", BrowserVersion: "148", BrowserFullVersion: "148.0.7778.215"}
	got := alignVersion(stale, kernel)
	args := buildFingerprintFlags(got, majorOf(kernel), Caps{}, true).Args
	if v, _ := flagValue(args, "--fingerprint-brand-version"); v != kernel {
		t.Errorf("brand version = %q, want the kernel's %q", v, kernel)
	}
	if stale.BrowserFullVersion != "148.0.7778.215" {
		t.Error("the stored profile was modified; launching must not edit it")
	}
	if got := alignVersion(&model.Profile{}, kernel); got.BrowserFullVersion != kernel {
		t.Errorf("a profile with no version must take the kernel's, got %q", got.BrowserFullVersion)
	}
	same := &model.Profile{BrowserFullVersion: "151.0.1.2"}
	if alignVersion(same, kernel) != same {
		t.Error("a build within the same major is coherent and must be left alone")
	}
	if alignVersion(stale, "") != stale {
		t.Error("an unknown kernel version is no reason to change anything")
	}
}

func TestStartPageIsNotOpenedOnTopOfItsRestoredCopy(t *testing.T) {
	const url = "https://shop.example/"
	opens := func(exitType, saved string, restore bool) bool {
		dir := t.TempDir()
		sessions := filepath.Join(dir, "Default", "Sessions")
		if err := os.MkdirAll(sessions, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{
			filepath.Join(dir, "Default", "Preferences"): `{"profile":{"exit_type":"` + exitType + `"}}`,
			filepath.Join(sessions, "Session_1"):         "SNSS\x00" + url,
			filepath.Join(sessions, "Session_2"):         "SNSS\x00" + saved,
		} {
			if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		args := startupArgs(&model.Profile{UserDataDir: dir, StartURL: url, RestoreTabs: restore})
		return args[len(args)-1] == url
	}
	if opens("Normal", url, true) {
		t.Error("the start page is restored and opened again: one more tab per launch")
	}
	if !opens("Normal", "https://other.example/", true) {
		t.Error("a start page missing from the latest session must be opened")
	}
	if !opens("Crashed", url, true) {
		t.Error("nothing is restored after a crash, so the start page must be opened")
	}
	if !opens("Normal", url, false) {
		t.Error("without tab restore the start page is always opened")
	}
}
