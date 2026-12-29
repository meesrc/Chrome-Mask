package browser

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ghostmask/ghostmask/internal/uierr"
)

var (
	ErrKernelCancelled = uierr.New("kernelCancelled")
	errKernelStalled   = uierr.New("kernelStalled")
	errKernelHash      = uierr.New("kernelHash")
	errKernelBusy      = uierr.New("kernelBusy")
)

// stallTimeout ends a download that stopped receiving data. There is no limit
// on the total: a slow connection that keeps moving is fine.
var stallTimeout = 30 * time.Second

var installMu sync.Mutex

// Progress fires during long-running install phases.
type Progress func(phase string, done, total int64)

func report(p Progress, phase string, done, total int64) {
	if p != nil {
		p(phase, done, total)
	}
}

// InstallKernel downloads one of the tested releases next to whatever is already
// installed. It changes nothing unless it succeeds, and does not select the
// result. A version already on disk is not downloaded again.
func InstallKernel(ctx context.Context, version string, progress Progress) error {
	if !installMu.TryLock() {
		return errKernelBusy
	}
	defer installMu.Unlock()

	if version != "" && OfficialKernelInstalled(version) {
		return nil
	}
	rel := findRelease(version)
	if rel == nil {
		return uierr.New("kernelUnknown", version)
	}
	err := installRelease(ctx, rel, progress)
	if err != nil && ctx.Err() != nil {
		return ErrKernelCancelled
	}
	return err
}

func installRelease(ctx context.Context, rel *KernelRelease, progress Progress) error {
	staging := filepath.Join(kernelsDir(), stagingDirName)
	if err := os.RemoveAll(staging); err != nil { // left by an app that was killed
		return err
	}
	unpacked := filepath.Join(staging, "kernel")
	if err := os.MkdirAll(unpacked, 0755); err != nil {
		return err
	}
	defer os.RemoveAll(staging)

	archive := filepath.Join(staging, filepath.Base(rel.URL))
	report(progress, "download", 0, rel.Size)
	sum, err := download(ctx, rel, archive, progress)
	if err != nil {
		return err
	}
	if sum != rel.SHA256 {
		log.Printf("kernel %s: sha256 is %s, want %s; discarded", rel.Version, sum, rel.SHA256)
		return errKernelHash
	}

	report(progress, "extract", 0, 0)
	if err := installArchive(ctx, archive, unpacked); err != nil {
		return fmt.Errorf("extract: %w", err)
	}
	exe := findBrowserBinary(unpacked)
	if exe == "" {
		return errors.New("chromium binary not found after extract")
	}
	if v := binaryVersion(exe); v != "" && v != rel.Version {
		return fmt.Errorf("the %s download contains %s", rel.Version, v)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(exe, 0755)
	}
	if err := os.WriteFile(filepath.Join(unpacked, fpVersionFil), []byte(rel.Version), 0644); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	dst := filepath.Join(kernelsDir(), rel.Version)
	if err := os.RemoveAll(dst); err != nil { // no executable in it, or we would not be here
		return err
	}
	if err := renameRetry(unpacked, dst); err != nil {
		return err
	}
	report(progress, "done", rel.Size, rel.Size)
	return nil
}

// renameRetry gives a virus scanner time to let go of the files just written;
// Windows refuses to rename a directory while any of them is open. A variable
// so a test can make the last step of an install fail.
var renameRetry = func(from, to string) error {
	var err error
	for i := 0; i < 20; i++ {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return err
}

// downloadClient fetches kernels. An https address may not be redirected to a
// plain one: GitHub sends the download on to another host, and a hop to http
// would hand the archive to anyone on the path.
var downloadClient = &http.Client{CheckRedirect: noDowngrade}

func noDowngrade(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("redirected from https to " + req.URL.Scheme)
	}
	return nil
}

// download fetches rel into dst and returns the SHA-256 of what arrived.
func download(ctx context.Context, rel *KernelRelease, dst string, progress Progress) (string, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stall := time.AfterFunc(stallTimeout, func() { cancel(errKernelStalled) })
	defer stall.Stop()

	fail := func(err error) error {
		if errors.Is(context.Cause(ctx), errKernelStalled) {
			return errKernelStalled
		}
		// The URL GitHub redirects to is long and tells the user nothing.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return uierr.New("kernelDownload", err.Error())
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "chrome-mask")
	resp, err := downloadClient.Do(req)
	if err != nil {
		return "", fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fail(fmt.Errorf("HTTP %d", resp.StatusCode))
	}

	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	// One byte past the expected size is enough for the digest to come out wrong.
	// A download from an address the user typed has no expected size: it goes
	// by what the server announces, up to a ceiling.
	limit, total := rel.Size+1, rel.Size
	if rel.Size == 0 {
		limit, total = maxCustomKernelSize+1, resp.ContentLength
		if total < 0 {
			total = 0
		}
	}
	body := io.LimitReader(resp.Body, limit)
	buf := make([]byte, 256*1024)
	var done, reported int64
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			stall.Reset(stallTimeout)
			if _, err := f.Write(buf[:n]); err != nil {
				return "", err
			}
			h.Write(buf[:n])
			if done += int64(n); done-reported >= 1_000_000 {
				report(progress, "download", done, total)
				reported = done
			}
			if rel.Size == 0 && done > maxCustomKernelSize {
				return "", uierr.New("kernelTooBig")
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return "", fail(rerr)
		}
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// installArchive unpacks the downloaded asset. The AppImage case is a no-op:
// the file is already the executable, so we keep it in place rather than
// deleting it like we do for the zip/dmg.
func installArchive(ctx context.Context, archivePath, dir string) error {
	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".appimage"):
		return os.Chmod(archivePath, 0755)
	case strings.HasSuffix(lower, ".zip"):
		if err := unzip(ctx, archivePath, dir); err != nil {
			return err
		}
		return os.Remove(archivePath)
	case strings.HasSuffix(lower, ".dmg"):
		if err := extractDMG(archivePath, dir); err != nil {
			return err
		}
		return os.Remove(archivePath)
	}
	return fmt.Errorf("unsupported archive type: %s", filepath.Base(archivePath))
}

// extractDMG mounts the disk image with hdiutil, copies the .app bundle out,
// then detaches. macOS-only; hdiutil is part of the base system.
func extractDMG(dmgPath, dir string) error {
	mountPoint, err := os.MkdirTemp("", "cm-dmg-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(mountPoint)

	attach := exec.Command("hdiutil", "attach", dmgPath,
		"-mountpoint", mountPoint, "-nobrowse", "-quiet")
	if out, err := attach.CombinedOutput(); err != nil {
		return fmt.Errorf("hdiutil attach: %w: %s", err, out)
	}
	defer func() {
		_ = exec.Command("hdiutil", "detach", mountPoint, "-quiet").Run()
	}()

	entries, err := os.ReadDir(mountPoint)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".app") {
			continue
		}
		src := filepath.Join(mountPoint, e.Name())
		dst := filepath.Join(dir, e.Name())
		if out, err := exec.Command("cp", "-R", src, dst).CombinedOutput(); err != nil {
			return fmt.Errorf("copy app bundle: %w: %s", err, out)
		}
		return nil
	}
	return errors.New("no .app bundle found in dmg")
}

func unzip(ctx context.Context, src, dst string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	dstClean := filepath.Clean(dst)
	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		target := filepath.Join(dst, f.Name)
		if target != dstClean &&
			!strings.HasPrefix(target, dstClean+string(os.PathSeparator)) {
			return fmt.Errorf("illegal path in archive: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, f.Mode()); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		if err := writeZipEntry(f, target); err != nil {
			return err
		}
	}
	return nil
}

func writeZipEntry(f *zip.File, target string) error {
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
	if err != nil {
		return err
	}
	defer out.Close()
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	_, err = io.Copy(out, rc)
	return err
}
