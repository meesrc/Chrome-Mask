package browser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ghostmask/ghostmask/internal/fsutil"
	"github.com/ghostmask/ghostmask/internal/uierr"
)

// Chromium does not support opening a profile with an older build than the one
// that last wrote it: the on-disk schemas move forward and the older binary
// CHECK-fails instead of migrating. Measured with a 148-written profile against
// a 144 kernel:
//
//	FATAL:chrome/browser/web_applications/web_app_database.cc:220
//	Check failed: state.metadata.version() == GetCurrentDatabaseVersion() (7 vs. 5)
//
// The process dies before showing anything, so from the app the window merely
// flashes and vanishes with no error anywhere. Detecting it up front turns that
// into a sentence the user can act on.
//
// ErrProfileNewerThanKernel carries both versions so the UI can name them.
type ProfileVersionError struct {
	ProfileVersion string
	KernelVersion  string
}

func (e *ProfileVersionError) Error() string {
	return uierr.New("downgrade", e.ProfileVersion, e.KernelVersion).Error()
}

// profileWrittenBy reports the newest Chromium version known to have written
// this profile, or "" when unknown.
//
// Two sources, because neither alone is enough:
//   - "Last Version" is Chromium's own marker of the last build that opened the
//     profile, but it is written early, so a build that crashed on downgrade
//     still leaves its number behind — checking only this lets the second
//     attempt through.
//   - Preferences' created_by_version survives that, but only records the
//     version that CREATED the profile, which under-reports after an upgrade.
//
// Taking the newer of the two covers both.
func profileWrittenBy(userDataDir string) string {
	newest := ""
	consider := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && compareVersions(v, newest) > 0 {
			newest = v
		}
	}

	if b, err := os.ReadFile(filepath.Join(userDataDir, "Last Version")); err == nil {
		consider(string(fsutil.TrimBOM(b)))
	}
	if b, err := os.ReadFile(filepath.Join(userDataDir, "Default", "Preferences")); err == nil {
		var prefs struct {
			Profile struct {
				CreatedByVersion string `json:"created_by_version"`
			} `json:"profile"`
		}
		if json.Unmarshal(fsutil.TrimBOM(b), &prefs) == nil {
			consider(prefs.Profile.CreatedByVersion)
		}
	}
	return newest
}

// checkProfileVersion refuses a launch that Chromium would turn into a crash.
// Unknown versions on either side mean "no opinion": a missing marker is a
// fresh profile, and an unknown kernel version is not worth guessing about.
func checkProfileVersion(userDataDir, kernelVersion string) error {
	if kernelVersion == "" {
		return nil
	}
	written := profileWrittenBy(userDataDir)
	if written == "" || compareVersions(written, kernelVersion) <= 0 {
		return nil
	}
	return &ProfileVersionError{ProfileVersion: written, KernelVersion: kernelVersion}
}

// CanOpen reports whether a kernel of this version can open the profile.
func CanOpen(userDataDir, kernelVersion string) bool {
	return checkProfileVersion(userDataDir, kernelVersion) == nil
}

// compareVersions orders dotted numeric versions: -1, 0 or 1. Non-numeric
// components compare as 0, and a missing component counts as 0, so "144" and
// "144.0.0.0" are equal.
func compareVersions(a, b string) int {
	if a == b {
		return 0
	}
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		x, y := 0, 0
		if i < len(as) {
			x, _ = strconv.Atoi(strings.TrimSpace(as[i]))
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(strings.TrimSpace(bs[i]))
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}
