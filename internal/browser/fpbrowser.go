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
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/ghostmask/ghostmask/internal/fsutil"
)

const (
	// fpDirName held the one official kernel older versions of the app managed.
	// It is still used where it exists, never written to or moved.
	fpDirName = "fp-chromium"
	// kernelsDirName holds official kernels, one directory per version.
	kernelsDirName = "fp-kernels"
	// stagingDirName, inside it, is where a download is checked and unpacked. A
	// kernel directory only ever appears complete, by rename.
	stagingDirName = ".staging"
	fpVersionFil   = "version.txt"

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

// kernelChoice is the user's kernel from settings: a directory or executable of
// their own, else an official version. Both empty means never chosen. Guarded
// because the settings page can change it while a launch is in flight.
var kernelChoice struct {
	mu      sync.RWMutex
	path    string
	version string
}

// SetKernelPath selects a kernel outside the app's management. Empty goes back
// to the official version chosen with SetKernelVersion.
func SetKernelPath(p string) {
	kernelChoice.mu.Lock()
	defer kernelChoice.mu.Unlock()
	kernelChoice.path = strings.TrimSpace(p)
}

// KernelPath returns the configured override, or "".
func KernelPath() string {
	kernelChoice.mu.RLock()
	defer kernelChoice.mu.RUnlock()
	return kernelChoice.path
}

// SetKernelVersion selects which official kernel to use. Empty means never
// chosen: the install an older app left behind, else the recommended one.
func SetKernelVersion(v string) {
	kernelChoice.mu.Lock()
	defer kernelChoice.mu.Unlock()
	kernelChoice.version = strings.TrimSpace(v)
}

func kernelVersionChoice() string {
	kernelChoice.mu.RLock()
	defer kernelChoice.mu.RUnlock()
	return kernelChoice.version
}

func kernelsDir() string { return filepath.Join(dataRoot, kernelsDirName) }

// officialDir is where the given official version lives, or would be installed.
func officialDir(version string) string {
	d := filepath.Join(kernelsDir(), version)
	if findBrowserBinary(d) == "" && findBrowserBinary(fpDir()) != "" && versionIn(fpDir()) == version {
		return fpDir()
	}
	return d
}

// managedDir is the directory of the official kernel in use.
func managedDir() string {
	if v := kernelVersionChoice(); v != "" {
		return officialDir(v)
	}
	if findBrowserBinary(fpDir()) != "" {
		return fpDir()
	}
	return officialDir(RecommendedKernel())
}

// versionIn reports the version of the kernel under dir, or "". The executable
// is believed over version.txt, which is written by hand for a self-built
// kernel and missing from a build the user merely pointed at.
func versionIn(dir string) string {
	if bin := findBrowserBinary(dir); bin != "" {
		if v := binaryVersion(bin); v != "" {
			return v
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, fpVersionFil))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(fsutil.TrimBOM(b)))
}

// VersionAt reports the version of the kernel at path, a directory or an
// executable, or "" when unknown.
func VersionAt(path string) string {
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		if v := binaryVersion(path); v != "" {
			return v
		}
		path = filepath.Dir(path)
	}
	return versionIn(path)
}

// selectedBinaryPath resolves the chosen kernel to an executable, or "" when
// the choice is unusable — a path the user typed can be wrong, and falling
// back to a different browser silently would be worse than reporting nothing.
func selectedBinaryPath() string {
	p := KernelPath()
	if p == "" {
		return findBrowserBinary(managedDir())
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
	return managedDir()
}

// KernelCaps reports what the kernel in use can do. Read from the selected
// kernel's directory, so switching back to the managed install immediately
// stops the extra flags — capabilities belong to a build, not to the app.
func KernelCaps() Caps { return capsIn(kernelRoot()) }

func capsIn(dir string) Caps {
	b, err := os.ReadFile(filepath.Join(dir, capsFileName))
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
	Kind        string `json:"kind"`        // "official", "custom" or "path"; the UI names it
	Path        string `json:"path"`        // "" for an official kernel, which goes by version
	Version     string `json:"version"`     // "" when unknown
	Size        int64  `json:"size"`        // download size, 0 when it cannot be downloaded
	Recommended bool   `json:"recommended"` // what a fresh install gets
	Tested      bool   `json:"tested"`      // listed in testedKernels
	Caps        Caps   `json:"caps"`
	Present     bool   `json:"present"`  // a runnable binary was found
	Selected    bool   `json:"selected"` // currently chosen
	MayFreeze   bool   `json:"mayFreeze"`
}

// KernelChoices lists the tested releases, any other official kernel already on
// disk, and the self-built ones.
func KernelChoices() []KernelChoice {
	cur := KernelPath()
	inUse := kernelVersionChoice()
	if inUse == "" {
		if inUse = RecommendedKernel(); findBrowserBinary(fpDir()) != "" {
			inUse = versionIn(fpDir())
		}
	}

	var out []KernelChoice
	listed := map[string]bool{}
	official := func(version string) *KernelChoice {
		listed[version] = true
		dir := officialDir(version)
		out = append(out, KernelChoice{
			Kind: "official", Version: version, Caps: capsIn(dir),
			Present:  findBrowserBinary(dir) != "",
			Selected: cur == "" && version == inUse, MayFreeze: freezingKernels[version],
		})
		return &out[len(out)-1]
	}
	for _, r := range catalog() {
		c := official(r.Version)
		c.Tested, c.Size, c.Recommended = true, r.Size, r.Recommended
	}
	// Kernels from before this list existed, or since dropped from it, stay
	// usable: replacing someone's working kernel is their decision.
	if findBrowserBinary(fpDir()) != "" {
		if v := versionIn(fpDir()); !listed[v] {
			official(v)
		}
	}
	if entries, err := os.ReadDir(kernelsDir()); err == nil {
		for _, e := range entries {
			v := e.Name()
			if e.IsDir() && v != stagingDirName && !listed[v] &&
				findBrowserBinary(filepath.Join(kernelsDir(), v)) != "" {
				official(v)
			}
		}
	}
	// The chosen version must appear even when its files are gone, or the page
	// would show some other kernel as the one in use.
	if cur == "" && inUse != "" && !listed[inUse] {
		official(inUse)
	}

	own := func(path, kind string) {
		out = append(out, KernelChoice{
			Kind: kind, Path: path, Version: VersionAt(path), Caps: capsIn(path),
			Present: findBrowserBinary(path) != "" || isFile(path), Selected: cur == path,
		})
	}
	shown := map[string]bool{}
	// Kernels the user put in the data directory by hand: chromium-kernel/, and
	// any sibling named after it (chromium-kernel-159/), so that two builds can
	// sit side by side and both be picked from the list.
	if entries, err := os.ReadDir(dataRoot); err == nil {
		for _, e := range entries {
			d := filepath.Join(dataRoot, e.Name())
			if e.IsDir() && strings.HasPrefix(e.Name(), customDirName) && findBrowserBinary(d) != "" {
				own(d, "custom")
				shown[d] = true
			}
		}
	}
	// Kernels downloaded from an address the user gave.
	if entries, err := os.ReadDir(downloadedDir()); err == nil {
		for _, e := range entries {
			d := filepath.Join(downloadedDir(), e.Name())
			if e.IsDir() && e.Name() != stagingDirName && findBrowserBinary(d) != "" {
				own(d, "custom")
				shown[d] = true
			}
		}
	}
	if cur != "" && !shown[cur] {
		own(cur, "path")
	}
	return out
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// OfficialKernelInstalled reports whether the given official version is on disk.
func OfficialKernelInstalled(version string) bool {
	if version == "" {
		return findBrowserBinary(fpDir()) != ""
	}
	return findBrowserBinary(officialDir(version)) != ""
}

// fpBinaryNames lists the main executable file name per OS. The Windows zip
// and the macOS dmg both extract to a tree containing this; on Linux we ship
// the AppImage, which IS the executable.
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

// dataRoot is where portable data lives. SetDataRoot must be called before any
// other function in this package.
var dataRoot = "chrome-mask-data"

// SetDataRoot configures where the kernels live. Call once at startup.
func SetDataRoot(p string) { dataRoot = p }

func fpDir() string { return filepath.Join(dataRoot, fpDirName) }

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
	// Custom is true for a kernel that is not one of the official downloads.
	Custom bool `json:"custom"`
	// MayFreeze is true for a version known to freeze pages.
	MayFreeze bool `json:"mayFreeze"`
	// Recommended is the version to suggest instead.
	Recommended string `json:"recommended"`
}

func GetFPStatus() FPStatus {
	path := selectedBinaryPath()
	if path == "" {
		return FPStatus{}
	}
	version := InstalledVersion()
	return FPStatus{
		Installed:   true,
		Version:     version,
		Path:        path,
		Caps:        KernelCaps(),
		Custom:      KernelPath() != "",
		MayFreeze:   freezingKernels[version],
		Recommended: RecommendedKernel(),
	}
}

// InstalledVersion returns the full version string of the kernel in use
// ("148.0.7778.215"), or "" when none is installed. This — not the host
// machine's Chrome install — is the single source of truth for the version a
// Profile's UA should claim, so it has to follow the same precedence as the
// binary: a self-built kernel wins over a managed download.
func InstalledVersion() string {
	if p := KernelPath(); p != "" {
		return VersionAt(p)
	}
	return versionIn(managedDir())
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
