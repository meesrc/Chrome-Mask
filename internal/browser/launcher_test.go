package browser

import (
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
