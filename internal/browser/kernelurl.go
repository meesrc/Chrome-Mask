package browser

import (
	"context"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ghostmask/ghostmask/internal/uierr"
)

// downloadedDirName holds kernels fetched from an address the user typed, one
// directory per version. Separate from chromium-kernel/ (a kernel the user put
// there by hand) so a download can never replace that one.
const downloadedDirName = "custom-kernels"

// maxCustomKernelSize bounds a download whose size nobody vouched for. Kernel
// archives are around 200 MB.
var maxCustomKernelSize int64 = 2 << 30

func downloadedDir() string { return filepath.Join(dataRoot, downloadedDirName) }

// DownloadedKernel is what InstallKernelFromURL put on disk.
type DownloadedKernel struct {
	Path    string `json:"path"`
	Version string `json:"version"`
}

var sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

// InstallKernelFromURL downloads a kernel archive (a zip holding the browser)
// from an address the user gave and unpacks it under custom-kernels/. It does
// not select the result, and changes nothing unless it succeeds.
//
// sha256 is optional over https. Over plain http it is required: without
// either, anyone on the path could hand back a different executable.
func InstallKernelFromURL(ctx context.Context, rawURL, sha256 string, progress Progress) (*DownloadedKernel, error) {
	if !installMu.TryLock() {
		return nil, errKernelBusy
	}
	defer installMu.Unlock()

	rawURL = strings.TrimSpace(rawURL)
	sha256 = strings.ToLower(strings.TrimSpace(sha256))
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, uierr.New("kernelUrl")
	}
	if sha256 != "" && !sha256Re.MatchString(sha256) {
		return nil, uierr.New("kernelSha")
	}
	if u.Scheme == "http" && sha256 == "" {
		return nil, uierr.New("kernelUrlPlain")
	}

	k, err := installFromURL(ctx, rawURL, sha256, progress)
	if err != nil && ctx.Err() != nil {
		return nil, ErrKernelCancelled
	}
	return k, err
}

func installFromURL(ctx context.Context, rawURL, sha256 string, progress Progress) (*DownloadedKernel, error) {
	staging := filepath.Join(downloadedDir(), stagingDirName)
	if err := os.RemoveAll(staging); err != nil { // left by an app that was killed
		return nil, err
	}
	unpacked := filepath.Join(staging, "kernel")
	if err := os.MkdirAll(unpacked, 0755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(staging)

	archive := filepath.Join(staging, "kernel.zip")
	report(progress, "download", 0, 0)
	sum, err := download(ctx, &KernelRelease{URL: rawURL}, archive, progress)
	if err != nil {
		return nil, err
	}
	if sha256 != "" && sum != sha256 {
		log.Printf("kernel download: sha256 is %s, want %s; discarded", sum, sha256)
		return nil, errKernelHash
	}

	report(progress, "extract", 0, 0)
	if err := unzip(ctx, archive, unpacked); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.Printf("kernel download: not a usable zip: %v", err)
		return nil, uierr.New("kernelNotZip")
	}
	_ = os.Remove(archive)
	exe := findBrowserBinary(unpacked)
	if exe == "" {
		return nil, uierr.New("kernelNoExe")
	}
	version := versionIn(unpacked)
	name := version
	if name == "" {
		// No version to be had from the binary or a version.txt: the archive's
		// digest still tells two downloads apart.
		name = "kernel-" + sum[:12]
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	dst := filepath.Join(downloadedDir(), name)
	if _, err := os.Stat(dst); err == nil {
		// Moved aside, not deleted in place: a kernel with a window open cannot
		// be moved, and then it must stay whole.
		if err := os.Rename(dst, filepath.Join(staging, "replaced")); err != nil {
			return nil, uierr.New("kernelInUse")
		}
	}
	if err := renameRetry(unpacked, dst); err != nil {
		return nil, err
	}
	report(progress, "done", 0, 0)
	return &DownloadedKernel{Path: dst, Version: version}, nil
}
