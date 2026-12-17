package browser

import "runtime"

// KernelRelease is one official build the app offers to download.
type KernelRelease struct {
	Version     string
	URL         string
	SHA256      string // lower-case hex; a download that does not match is discarded
	Size        int64  // bytes
	Recommended bool   // exactly one entry: what a fresh install downloads
}

// testedKernels is the whole list of kernels users can pick, newest first. The
// app never asks GitHub what the newest release is: a kernel belongs here only
// after it passed docs/kernel-release-checklist.md against this code.
//
// Windows x64 only, the one platform the app ships for. The digest and size are
// in the release's API entry (assets[].digest / .size); check the digest against
// a real download before trusting it.
var testedKernels = []KernelRelease{
	{
		Version:     "150.0.7871.186",
		URL:         "https://github.com/adryfish/fingerprint-chromium/releases/download/150.0.7871.186/ungoogled-chromium_150.0.7871.186-1.1_windows_x64.zip",
		SHA256:      "4d549c326e51ebbabf562fd365eb5380d9d4a81200da2c60f075c688d9a77e03",
		Size:        193743241,
		Recommended: true,
	},
}

func catalog() []KernelRelease {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return nil
	}
	return testedKernels
}

func findRelease(version string) *KernelRelease {
	for _, r := range catalog() {
		if r.Version == version {
			return &r
		}
	}
	return nil
}

// RecommendedKernel returns the version a fresh install downloads, or "" on a
// platform with no tested build.
func RecommendedKernel() string {
	for _, r := range catalog() {
		if r.Recommended {
			return r.Version
		}
	}
	return ""
}
