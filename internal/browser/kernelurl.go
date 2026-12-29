package browser

import (
	"context"
	"log"
	"net/url"
	"os"
	"path/filepath"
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
	// SHA256 is the digest of the archive that arrived, for the user to compare
	// with the one its publisher gives.
	SHA256 string `json:"sha256"`
}

// InstallKernelFromURL downloads a kernel archive (a zip holding the browser)
// from an address the user gave and unpacks it under custom-kernels/. It does
// not select the result, and changes nothing unless it succeeds.
//
// Only https. Nothing is asked for to check the archive against: TLS says who
// answered, not what they sent, and the kernels carry no signature. The digest
// of what arrived is returned instead, and the UI shows it.
func InstallKernelFromURL(ctx context.Context, rawURL string, progress Progress) (*DownloadedKernel, error) {
	if !installMu.TryLock() {
		return nil, errKernelBusy
	}
	defer installMu.Unlock()

	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || u.Scheme != "https" {
		return nil, uierr.New("kernelUrl")
	}

	k, err := installFromURL(ctx, rawURL, progress)
	if err != nil && ctx.Err() != nil {
		return nil, ErrKernelCancelled
	}
	return k, err
}

func installFromURL(ctx context.Context, rawURL string, progress Progress) (*DownloadedKernel, error) {
	staging := filepath.Join(downloadedDir(), stagingDirName)
	if err := os.RemoveAll(staging); err != nil { // left by an app that was killed
		return nil, err
	}
	unpacked := filepath.Join(staging, "kernel")
	if err := os.MkdirAll(unpacked, 0755); err != nil {
		return nil, err
	}
	defer func() {
		_ = os.RemoveAll(staging)
		_ = os.Remove(downloadedDir()) // only if empty: a first download that failed
	}()

	archive := filepath.Join(staging, "kernel.zip")
	report(progress, "download", 0, 0)
	sum, err := download(ctx, &KernelRelease{URL: rawURL}, archive, progress)
	if err != nil {
		return nil, err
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
	replaced := filepath.Join(staging, "replaced")
	moved := false
	if _, err := os.Stat(dst); err == nil {
		// Moved aside, not deleted in place: a kernel with a window open cannot
		// be moved, and then it must stay whole.
		if err := os.Rename(dst, replaced); err != nil {
			return nil, uierr.New("kernelInUse")
		}
		moved = true
	}
	if err := renameRetry(unpacked, dst); err != nil {
		// The old copy sits in staging, which is about to be deleted: put it
		// back, or a failed update would cost the user the kernel they had.
		if moved {
			if rerr := renameRetry(replaced, dst); rerr != nil {
				log.Printf("kernel download: could not put the previous kernel back: %v", rerr)
				return nil, err
			}
		}
		return nil, err
	}
	report(progress, "done", 0, 0)
	return &DownloadedKernel{Path: dst, Version: version, SHA256: sum}, nil
}
