package fingerprint

import (
	"strings"
	"sync"
)

var (
	kernelMu   sync.RWMutex
	kernelMaj  string
	kernelFull string
)

// KernelVersion returns (major, full) of the managed fingerprint-chromium
// kernel — e.g. ("148", "148.0.7778.215"). Empty strings when the kernel is
// not installed yet; callers must fall back to their own defaults.
//
// This is the ONLY version source for profile fingerprints. An earlier
// revision probed the host machine's Google Chrome install instead, which was
// wrong twice over: the host version has no relationship to the engine we
// actually launch, and stamping it onto every profile gave them all a shared
// value that links them back together.
func KernelVersion() (string, string) {
	kernelMu.RLock()
	defer kernelMu.RUnlock()
	return kernelMaj, kernelFull
}

// UAVersion converts a full Chrome version into the form that actually appears
// in the User-Agent string. Chrome's UA reduction pins minor/build/patch to
// zero — "148.0.7778.215" is sent as "148.0.0.0" — and the real four-part
// version survives only in the Sec-CH-UA-Full-Version-List client hint.
//
// The kernel derives the UA string itself and always emits the reduced form, so
// every UA we generate, heal or display has to match it. An earlier revision
// stamped the four-part version into the UA, which meant the manager advertised
// a string the browser never sent.
func UAVersion(full string) string {
	full = strings.TrimSpace(full)
	if full == "" {
		return ""
	}
	major := full
	if i := strings.IndexByte(full, '.'); i > 0 {
		major = full[:i]
	}
	return major + ".0.0.0"
}

// SetKernelVersion records the installed kernel's version. Called at startup
// and again after an install completes, so profiles created in the same
// session claim the version that is actually running.
func SetKernelVersion(full string) {
	full = strings.TrimSpace(full)
	major := full
	if i := strings.IndexByte(full, '.'); i > 0 {
		major = full[:i]
	}
	kernelMu.Lock()
	defer kernelMu.Unlock()
	kernelFull = full
	kernelMaj = major
}
