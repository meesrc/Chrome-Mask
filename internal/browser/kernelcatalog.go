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
//
// 150.0.7871.186 is left out on purpose: with fingerprinting on, reading back a
// canvas that has any colour on it freezes the page, which is what most
// fingerprint scripts and some ordinary sites (x.com) do. Upstream issues 94,
// 104 and 114; 144, 148 and our own 151 are fine.
var testedKernels = []KernelRelease{
	{
		Version:     "148.0.7778.215",
		URL:         "https://github.com/adryfish/fingerprint-chromium/releases/download/148.0.7778.215/ungoogled-chromium_148.0.7778.215-1.1_windows_x64.zip",
		SHA256:      "9ef3f471b7a6641b4224532522b29141ce3746e27d55788d88e2fd951f362579",
		Size:        189767686,
		Recommended: true,
	},
	{
		Version: "144.0.7559.132",
		URL:     "https://github.com/adryfish/fingerprint-chromium/releases/download/144.0.7559.132/ungoogled-chromium_144.0.7559.132-1.1_windows_x64.zip",
		SHA256:  "ab409667ca7ec3d67a060f1ffea8bd3a450b71ed54d17b361024986e7edd0996",
		Size:    176796270,
	},
}

// freezingKernels are versions older releases of the app installed that turned
// out to freeze pages. They keep working — replacing a kernel locks its windows
// out, so that is the user's call — but the UI warns about them.
var freezingKernels = map[string]bool{"150.0.7871.186": true}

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
