package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeProfileMarkers(t *testing.T, dir, lastVersion, createdBy string) {
	t.Helper()
	if lastVersion != "" {
		if err := os.WriteFile(filepath.Join(dir, "Last Version"), []byte(lastVersion), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if createdBy != "" {
		def := filepath.Join(dir, "Default")
		if err := os.MkdirAll(def, 0755); err != nil {
			t.Fatal(err)
		}
		body := `{"profile":{"created_by_version":"` + createdBy + `"}}`
		if err := os.WriteFile(filepath.Join(def, "Preferences"), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCheckProfileVersion(t *testing.T) {
	cases := []struct {
		name        string
		lastVersion string
		createdBy   string
		kernel      string
		wantErr     bool
	}{
		{"fresh profile has no markers", "", "", "144.0.7559.132", false},
		{"same version", "144.0.7559.132", "144.0.7559.132", "144.0.7559.132", false},
		{"kernel newer than profile is fine", "144.0.7559.132", "144.0.7559.132", "148.0.7778.215", false},
		{"downgrade is refused", "148.0.7778.215", "148.0.7778.215", "144.0.7559.132", true},
		// The crashed downgrade attempt already stamped its own number into
		// "Last Version"; only created_by_version still shows the truth. Missing
		// this is what would let the second launch crash exactly like the first.
		{"downgrade after a crashed attempt", "144.0.7559.132", "148.0.7778.215", "144.0.7559.132", true},
		// The opposite skew: created long ago, upgraded since. Last Version wins.
		{"created old but upgraded since", "148.0.7778.215", "140.0.1.2", "144.0.7559.132", true},
		{"unknown kernel version has no opinion", "148.0.7778.215", "148.0.7778.215", "", false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProfileMarkers(t, dir, c.lastVersion, c.createdBy)
			err := checkProfileVersion(dir, c.kernel)
			if c.wantErr && err == nil {
				t.Fatal("expected the launch to be refused")
			}
			if !c.wantErr && err != nil {
				t.Fatalf("unexpected refusal: %v", err)
			}
			if err != nil {
				// The message has to name both versions; "启动失败" alone sends
				// the user hunting through logs that say nothing either.
				msg := err.Error()
				for _, want := range []string{c.kernel} {
					if !strings.Contains(msg, want) {
						t.Errorf("message %q does not mention %q", msg, want)
					}
				}
			}
		})
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"144.0.7559.132", "148.0.7778.215", -1},
		{"148.0.7778.215", "144.0.7559.132", 1},
		{"144.0.7559.132", "144.0.7559.132", 0},
		{"144", "144.0.0.0", 0},               // missing components count as zero
		{"144.0.7559.132", "144.0.7559.9", 1}, // numeric, not lexical
		{"", "144", -1},
		{"garbage", "0.0", 0},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
