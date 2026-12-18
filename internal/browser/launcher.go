package browser

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ghostmask/ghostmask/internal/model"
	"github.com/ghostmask/ghostmask/internal/proxybridge"
	"github.com/ghostmask/ghostmask/internal/uierr"
	"github.com/ghostmask/ghostmask/internal/xray"
)

// session tracks a launched browser process so Stop() can end it and
// Running() can report status. We hold the *exec.Cmd to access the OS process
// handle. bridge is the per-profile local proxy — the credential bridge, or the
// Xray process of a node — non-nil only when the upstream needs one; it must be
// closed with the process or the listener (and the Xray process) leaks.
type session struct {
	cmd    *exec.Cmd
	bridge proxyFront
	done   chan struct{} // closed once the process is gone and the entry removed
}

var (
	mu       sync.Mutex
	sessions = map[string]*session{}
	closing  bool // the manager is quitting; nothing may start any more
)

// How long a browser gets to quit by itself. Chromium writes cookies to disk
// only every 30 seconds or on a clean exit, so killing it loses a fresh login.
var (
	exitTimeout   = 15 * time.Second // then it is killed
	exitFallback  = 5 * time.Second  // then its windows are closed one by one
	exitPollEvery = 200 * time.Millisecond
)

// ErrBrowserNotInstalled is returned when Launch can't locate the browser
// executable. The UI catches it and opens the install modal.
var ErrBrowserNotInstalled = uierr.New("notInstalled")

// resolveBrowserPath finds which executable to launch, in descending priority:
// GHOSTMASK_CHROME env, browser_path.txt / chrome_path.txt alongside the exe,
// a self-built kernel under chromium-kernel/, then the managed install. The
// overrides let power users point at their own build without touching
// fp-chromium/; chromium-kernel/ is the supported home for one.
func resolveBrowserPath() string {
	if v := strings.TrimSpace(os.Getenv("GHOSTMASK_CHROME")); v != "" {
		if _, err := os.Stat(v); err == nil {
			return v
		}
	}
	for _, name := range []string{"browser_path.txt", "chrome_path.txt"} {
		if b, err := os.ReadFile(name); err == nil {
			p := strings.TrimSpace(string(b))
			if p != "" {
				if _, err := os.Stat(p); err == nil {
					return p
				}
			}
		}
	}
	return selectedBinaryPath()
}

// baseChromiumArgs are the flags every profile gets regardless of fingerprint.
// Kept deliberately small: each extra flag is a potential fingerprint signal,
// and we do NOT open a remote-debugging port because nothing here drives the
// browser over CDP.
//
// --no-first-run is required here: ungoogled-chromium opens
// chrome://ungoogled-first-run/ on a profile's first run, and that tab is added
// in code, so neither the distribution block nor an empty first_run_tabs list
// suppresses it. The flag also skips initial_preferences processing, which is
// why a fresh profile gets primed separately — see primeProfile.
//
// Translate is opt-in and only possible on a patched kernel. On the upstream
// release NO combination of flags can turn it on: ungoogled gates it on a
// Google API key that the build never ships (google_api_key="" in flags.gn),
// and there are three separate key checks, one of which guards the context
// menu specifically. Our own build lifts all three; it says so via
// KernelCaps().Translate, which is why this is a capability check and not a
// version check.
//
// Only --translate-script-url is sent. --translate-security-origin is on
// Chromium's unsupported-switch list and hangs a yellow warning banner over
// every window; the patched kernel does not need it.
func baseChromiumArgs(userDataDir string) []string {
	args := []string{
		"--user-data-dir=" + userDataDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-session-crashed-bubble",
		// On the managed kernel the store's "Add to Chrome" button cannot work
		// (see webStoreArgs), so opening a .crx directly is the way to install.
		// That needs this ungoogled switch, which turns
		// "download the .crx as a file" into an install prompt. No web-visible
		// surface changes; it only affects how the browser handles the download.
		"--extension-mime-request-handling=always-prompt-for-install",
	}
	args = append(args, webStoreArgs...)
	if KernelCaps().Translate {
		args = append(args, "--translate-script-url="+translateScriptURL)
	}
	return args
}

// translateScriptURL is Google's public translate element library — the same
// endpoint stock Chrome uses, before ungoogled's domain substitution rewrites
// it to the unresolvable translate.9oo91eapis.qjz9zk.
const translateScriptURL = "https://translate.googleapis.com/translate_a/element.js"

// webStoreArgs re-enable one-click installs straight from the real Chrome Web
// Store. Both kernels are ungoogled-chromium, which does two things that break
// the store's "Add to Chrome" button:
//
//  1. Domain substitution rewrites the webstore constants in the source
//     (chromewebstore.google.com -> chromewebstore.9oo91e.qjz9zk, and the CRX
//     endpoint likewise), so the store origin no longer matches the compiled-in
//     URL that _api_features.json grants webstorePrivate/management to. The
//     button greys out because the page can no longer see chrome.webstorePrivate.
//  2. The default CRX download URL points at the same dead .qjz9zk host.
//
// These flags fix both. A third break needs a kernel patch: inox-patchset/0005
// empties DownloadCrx() and StartCrxInstaller(), so the button works but nothing
// downloads. 027-restore-webstore-install.patch puts them back, hence one-click
// installs work on the self-built kernel and not on the managed one.
//
//   - --apps-gallery-url routes through webstore_override.cc's *delegated
//     availability check* (upstream Chromium code ungoogled leaves intact),
//     which grants webstorePrivate + management to any page whose origin equals
//     this switch's value. Verified locally: with the flag the store origin
//     sees both APIs, without it neither. It is NOT on Chromium's bad-flags
//     list, so no yellow warning banner, and it changes nothing web-visible on
//     ordinary sites — webstorePrivate stays absent everywhere but the store,
//     exactly as in stock Chrome.
//   - --apps-gallery-update-url is what WebstoreInstaller builds the CRX
//     download URL from (extensions/browser/webstore_installer.cc), with
//     prodversion/acceptformat auto-appended. Pointed back at the live Google
//     endpoint, completeInstall() downloads and installs the real .crx.
//
// beginInstallWithManifest3 uses the manifest the store page hands it and
// resolves the prompt icon against the store origin, so nothing in the install
// flow depends on the dead API host. Install-signature verification fails open
// on a non-official build (no Google signing infrastructure), so it does not
// block.
var webStoreArgs = []string{
	"--apps-gallery-url=https://chromewebstore.google.com",
	"--apps-gallery-update-url=https://clients2.google.com/service/update2/crx",
}


// primeProfile runs the browser once, invisibly, so it applies
// initial_preferences (the default search engine) to a brand-new profile.
//
// The bind is that initial_preferences is only read during a profile's first
// run, but a visible first run means ungoogled's first-run tab. --no-startup-window
// gives us first-run processing with no window at all; the process then has
// nothing to keep it alive and exits on its own, typically in a couple of
// seconds. Afterwards every real launch can pass --no-first-run.
//
// Best-effort: a failure here costs the default search engine, not the launch.
func primeProfile(browserPath, userDataDir string) error {
	if _, err := os.Stat(filepath.Join(userDataDir, "Default", "Preferences")); err == nil {
		return nil // already had its first run
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, browserPath,
		"--user-data-dir="+userDataDir,
		"--no-startup-window",
		"--no-default-browser-check",
	)
	if err := cmd.Run(); err != nil {
		// CommandContext kills on timeout; the profile may still be usable.
		return fmt.Errorf("priming run: %w", err)
	}
	return nil
}

// windowModeArgs handles the "custom window" mode (ScreenW/H == 0): no
// --window-size is pinned, so Chromium restores whatever bounds the user last
// dragged the window to — that memory is native (Preferences' window_placement,
// written by the browser itself), we only have to not override it. The very
// first visible launch has no remembered bounds yet: it opens at 6/7 of the
// host screen, centered (falling back to maximized when the screen size can't
// be read). The one-time size is not recorded by us — whatever the user drags
// it to afterwards is what Chromium remembers.
//
// Lives in the launcher rather than buildFingerprintFlags because the decision
// needs the filesystem (has this profile ever shown a window?), and fpflags is
// a pure Profile→flags translation.
func windowModeArgs(p *model.Profile, caps Caps) []string {
	pinned := p.ScreenW > 0 && p.ScreenH > 0
	if pinned && !caps.ScreenSpoofing {
		return nil // window IS the claimed resolution, set in buildFingerprintFlags
	}
	if hasWindowPlacement(p.UserDataDir) {
		return nil // Chromium restores the remembered size on its own
	}
	hostW, hostH := hostScreenSize()
	// With spoofing on, the window must fit inside BOTH the screen the profile
	// claims (or window.outer* exceeds screen.*, which no real window does) and
	// the physical display (or the OS clamps it and the size is a surprise).
	w, h := hostW, hostH
	if pinned && caps.ScreenSpoofing {
		if hostW == 0 || p.ScreenW < hostW {
			w = p.ScreenW
		}
		if hostH == 0 || p.ScreenH < hostH {
			h = p.ScreenH
		}
	}
	if w <= 0 || h <= 0 {
		return []string{"--start-maximized"}
	}
	ww, wh := w*6/7, h*6/7
	args := []string{fmt.Sprintf("--window-size=%d,%d", ww, wh)}
	// Centre within the physical display; the claimed screen has no position.
	if hostW > 0 && hostH > 0 {
		args = append(args, fmt.Sprintf("--window-position=%d,%d",
			max(0, (hostW-ww)/2), max(0, (hostH-wh)/2)))
	}
	return args
}

// hasWindowPlacement reports whether the profile has ever recorded window
// bounds. primeProfile creates Preferences without opening a window, so the
// key only appears after a real, visible session.
func hasWindowPlacement(userDataDir string) bool {
	b, err := os.ReadFile(filepath.Join(userDataDir, "Default", "Preferences"))
	if err != nil {
		return false
	}
	return strings.Contains(string(b), `"window_placement"`)
}

// startupArgs decides what the browser shows on launch.
//
// Session restore rides on --restore-last-session rather than the
// session.restore_on_startup preference: that pref is one of Chromium's
// *protected* ones (MAC-verified in Secure Preferences), so writing it
// ourselves gets reset — the same wall the default search engine hit.
//
// A URL is only appended when the profile actually has one. Passing about:blank
// unconditionally would plant an extra blank tab in front of every restored
// session, and an empty StartURL is supposed to mean "open nothing". Likewise a
// start page that is about to be restored is not opened again: every launch
// would add one more copy of it.
func startupArgs(p *model.Profile) []string {
	var args []string
	if p.RestoreTabs {
		args = append(args, "--restore-last-session")
	}
	if url := strings.TrimSpace(p.StartURL); url != "" {
		if !p.RestoreTabs || !sessionHolds(p.UserDataDir, url) {
			args = append(args, url)
		}
	} else if !p.RestoreTabs {
		// Nothing to restore and nothing to open: give it an explicit blank tab
		// so the window isn't left showing the new-tab page.
		args = append(args, "about:blank")
	}
	return args
}

// sessionHolds reports whether the tabs Chromium will restore include url. After
// an unclean exit it restores nothing, so the answer is then no. The session
// file is Chromium's own binary format, but URLs sit in it as plain text.
func sessionHolds(userDataDir, url string) bool {
	profile := filepath.Join(userDataDir, "Default")
	prefs, err := os.ReadFile(filepath.Join(profile, "Preferences"))
	if err != nil || !strings.Contains(string(prefs), `"exit_type":"Normal"`) {
		return false
	}
	// Named by timestamp, and Glob sorts: the last one is the latest.
	files, _ := filepath.Glob(filepath.Join(profile, "Sessions", "Session_*"))
	if len(files) == 0 {
		return false
	}
	b, err := os.ReadFile(files[len(files)-1])
	return err == nil && strings.Contains(string(b), url)
}

// alignVersion returns p claiming a version the kernel can back up. The major
// in the UA string always comes from the engine, while client hints repeat
// whatever version we pass — so a profile naming another major reports two
// versions at once. Returns a copy when it changes anything: the stored profile
// is the store's to update.
func alignVersion(p *model.Profile, kernelVersion string) *model.Profile {
	if kernelVersion == "" || majorOf(p.BrowserFullVersion) == majorOf(kernelVersion) {
		return p
	}
	log.Printf("profile %s: claims Chrome %q but the kernel is %s; using the kernel's version",
		p.ID, p.BrowserFullVersion, kernelVersion)
	q := *p
	q.BrowserFullVersion = kernelVersion
	q.BrowserVersion = strconv.Itoa(majorOf(kernelVersion))
	return &q
}

func Launch(p *model.Profile) error {
	mu.Lock()
	if _, ok := sessions[p.ID]; ok {
		mu.Unlock()
		return uierr.New("alreadyRunning")
	}
	mu.Unlock()

	browserPath := resolveBrowserPath()
	if browserPath == "" {
		return ErrBrowserNotInstalled
	}
	// The version of the binary about to run, which is not necessarily the one
	// chosen in settings: GHOSTMASK_CHROME and browser_path.txt outrank it.
	kernelVersion := binaryVersion(browserPath)
	if kernelVersion == "" {
		kernelVersion = InstalledVersion()
	}
	p = alignVersion(p, kernelVersion)
	if err := os.MkdirAll(p.UserDataDir, 0755); err != nil {
		return err
	}
	// Refuse a downgrade before spending a launch on it: Chromium would start,
	// CHECK-fail on the newer on-disk schema and vanish, leaving nothing for the
	// user to go on. See profileversion.go.
	if err := checkProfileVersion(p.UserDataDir, kernelVersion); err != nil {
		log.Printf("profile %s: %v", p.ID, err)
		return err
	}
	// Seed a Google default search engine for fresh profiles (ungoogled-chromium
	// ships none). Written next to the binary; only read during a profile's
	// first run, which primeProfile then performs without showing a window.
	// Both are non-fatal: a missing search engine must not block the launch.
	if err := ensureInitialPreferences(browserPath); err != nil {
		log.Printf("profile %s: write initial_preferences: %v", p.ID, err)
	}
	if err := primeProfile(browserPath, p.UserDataDir); err != nil {
		log.Printf("profile %s: %v", p.ID, err)
	}

	proxyArg, bridge, err := resolveProxy(p)
	if err != nil {
		// An error written for the user goes up as it is: a prefix would stop
		// the UI from recognising and translating it.
		if strings.HasPrefix(err.Error(), "err.") {
			return err
		}
		return fmt.Errorf("proxy setup: %w", err)
	}

	args := baseChromiumArgs(p.UserDataDir)
	if proxyArg != "" {
		args = append(args, proxyArg)
	}

	caps := KernelCaps()
	// The GPU probe costs a headless kernel launch on first use; only pay for
	// it when the profile actually opted into GPU spoofing. With the default
	// gpuMode ("disable") the flag builder forces the surface off regardless,
	// so the probe's answer would be dead weight.
	hostGPU := false
	if p.GPUMode == "enable" {
		hostGPU = HostGPUAccelerated()
	}
	plan := buildFingerprintFlags(p, majorOf(kernelVersion), caps, hostGPU)
	for _, n := range plan.Notes {
		log.Printf("profile %s: fingerprint flag note: %s", p.ID, n)
	}
	args = append(args, plan.Args...)

	args = append(args, windowModeArgs(p, caps)...)
	args = append(args, startupArgs(p)...)

	// The full command line, once, at launch. Every "why is the browser not
	// doing X" question so far has been answered by seeing exactly which flags
	// reached it — and Chromium itself only reveals them in a crash dump.
	log.Printf("profile %s: launching %s\n  args: %s", p.ID, browserPath, strings.Join(args, " "))

	if err := start(p.ID, exec.Command(browserPath, args...), bridge); err != nil {
		closeBridge(bridge)
		return err
	}
	return nil
}

// start runs cmd and tracks it as the profile's browser. The checks repeat the
// one at the top of Launch because getting here can take seconds: meanwhile the
// manager may have begun quitting, or a second launch may have got in first.
func start(id string, cmd *exec.Cmd, bridge proxyFront) error {
	mu.Lock()
	defer mu.Unlock()
	if closing {
		return errors.New("the app is closing")
	}
	if _, ok := sessions[id]; ok {
		return uierr.New("alreadyRunning")
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start browser: %w", err)
	}
	s := &session{cmd: cmd, bridge: bridge, done: make(chan struct{})}
	sessions[id] = s

	// Reaper: however the process ends, drop the session entry and tear down
	// the bridge with it.
	go func() {
		_ = cmd.Wait()
		mu.Lock()
		delete(sessions, id)
		mu.Unlock()
		closeBridge(s.bridge)
		log.Printf("profile %s closed", id)
		close(s.done)
	}()
	return nil
}

// resolveProxy decides what to hand Chromium's --proxy-server.
//
// Chromium silently discards inline credentials, so an authenticated upstream
// is fronted by a local credential-free bridge and the browser is pointed at
// that instead. Credential-free upstreams are passed through unchanged, which
// avoids paying for a bridge we don't need.
//
// A VLESS / VMess / Trojan / Shadowsocks share link is a protocol Chromium does
// not speak at all: an Xray process is started for it and the browser gets that
// process's local SOCKS5 listener.
func resolveProxy(p *model.Profile) (string, proxyFront, error) {
	raw := strings.TrimSpace(p.Proxy)
	if raw == "" {
		// Explicitly direct, so an OS-level proxy isn't silently inherited.
		return "--no-proxy-server", nil, nil
	}
	if xray.IsLink(raw) {
		x, err := xray.Start(raw)
		if err != nil {
			return "", nil, err
		}
		log.Printf("profile %s: xray on %s", p.ID, x.Addr())
		return "--proxy-server=" + x.Addr(), x, nil
	}
	b, err := proxybridge.Start(raw)
	switch {
	case errors.Is(err, proxybridge.ErrNoAuthNeeded):
		return "--proxy-server=" + raw, nil, nil
	case err != nil:
		return "", nil, err
	}
	log.Printf("profile %s: proxy bridge %s -> upstream with credentials", p.ID, b.Addr())
	return "--proxy-server=" + b.Addr(), b, nil
}

// proxyFront is whatever stands between the browser and its upstream proxy for
// the life of the window.
type proxyFront interface{ Close() error }

func closeBridge(b proxyFront) {
	if b == nil {
		return
	}
	if err := b.Close(); err != nil {
		log.Printf("close proxy bridge: %v", err)
	}
}

// Stop quits the profile's browser and returns once it is gone. The profile
// counts as running until then, so it cannot be relaunched, exported or deleted
// while its data is still being written.
func Stop(id string) error {
	mu.Lock()
	s, ok := sessions[id]
	mu.Unlock()
	if !ok {
		return errors.New("not running")
	}
	s.quit(id)
	return nil
}

func (s *session) quit(id string) {
	pid := s.cmd.Process.Pid
	poll := time.NewTicker(exitPollEvery)
	defer poll.Stop()
	fallback, deadline := time.After(exitFallback), time.After(exitTimeout)

	asked := requestExit(pid)
	for {
		select {
		case <-s.done:
			return
		case <-poll.C:
			if !asked { // still starting up, no window yet
				asked = requestExit(pid)
			}
		case <-fallback:
			requestClose(pid)
		case <-deadline:
			log.Printf("profile %s: did not exit within %s, killing it", id, exitTimeout)
			_ = s.cmd.Process.Kill()
			<-s.done
			return
		}
	}
}

func Running(id string) bool {
	mu.Lock()
	defer mu.Unlock()
	_, ok := sessions[id]
	return ok
}

// StopMany stops the given profiles at the same time and returns how many were
// running.
func StopMany(ids []string) int {
	var wg sync.WaitGroup
	var n atomic.Int32
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if Stop(id) == nil {
				n.Add(1)
			}
		}()
	}
	wg.Wait()
	return int(n.Load())
}

// StopAll stops every running profile and refuses further launches. Called on
// app shutdown so closing the manager doesn't leave orphaned browser processes
// and listening bridges.
func StopAll() {
	mu.Lock()
	closing = true
	ids := make([]string, 0, len(sessions))
	for id := range sessions {
		ids = append(ids, id)
	}
	mu.Unlock()
	StopMany(ids)
}
