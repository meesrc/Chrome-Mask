package browser

import (
	"regexp"
	"strings"
	"testing"
)

func TestTestedKernelsAreComplete(t *testing.T) {
	recommended := 0
	seen := map[string]bool{}
	for i, r := range testedKernels {
		if !regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+$`).MatchString(r.Version) || seen[r.Version] {
			t.Errorf("%q: not a four-part version, or listed twice", r.Version)
		}
		seen[r.Version] = true
		// A wrong paste here downloads one kernel and labels it another.
		if !strings.HasPrefix(r.URL, "https://") || !strings.HasSuffix(r.URL, "_windows_x64.zip") ||
			strings.Count(r.URL, r.Version) != 2 {
			t.Errorf("%s: URL %s is not that release's Windows zip", r.Version, r.URL)
		}
		if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(r.SHA256) || r.Size <= 0 {
			t.Errorf("%s: sha256 %q or size %d is wrong", r.Version, r.SHA256, r.Size)
		}
		if freezingKernels[r.Version] {
			t.Errorf("%s: offered for download although it freezes pages", r.Version)
		}
		if r.Recommended {
			recommended++
		}
		if i > 0 && compareVersions(testedKernels[i-1].Version, r.Version) <= 0 {
			t.Errorf("%s: list is not newest first", r.Version)
		}
	}
	if recommended != 1 {
		t.Errorf("%d recommended kernels, want exactly 1", recommended)
	}
}
