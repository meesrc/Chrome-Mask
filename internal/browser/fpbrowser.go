// Package browser — management of the managed fingerprint-chromium binary.
//
// fingerprint-chromium (adryfish/fingerprint-chromium) is an ungoogled-chromium
// fork that spoofs fingerprints at the C++ layer. We drive it purely through
// --fingerprint-* command line flags; there is NO JS injection layer, because
// C++-level spoofing is the only way to cover Workers, ServiceWorkers, nested
// iframes and outgoing HTTP headers uniformly — the surfaces that make pure JS
// injection detectable.
//
// We previously shipped Camoufox (a Firefox/Gecko fork) here. That was dropped
// because our entire Profile model, generator and UI are built around a Chrome
// identity (UA-CH, ANGLE-style WebGL strings), and Camoufox only spoofs safely
// between Firefox identities — presenting a Chrome UA on a Gecko engine is a
// self-contradiction that detection scripts catch trivially.
package browser

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ghostmask/ghostmask/internal/fsutil"
)

const (
	fpRepoLatest = "https://api.github.com/repos/adryfish/fingerprint-chromium/releases/latest"
	fpDirName    = "fp-chromium"
	fpVersionFil = "version.txt"

	// customDirName is the conventional home for a self-built kernel. It is NOT
	// used automatically — the user selects it in settings — so the managed
	// download stays the default and a directory left lying around cannot
	// silently change which browser launches.
	customDirName = "chromium-kernel"
	// capsFileName lists what a self-built kernel can do beyond the upstream
	// release, one capability per line. Capabilities cannot be inferred from
	// the version number — our 144 build spoofs screen.* while the official
	// 148 does not — so the kernel has to declare them.
	capsFileName = "capabilities.txt"
)

// Caps describes kernel features that only exist in a patched build. Absent
// file, absent capabilities: the upstream release behaves exactly as before.
type Caps struct {
	// ScreenSpoofing: --fingerprint-screen-width/-height are implemented, not
	// merely declared. Upstream registers the switches and reads them nowhere.
	ScreenSpoofing bool `json:"screenSpoofing"`
	// Translate: the Google-API-key gates are lifted, so passing
	// --translate-script-url actually produces a translate offer.
	Translate bool `json:"translate"`
	// DeviceMemory: --fingerprint-device-memory is read. Upstream hard-codes
	// navigator.deviceMemory to 8 for every profile and ignores the switch, so
	// without this capability the field is not settable and the UI must say so.
	DeviceMemory bool `json:"deviceMemory"`
}

func customDir() string { return filepath.Join(dataRoot, customDirName) }

// kernelOverride is the user's explicit kernel choice from settings: a
// directory holding a build, or the executable itself. Empty means the managed
// download. Guarded because the settings page can change it while a launch is
// in flight.
var kernelOverride struct {
	mu   sync.RWMutex
	path string
}

// SetKernelPath selects which kernel to launch. Empty restores the managed
// fp-chromium install.
func SetKernelPath(p string) {
	kernelOverride.mu.Lock()
	defer kernelOverride.mu.Unlock()
	kernelOverride.path = strings.TrimSpace(p)
}

// KernelPath returns the configured override, or "".
func KernelPath() string {
	kernelOverride.mu.RLock()
	defer kernelOverride.mu.RUnlock()
	return kernelOverride.path
}

// selectedBinaryPath resolves the chosen kernel to an executable, or "" when
// the choice is unusable — a path the user typed can be wrong, and falling
// back to a different browser silently would be worse than reporting nothing.
func selectedBinaryPath() string {
	p := KernelPath()
	if p == "" {
		return fpBinaryPath()
	}
	st, err := os.Stat(p)
	if err != nil {
		return ""
	}
	if !st.IsDir() {
		return p
	}
	return findBrowserBinary(p)
}

// kernelRoot is the directory whose version.txt / capabilities.txt describe the
// selected kernel: the override itself, else the managed install.
func kernelRoot() string {
	if p := KernelPath(); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return filepath.Dir(p)
		}
		return p
	}
	return fpDir()
}

// KernelCaps reports what the kernel in use can do. Read from the selected
// kernel's directory, so switching back to the managed install immediately
// stops the extra flags — capabilities belong to a build, not to the app.
func KernelCaps() Caps {
	b, err := os.ReadFile(filepath.Join(kernelRoot(), capsFileName))
	if err != nil {
		return Caps{}
	}
	var c Caps
	for _, line := range strings.Split(string(fsutil.TrimBOM(b)), "\n") {
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "screen-spoofing":
			c.ScreenSpoofing = true
		case "translate":
			c.Translate = true
		case "device-memory":
			c.DeviceMemory = true
		}
	}
	return c
}

// KernelChoice describes one selectable kernel for the settings page.
type KernelChoice struct {
	Path     string `json:"path"`    // "" for the managed install
	Kind     string `json:"kind"`    // "managed", "custom" or "path"; the UI names it
	Version  string `json:"version"` // from version.txt, "" when unknown
	Caps     Caps   `json:"caps"`
	Present  bool   `json:"present"`  // a runnable binary was found
	Selected bool   `json:"selected"` // currently in use
}

// KernelChoices lists the managed install plus the conventional self-built
// location, so the common case needs no path typing.
func KernelChoices() []KernelChoice {
	cur := KernelPath()
	describe := func(path, kind string, dir string) KernelChoice {
		c := KernelChoice{Path: path, Kind: kind, Selected: cur == path}
		c.Present = findBrowserBinary(dir) != ""
		if b, err := os.ReadFile(filepath.Join(dir, fpVersionFil)); err == nil {
			c.Version = strings.TrimSpace(string(fsutil.TrimBOM(b)))
		}
		if b, err := os.ReadFile(filepath.Join(dir, capsFileName)); err == nil {
			for _, line := range strings.Split(string(fsutil.TrimBOM(b)), "\n") {
				switch strings.ToLower(strings.TrimSpace(line)) {
				case "screen-spoofing":
					c.Caps.ScreenSpoofing = true
				case "translate":
					c.Caps.Translate = true
				}
			}
		}
		return c
	}
	out := []KernelChoice{describe("", "managed", fpDir())}
	if cd := customDir(); findBrowserBinary(cd) != "" {
		out = append(out, describe(cd, "custom", cd))
	}
	// A path pointing somewhere else entirely still has to appear as selected,
	// or the settings page would show the managed install as active while the
	// browser launches from elsewhere.
	if cur != "" && cur != customDir() {
		out = append(out, describe(cur, "path", cur))
	}
	return out
}

// fpBinaryNames lists the main executable file name per OS. The Windows zip
// and the macOS dmg both extract to a tree containing this; on Linux we ship
// the AppImage, which IS the executable (see fpAssetPattern).
func fpBinaryNames() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"chrome.exe"}
	case "darwin":
		return []string{"Chromium", "Google Chrome"} // inside .app/Contents/MacOS/
	case "linux":
		return []string{"chrome", "chrome-wrapper"}
	}
	return nil
}

// fpAssetPattern returns the regex matching the right release asset for the
// current OS+arch. Upstream asset names look like:
//
//	ungoogled-chromium_148.0.7778.215-1.1_windows_x64.zip
//	ungoogled-chromium_148.0.7778.215-1.1_installer_x64.exe   (skipped — installer)
//	ungoogled-chromium-148.0.7778.215-1-x86_64.AppImage
//	ungoogled-chromium-148.0.7778.215-1-x86_64_linux.tar.xz   (skipped — needs xz)
//	ungoogled-chromium_148.0.7778.215-1.1_macos.dmg
//
// On Linux we deliberately prefer the AppImage over the tar.xz: it is a single
// self-contained executable, so no xz decompressor dependency is needed.
func fpAssetPattern() *regexp.Regexp {
	var p string
	switch runtime.GOOS {
	case "windows":
		p = `(?i)windows[_-]x64\.zip$`
	case "darwin":
		p = `(?i)macos.*\.dmg$`
	case "linux":
		p = `(?i)x86_64\.AppImage$`
	default:
		p = `$^` // matches nothing
	}
	return regexp.MustCompile(p)
}

// dataRoot is where portable data lives. SetDataRoot must be called before any
// other function in this package.
var dataRoot = "chrome-mask-data"

var installMu sync.Mutex

// SetDataRoot configures where fp-chromium/ lives. Call once at startup.
func SetDataRoot(p string) { dataRoot = p }

func fpDir() string { return filepath.Join(dataRoot, fpDirName) }

// fpBinaryPath locates the Chromium executable inside fpDir. Walks the tree
// because the archive extracts into a versioned subdirectory. Returns "" when
// not installed.
func fpBinaryPath() string { return findBrowserBinary(fpDir()) }

// findBrowserBinary locates the Chromium executable anywhere under root,
// walking because every distribution shape (versioned subdirectory, .app
// bundle, bare AppImage) puts it somewhere different. Returns "" when absent.
func findBrowserBinary(root string) string {
	if _, err := os.Stat(root); err != nil {
		return ""
	}
	// Linux AppImage: the downloaded file itself is the executable.
	if runtime.GOOS == "linux" {
		if entries, err := os.ReadDir(root); err == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".appimage") {
					return filepath.Join(root, e.Name())
				}
			}
		}
	}
	wanted := fpBinaryNames()
	if len(wanted) == 0 {
		return ""
	}
	wantSet := make(map[string]bool, len(wanted))
	for _, n := range wanted {
		wantSet[strings.ToLower(n)] = true
	}
	var found string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if found != "" {
			return filepath.SkipAll
		}
		if !d.IsDir() && wantSet[strings.ToLower(d.Name())] {
			// On macOS, ensure we picked the one inside an .app bundle
			// (there can be helper executables with the same name).
			if runtime.GOOS != "darwin" || strings.Contains(path, ".app/Contents/MacOS/") {
				found = path
				return filepath.SkipAll
			}
		}
		return nil
	})
	return found
}

// FPStatus describes the installed fingerprint-chromium binary, if any.
type FPStatus struct {
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
	Path      string `json:"path"`
	// Caps lets the UI describe what this kernel actually does instead of
	// stating the upstream limitations unconditionally — a self-built kernel
	// makes the "screen.* cannot be spoofed" note simply untrue.
	Caps Caps `json:"caps"`
	// Custom is true when the kernel came from chromium-kernel/ rather than
	// the managed download.
	Custom bool `json:"custom"`
}

func GetFPStatus() FPStatus {
	path := selectedBinaryPath()
	if path == "" {
		return FPStatus{}
	}
	return FPStatus{
		Installed: true,
		Version:   InstalledVersion(),
		Path:      path,
		Caps:      KernelCaps(),
		Custom:    KernelPath() != "",
	}
}

// InstalledVersion returns the full version string of the kernel in use
// ("148.0.7778.215"), or "" when none is installed. This — not the host
// machine's Chrome install — is the single source of truth for the version a
// Profile's UA should claim, so it has to follow the same precedence as the
// binary: a self-built kernel wins over a managed download.
//
// Read from the executable itself where possible. version.txt is written by
// hand for a self-built kernel and is missing altogether from a build the user
// merely pointed at, and a wrong answer here makes every window contradict
// itself.
func InstalledVersion() string {
	if bin := selectedBinaryPath(); bin != "" {
		if v := binaryVersion(bin); v != "" {
			return v
		}
	}
	b, err := os.ReadFile(filepath.Join(kernelRoot(), fpVersionFil))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(fsutil.TrimBOM(b)))
}

// InstalledMajor returns the kernel's major version as an int (148), or 0 when
// unknown. The flag builder uses it to drop flags that upstream retired.
func InstalledMajor() int { return majorOf(InstalledVersion()) }

// majorOf returns the leading component of a dotted version, or 0.
func majorOf(v string) int {
	if i := strings.IndexByte(v, '.'); i > 0 {
		v = v[:i]
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0
	}
	return n
}

// Progress fires during long-running install phases.
type Progress func(phase string, done, total int64)

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type releaseInfo struct {
	TagName    string         `json:"tag_name"`
	Prerelease bool           `json:"prerelease"`
	Assets     []releaseAsset `json:"assets"`
}

// InstallFPBrowser downloads + installs the latest fingerprint-chromium build
// for the current OS+arch. Idempotent: returns the existing binary path if
// already installed.
func InstallFPBrowser(progress Progress) (string, error) {
	installMu.Lock()
	defer installMu.Unlock()

	if exe := fpBinaryPath(); exe != "" {
		return exe, nil
	}
	dir := fpDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}

	report(progress, "fetch-release", 0, 0)
	rel, asset, err := findLatestRelease()
	if err != nil {
		return "", fmt.Errorf("fetch release: %w", err)
	}

	archivePath := filepath.Join(dir, asset.Name)
	report(progress, "download", 0, asset.Size)
	if err := downloadFile(asset.BrowserDownloadURL, archivePath, progress); err != nil {
		_ = os.Remove(archivePath)
		return "", fmt.Errorf("download: %w", err)
	}

	report(progress, "extract", 0, 0)
	if err := installArchive(archivePath, dir); err != nil {
		return "", fmt.Errorf("extract: %w", err)
	}

	// The release tag IS the Chromium version (e.g. "148.0.7778.215").
	_ = os.WriteFile(filepath.Join(dir, fpVersionFil), []byte(rel.TagName), 0644)

	exe := fpBinaryPath()
	if exe == "" {
		return "", errors.New("chromium binary not found after extract")
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(exe, 0755)
	}
	report(progress, "done", asset.Size, asset.Size)
	return exe, nil
}

// installArchive unpacks the downloaded asset. The AppImage case is a no-op:
// the file is already the executable, so we keep it in place rather than
// deleting it like we do for the zip/dmg.
func installArchive(archivePath, dir string) error {
	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".appimage"):
		return os.Chmod(archivePath, 0755)
	case strings.HasSuffix(lower, ".zip"):
		if err := unzip(archivePath, dir); err != nil {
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

func report(p Progress, phase string, done, total int64) {
	if p != nil {
		p(phase, done, total)
	}
}

// findLatestRelease returns the newest release that ships an asset matching the
// current platform. /releases/latest already excludes prereleases upstream.
func findLatestRelease() (*releaseInfo, *releaseAsset, error) {
	req, _ := http.NewRequest("GET", fpRepoLatest, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "chrome-mask")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, nil, fmt.Errorf("http %d", resp.StatusCode)
	}
	var rel releaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, nil, err
	}
	pat := fpAssetPattern()
	for i := range rel.Assets {
		if pat.MatchString(rel.Assets[i].Name) {
			return &rel, &rel.Assets[i], nil
		}
	}
	return nil, nil, fmt.Errorf("release %s ships no asset matching %s", rel.TagName, pat.String())
}

func downloadFile(url, dst string, progress Progress) error {
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("http %d", resp.StatusCode)
	}
	total := resp.ContentLength

	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	buf := make([]byte, 256*1024)
	var done, lastReport int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				return werr
			}
			done += int64(n)
			if done-lastReport >= 1024*1024 {
				report(progress, "download", done, total)
				lastReport = done
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func unzip(src, dst string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	dstClean := filepath.Clean(dst)
	for _, f := range r.File {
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
