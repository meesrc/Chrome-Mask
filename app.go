package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ghostmask/ghostmask/internal/browser"
	"github.com/ghostmask/ghostmask/internal/fingerprint"
	"github.com/ghostmask/ghostmask/internal/fsutil"
	"github.com/ghostmask/ghostmask/internal/logging"
	"github.com/ghostmask/ghostmask/internal/migrate"
	"github.com/ghostmask/ghostmask/internal/model"
	"github.com/ghostmask/ghostmask/internal/profile"
	"github.com/ghostmask/ghostmask/internal/proxypool"
	"github.com/ghostmask/ghostmask/internal/settings"
	"github.com/ghostmask/ghostmask/internal/uierr"
	"github.com/ghostmask/ghostmask/internal/xray"
	"github.com/google/uuid"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// dataDir holds all portable user data (profiles.json, proxies.json, and
// per-profile Chrome user-data dirs). Copying just this folder to another
// machine — alongside chrome-mask.exe — is enough to migrate everything.
const dataDir = "chrome-mask-data"

func profilesPath() string { return filepath.Join(dataDir, "profiles.json") }
func proxiesPath() string  { return filepath.Join(dataDir, "proxies.json") }

// App is the Wails-bound root. All exported methods are callable from JS
// as window.go.main.App.MethodName().
type App struct {
	ctx context.Context
	// store and proxies are nil while the app is locked: their files are
	// encrypted and cannot be opened until the access password supplies the key.
	store    *profile.Store
	proxies  *proxypool.Store
	settings *settings.Store

	installMu     sync.Mutex
	installCancel context.CancelFunc // nil when no kernel download is running
}

// ErrLocked is returned by every data call made before the access password has
// been entered.
var ErrLocked = uierr.New("locked")

func (a *App) requireUnlocked() error {
	if a.store == nil || a.proxies == nil {
		return ErrLocked
	}
	return nil
}

// openStores loads the profile and proxy stores. key is nil when no access
// password is set, in which case the files stay plaintext.
func (a *App) openStores(key []byte) error {
	store, err := profile.NewStoreWithKey(
		profilesPath(),
		filepath.Join(dataDir, "user-data"),
		key,
	)
	if err != nil {
		return fmt.Errorf("load profiles: %w", err)
	}
	proxies, err := proxypool.NewStoreWithKey(proxiesPath(), key)
	if err != nil {
		return fmt.Errorf("load proxies: %w", err)
	}
	a.store, a.proxies = store, proxies
	return nil
}

// fatalStartup stops the app on a failure it cannot sensibly continue past,
// leaving the reason on disk first.
//
// Continuing is not an option for these: guessing "no password" when
// settings.json is unreadable would both unlock the UI and try to read
// encrypted files as plaintext. But a bare panic in a windowsgui build is a
// window that never appears and nothing to debug from — doubly so now that
// logging is off by default. So: write the reason regardless of the log
// setting, then stop.
//
// Messages lead with English. The log file is UTF-8, and the rest of it is
// English already; a viewer that opens it as the system ANSI codepage (which
// PowerShell 5.1's Get-Content does) turns Chinese into mojibake, so the
// actionable sentence has to survive in ASCII.
func fatalStartup(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	if path := logging.Emergency("%s", msg); path != "" {
		msg += fmt.Sprintf("\n(written to %s / 详情已写入该文件)", path)
	}
	panic(msg)
}

func NewApp() *App {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		fatalStartup("cannot create data directory %s: %v / 无法创建数据目录", dataDir, err)
	}
	migrateLegacyLayout(dataDir)
	// Tell the browser package where portable data (including the
	// managed fingerprint-chromium install) lives, before anything
	// tries to resolve a Chrome path.
	browser.SetDataRoot(dataDir)
	// The Xray program, for VLESS / VMess / Trojan / Shadowsocks nodes.
	xray.SetDir(filepath.Join(dataDir, "xray"))

	setPath := filepath.Join(dataDir, "settings.json")
	set, err := settings.NewStore(setPath)
	if err != nil {
		fatalStartup("cannot read %s: %v\n"+
			"Refusing to start: with this file unreadable there is no way to tell "+
			"whether an access password guards the data.\n"+
			"Deleting it clears the access password, but an encrypted window list "+
			"then cannot be opened again.\n"+
			"该文件损坏时无法判断是否设了访问密码，因此拒绝启动。"+
			"删除它可以重置访问密码，但若窗口列表是加密的，将无法再打开。", setPath, err)
	}
	// Apply the stored log preference before anything else can log. Default is
	// off, so a fresh install writes no chrome-mask.log at all.
	if err := logging.SetEnabled(set.LogEnabled()); err != nil {
		// Nothing to log to yet, and an unwritable log must never block startup.
		_ = err
	}
	// Which kernel to launch. Applied before the version seed below, because
	// that reads version.txt from whichever kernel is selected.
	browser.SetKernelPath(set.KernelPath())
	browser.SetKernelVersion(set.KernelVersion())

	// Seed the version every profile fingerprint claims from the selected
	// kernel itself. Must happen after the kernel choice (it reads that
	// kernel's version.txt) and before the profile store loads (the store heals
	// stale UA versions against this value on load).
	fingerprint.SetKernelVersion(browser.InstalledVersion())

	if err := recoverRekey(set); err != nil {
		fatalStartup("cannot finish an interrupted password change: %v\n"+
			"No data is lost. Close anything that has files in %s open and start again.\n"+
			"上次修改访问密码时被中断，未能自动恢复。数据没有丢失，"+
			"请关闭占用该目录的程序后重新启动。", err, dataDir)
	}

	app := &App{settings: set}

	// Locked: leave the stores closed. Their files are encrypted with a key only
	// the password can derive, so there is nothing to load yet — Unlock() does it.
	if set.PasswordEnabled() {
		return app
	}
	if err := app.openStores(nil); err != nil {
		fatalStartup("%v", err)
	}
	return app
}

// migrateLegacyLayout moves data files/dirs from the project root (older
// layout) into the unified dataDir. Safe to re-invoke — never clobbers.
func migrateLegacyLayout(dst string) {
	move := func(src, target string) {
		if _, err := os.Stat(src); err != nil {
			return
		}
		if _, err := os.Stat(target); err == nil {
			return
		}
		if err := os.Rename(src, target); err != nil {
			log.Printf("migrate: %s -> %s failed: %v", src, target, err)
			return
		}
		log.Printf("migrate: moved %s -> %s", src, target)
	}
	move("profiles.json", filepath.Join(dst, "profiles.json"))
	move("proxies.json", filepath.Join(dst, "proxies.json"))
	move("user-data", filepath.Join(dst, "user-data"))
}

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

// shutdown quits any browser still running under our control. Without this,
// closing the manager leaves orphaned Chromium processes holding their
// user-data dirs open, plus their proxy bridges still listening. Our own window
// is already gone by now, so waiting for them freezes nothing.
func (a *App) shutdown(context.Context) { browser.StopAll() }

// JSLog — 前端桥接日志到 chorme-mask.log，便于排错。
func (a *App) JSLog(msg string) { log.Printf("[JS] %s", msg) }

// ----- Profile CRUD ---------------------------------------------------------

func (a *App) GetProfiles() []*model.Profile {
	if a.requireUnlocked() != nil {
		return nil
	}
	return a.store.List()
}

func (a *App) CreateProfile(name, proxy string) *model.Profile {
	if name == "" {
		name = fmt.Sprintf("Profile-%d", time.Now().Unix())
	}
	p := fingerprint.Random(name)
	p.Proxy = proxy
	_ = a.store.Put(p)
	return p
}

// PreviewProfile returns a freshly-randomised profile WITHOUT persisting it.
// Used by the create page to show a live fingerprint preview that the user can
// re-roll before committing. osHint: "" (this machine's OS), "windows", "macos", "linux".
func (a *App) PreviewProfile(osHint, langHint string) *model.Profile {
	return fingerprint.RandomWithHints("", osHint, langHint)
}

// PreviewSystemProfile returns a profile matching the machine this is running
// on. The create page opens with this rather than a random one; randomising is
// an explicit action.
func (a *App) PreviewSystemProfile(env fingerprint.HostEnv) *model.Profile {
	return fingerprint.ForHost("", env)
}

type LangDefaults struct {
	Language  string   `json:"language"`
	Languages []string `json:"languages"`
	Locale    string   `json:"locale"`
	Timezone  string   `json:"timezone"`
}

// DefaultsForLang returns the locale/languages/timezone bundle that matches the
// given BCP-47 tag. Empty Timezone if no mapping. Used by the fingerprint-
// settings tab to cascade updates when the user picks a new primary language.
// DefaultsForPlatform wraps fingerprint.DefaultsForPlatform for frontend use.
func (a *App) DefaultsForPlatform(uachPlatform, browserFullVersion string) fingerprint.PlatformBundle {
	return fingerprint.DefaultsForPlatform(uachPlatform, browserFullVersion)
}

// ListDevices returns all device presets (flat list; frontend groups by OS).
func (a *App) ListDevices() []fingerprint.Device { return fingerprint.Devices() }

// ApplyDevice returns the full bundle of values to cascade into a profile when
// the user picks a specific device preset.
func (a *App) ApplyDevice(deviceID, browserFullVersion string) *fingerprint.DeviceBundle {
	return fingerprint.ApplyDevice(deviceID, browserFullVersion)
}

func (a *App) DefaultsForLang(lang string) LangDefaults {
	out := LangDefaults{Language: lang, Locale: lang}
	if idx := strings.IndexByte(lang, '-'); idx > 0 {
		out.Languages = []string{lang, lang[:idx]}
	} else {
		out.Languages = []string{lang}
	}
	out.Timezone = fingerprint.LangToTimezone(lang)
	return out
}

// CreateFromPreview saves a fully-specified profile (typically an edited
// preview). Assigns ID and defaults name if missing.
func (a *App) CreateFromPreview(p *model.Profile) *model.Profile {
	if p.Name == "" {
		p.Name = fmt.Sprintf("Profile-%d", time.Now().Unix())
	}
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	// A launch password is only ever set through SetProfilePassword.
	p.LockHash, p.LockSalt = "", ""
	_ = a.store.Put(p)
	return p
}

func (a *App) UpdateProfile(p *model.Profile) error {
	if err := a.requireUnlocked(); err != nil {
		return err
	}
	// The launch password is not editable through this path: whatever the
	// caller sent, the stored pair stays. Otherwise saving the edit form with
	// the two fields blanked would remove the lock without knowing it.
	p.LockHash, p.LockSalt = "", ""
	if old, ok := a.store.Get(p.ID); ok {
		p.LockHash, p.LockSalt = old.LockHash, old.LockSalt
	}
	return a.store.Put(p)
}

// ReorderProfiles persists the order produced by drag-and-drop in the
// management list: each profile's SortOrder becomes its index in ids.
func (a *App) ReorderProfiles(ids []string) error {
	if err := a.requireUnlocked(); err != nil {
		return err
	}
	return a.store.Reorder(ids)
}

// DeleteResult reports what a delete actually removed, so the UI can be honest
// when browser data had to be left behind.
type DeleteResult struct {
	Deleted     int `json:"deleted"`     // profiles removed from the store
	DataRemoved int `json:"dataRemoved"` // profiles whose browser data went too
	DataKept    int `json:"dataKept"`    // custom dirs left alone, see removeUserData
}

// managedUserDataRoot is the only directory tree this app will delete from.
func managedUserDataRoot() (string, error) {
	return filepath.Abs(filepath.Join(dataDir, "user-data"))
}

// removeUserData deletes a profile's browser data, but ONLY when it sits inside
// the managed user-data root.
//
// UserDataDir is user-editable. Someone can point a profile at an arbitrary
// folder — including their real Chrome profile — and blindly deleting whatever
// path is in that field would destroy data this app never created. A custom
// location outside our root is therefore reported back, never removed.
func removeUserData(p *model.Profile) (bool, error) {
	if p == nil || p.UserDataDir == "" {
		return false, nil
	}
	root, err := managedUserDataRoot()
	if err != nil {
		return false, err
	}
	dir, err := filepath.Abs(p.UserDataDir)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return false, nil // different volume: definitely not ours
	}
	// Must sit strictly below the root: "." is the root itself, ".." escapes it.
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return false, err
	}
	return true, nil
}

// DeleteProfile removes a profile and its browser data. The browser is stopped
// first: while it runs its files are open, and on Windows that blocks deletion.
func (a *App) DeleteProfile(id string) (*DeleteResult, error) {
	p, ok := a.store.Get(id)
	if browser.Running(id) {
		_ = browser.Stop(id)
	}
	if err := a.store.Delete(id); err != nil {
		return nil, err
	}
	res := &DeleteResult{Deleted: 1}
	if !ok {
		return res, nil
	}
	removed, err := removeUserData(p)
	if err != nil {
		// The profile is already out of the list; a leftover directory is worth
		// logging but not worth failing the delete over.
		log.Printf("profile %s: remove user data: %v", id, err)
	}
	if removed {
		res.DataRemoved = 1
	} else {
		res.DataKept = 1
	}
	return res, nil
}

func (a *App) DeleteProfiles(ids []string) *DeleteResult {
	browser.StopMany(ids) // together, rather than one wait after another
	total := &DeleteResult{}
	for _, id := range ids {
		r, err := a.DeleteProfile(id)
		if err != nil || r == nil {
			continue
		}
		total.Deleted += r.Deleted
		total.DataRemoved += r.DataRemoved
		total.DataKept += r.DataKept
	}
	return total
}

// ----- Launch / Stop --------------------------------------------------------

func (a *App) LaunchProfile(id string) error {
	p, ok := a.store.Get(id)
	if !ok {
		return uierr.New("profileMissing")
	}
	if profileLocked(p) {
		return uierr.New("launchLocked")
	}
	return a.launch(p)
}

// LaunchProfileUnlocked starts a profile that has a launch password.
func (a *App) LaunchProfileUnlocked(id, password string) error {
	p, ok := a.store.Get(id)
	if !ok {
		return uierr.New("profileMissing")
	}
	if !checkProfilePassword(p, password) {
		return uierr.New("launchWrongPassword")
	}
	return a.launch(p)
}

func (a *App) launch(p *model.Profile) error {
	id := p.ID
	if err := browser.Launch(p); err != nil {
		return err
	}
	p.LastLaunched = time.Now().Unix()
	p.LaunchCount++
	_ = a.store.Put(p)
	wruntime.EventsEmit(a.ctx, "profile:launched", id)
	return nil
}

func (a *App) StopProfile(id string) error {
	err := browser.Stop(id)
	wruntime.EventsEmit(a.ctx, "profile:stopped", id)
	return err
}

func (a *App) LaunchProfiles(ids []string) int {
	n := 0
	for _, id := range ids {
		if err := a.LaunchProfile(id); err == nil {
			n++
		}
	}
	return n
}

func (a *App) StopProfiles(ids []string) int {
	n := browser.StopMany(ids)
	for _, id := range ids {
		wruntime.EventsEmit(a.ctx, "profile:stopped", id)
	}
	return n
}

func (a *App) IsRunning(id string) bool { return browser.Running(id) }

// ----- Fingerprint-Chromium install -----------------------------------------

// FPBrowserStatus returns whether the managed fingerprint-chromium binary
// is installed and where it lives. Frontend uses this on startup to
// decide whether to gate profile launches behind an install prompt.
func (a *App) FPBrowserStatus() browser.FPStatus { return browser.GetFPStatus() }

// InstallKernel downloads a tested official kernel and switches to it. On any
// failure, cancelling included, the kernel in use stays as it was. Emits
// "fp:progress" events {phase, done, total}.
func (a *App) InstallKernel(version string) error {
	err := a.whileInstalling(func(ctx context.Context, progress browser.Progress) error {
		return browser.InstallKernel(ctx, version, progress)
	})
	if err != nil {
		log.Printf("kernel %s not installed: %v", version, err)
		return err
	}
	return a.SelectKernel(version)
}

// InstallKernelFromURL downloads a kernel archive from an address the user
// typed and unpacks it next to the others. Unlike InstallKernel it does not
// switch to it: which windows the new kernel cannot open is only known once
// its version is, so the UI asks first and then selects it like any other.
func (a *App) InstallKernelFromURL(rawURL, sha256 string) (*browser.DownloadedKernel, error) {
	var k *browser.DownloadedKernel
	err := a.whileInstalling(func(ctx context.Context, progress browser.Progress) (err error) {
		k, err = browser.InstallKernelFromURL(ctx, rawURL, sha256, progress)
		return err
	})
	if err != nil {
		// Not the address: it may carry a token.
		log.Printf("kernel from a custom address not installed: %v", err)
		return nil, err
	}
	return k, nil
}

// whileInstalling runs one kernel download at a time, cancellable through
// CancelKernelInstall, reporting "fp:progress" events.
func (a *App) whileInstalling(work func(context.Context, browser.Progress) error) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.installMu.Lock()
	if a.installCancel != nil {
		a.installMu.Unlock()
		return uierr.New("kernelBusy")
	}
	a.installCancel = cancel
	a.installMu.Unlock()
	defer func() {
		a.installMu.Lock()
		a.installCancel = nil
		a.installMu.Unlock()
	}()

	return work(ctx, func(phase string, done, total int64) {
		if a.ctx == nil { // no window to report to, as in tests
			return
		}
		wruntime.EventsEmit(a.ctx, "fp:progress", map[string]any{
			"phase": phase,
			"done":  done,
			"total": total,
		})
	})
}

// CancelKernelInstall stops the running download, if any.
func (a *App) CancelKernelInstall() {
	a.installMu.Lock()
	defer a.installMu.Unlock()
	if a.installCancel != nil {
		a.installCancel()
	}
}

// Returns map of id -> running for bulk UI refresh.
func (a *App) GetRunningStatus() map[string]bool {
	out := make(map[string]bool)
	for _, p := range a.store.List() {
		out[p.ID] = browser.Running(p.ID)
	}
	return out
}

// ----- Clone ----------------------------------------------------------------

func (a *App) CloneProfile(id, newName string) (*model.Profile, error) {
	src, ok := a.store.Get(id)
	if !ok {
		return nil, uierr.New("profileMissing")
	}
	cp := *src
	cp.ID = uuid.NewString()
	if newName == "" {
		cp.Name = src.Name + " (copy)"
	} else {
		cp.Name = newName
	}
	cp.UserDataDir = ""
	cp.LastLaunched = 0
	cp.LaunchCount = 0
	if err := a.store.Put(&cp); err != nil {
		return nil, err
	}
	return &cp, nil
}

// ----- Proxy test -----------------------------------------------------------

type ProxyTestResult struct {
	OK      bool   `json:"ok"`
	IP      string `json:"ip"`
	Country string `json:"country"`
	City    string `json:"city"`
	Ms      int    `json:"ms"`
	Error   string `json:"error"`
}

// ipCheckURL answers with the caller's IP, country code and city. country.is
// states that commercial use is free and needs no key; ip-api.com, used before,
// is free for non-commercial use only. A variable so tests can point elsewhere.
var ipCheckURL = "https://api.country.is/?fields=city"

// TestProxy probes the given proxy URL by fetching ipCheckURL through it.
// Returns detected egress IP, geo info, and latency.
func (a *App) TestProxy(proxyURL string) *ProxyTestResult {
	res := &ProxyTestResult{}
	if proxyURL == "" {
		res.Error = uierr.New("proxyUrl").Error()
		return res
	}
	var u *url.URL
	if xray.IsLink(proxyURL) {
		// A node is tested the way it is used: through its own Xray process,
		// which is gone again when the test returns.
		proc, err := xray.Start(proxyURL)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		defer proc.Close()
		u, _ = url.Parse(proc.Addr())
	} else {
		var err error
		u, err = url.Parse(proxyURL)
		if err != nil || u.Host == "" {
			res.Error = uierr.New("proxyUrl").Error()
			return res
		}
	}
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(u)},
		Timeout:   10 * time.Second,
	}
	t0 := time.Now()
	r, err := client.Get(ipCheckURL)
	if err != nil {
		if xray.IsLink(proxyURL) {
			// The raw error names only the local listener, which tells the
			// user nothing about the node.
			res.Error = uierr.New("xrayNoReply").Error()
			return res
		}
		res.Error = err.Error()
		return res
	}
	defer r.Body.Close()
	res.Ms = int(time.Since(t0).Milliseconds())
	if r.StatusCode != http.StatusOK {
		res.Error = uierr.New("ipService", strconv.Itoa(r.StatusCode)).Error()
		return res
	}
	var data struct {
		IP      string `json:"ip"`
		Country string `json:"country"` // two-letter code; the UI names it
		City    string `json:"city"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&data); err != nil || data.IP == "" {
		res.Error = uierr.New("ipService", strconv.Itoa(r.StatusCode)).Error()
		return res
	}
	res.OK = true
	res.IP = data.IP
	res.Country = data.Country
	res.City = data.City
	return res
}

// ----- Migration bundle (cookies survive a device change) -------------------
//
// A plain-JSON export/import of profile settings used to live here too. It was
// removed: it looked like a backup but carried no browser state, so anyone who
// used it to move machines arrived with every profile logged out and the
// cookies left behind. The bundle below covers the same ground — it includes
// the profile metadata, and a profile that was never launched simply has no
// browser state to add — without that trap.

// MigrateResult is what the UI reports after an import. Multiple return values
// serialize badly across the Wails boundary, so this is a struct.
type MigrateResult struct {
	Imported     int    `json:"imported"`
	KeysRestored int    `json:"keysRestored"`
	KeysMissing  int    `json:"keysMissing"`
	Path         string `json:"path"`
}

// checkBundlePassphrase validates the passphrase offered for a bundle export.
//
// With an access password set, the bundle is sealed with THAT password — one
// secret to remember instead of two. It is verified here rather than accepted
// blindly: a typo would otherwise surface only on the far machine at import
// time, by which point the source machine may be gone.
//
// With no access password, an empty passphrase is allowed and produces an
// unencrypted bundle. A user who has declined to lock the app is not asking to
// invent a throwaway secret for every export. Typing one anyway still encrypts
// the bundle, so the protection remains available, just not compulsory.
//
// The trade-off is real and the UI states it: the bundle carries each profile's
// cookie master key, so an unencrypted one lets anyone holding the file log in
// as the user.
func (a *App) checkBundlePassphrase(passphrase string) error {
	if !a.settings.PasswordEnabled() {
		return nil // any passphrase, including none
	}
	if passphrase == "" {
		return uierr.New("needAccessPw")
	}
	if err := a.settings.Verify(passphrase); err != nil {
		return uierr.New("bundleWrongAccessPw")
	}
	return nil
}

// ExportBundleDialog writes a migration bundle.
//
// It carries the browser state — cookies, logins, history, extensions — plus
// each profile's cookie master key, so the profiles keep their sessions on
// another machine. Caches are left out, which is what keeps the file
// manageable.
//
// Running profiles are refused rather than silently exported half-written: the
// cookie DB is a live SQLite file.
func (a *App) ExportBundleDialog(ids []string, passphrase string) (string, error) {
	if err := a.requireUnlocked(); err != nil {
		return "", err
	}
	if err := a.checkBundlePassphrase(passphrase); err != nil {
		return "", err
	}
	var profiles []*model.Profile
	if len(ids) == 0 {
		profiles = a.store.List()
	} else {
		for _, id := range ids {
			if p, ok := a.store.Get(id); ok {
				profiles = append(profiles, p)
			}
		}
	}
	if len(profiles) == 0 {
		return "", uierr.New("noProfiles")
	}
	for _, p := range profiles {
		if browser.Running(p.ID) {
			return "", uierr.New("profileRunning", p.Name)
		}
	}

	proxies := map[string]*model.Proxy{}
	for _, px := range a.proxies.List() {
		proxies[px.ID] = px
	}

	defaultName := fmt.Sprintf("chrome-mask-migration-%s.cmbundle", time.Now().Format("20060102-150405"))
	path, err := wruntime.SaveFileDialog(a.ctx, wruntime.SaveDialogOptions{
		DefaultFilename: defaultName,
		Filters:         []wruntime.FileFilter{{DisplayName: "Chrome-Mask (*.cmbundle)", Pattern: "*.cmbundle"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	err = migrate.Export(migrate.ExportOptions{
		UserDataRoot: filepath.Join(dataDir, "user-data"),
		Profiles:     profiles,
		Proxies:      proxies,
		Passphrase:   passphrase,
		Dest:         path,
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

// ImportBundleDialog restores a bundle and re-seals each profile's cookie key
// with this machine's DPAPI, which is what makes the logins usable here.
// The passphrase here belongs to the machine that EXPORTED the bundle, so it is
// deliberately not checked against this machine's access password — the two are
// unrelated, and the only real test is whether AES-GCM authenticates.
//
// An empty passphrase is accepted: bundles exported without one open straight
// through. If the bundle turns out to be encrypted, migrate.Import returns
// ErrPassphraseRequired and the UI asks for it then — better than demanding a
// password up front for a file that may not need one.
func (a *App) ImportBundleDialog(passphrase string) (*MigrateResult, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	path, err := wruntime.OpenFileDialog(a.ctx, wruntime.OpenDialogOptions{
		Filters: []wruntime.FileFilter{{DisplayName: "Chrome-Mask (*.cmbundle)", Pattern: "*.cmbundle"}},
	})
	if err != nil || path == "" {
		return nil, err
	}

	res, err := migrate.Import(path, filepath.Join(dataDir, "user-data"), passphrase)
	if err != nil {
		// Distinguish "needs a password" from "wrong password": the first is a
		// perfectly normal outcome now that bundles can be exported without one.
		switch {
		case errors.Is(err, migrate.ErrPassphraseRequired):
			return nil, uierr.New("bundleEncrypted")
		case errors.Is(err, migrate.ErrWrongPassphrase):
			return nil, uierr.New("bundleBad")
		}
		return nil, err
	}
	out := &MigrateResult{KeysRestored: res.KeysRestored, KeysMissing: res.KeysMissing, Path: path}
	for _, p := range res.Profiles {
		if err := a.store.Put(p); err != nil {
			return nil, err
		}
		out.Imported++
	}
	for _, px := range res.Proxies {
		// Keep whatever the local pool already has; imported proxies only fill gaps.
		if _, exists := a.proxies.Get(px.ID); !exists {
			_ = a.proxies.Put(px)
		}
	}
	return out, nil
}

// ----- System settings ------------------------------------------------------

// AppSettings is what the settings page renders from. The password itself never
// crosses this boundary — only whether one is set.
type AppSettings struct {
	PasswordEnabled bool `json:"passwordEnabled"`
	LogEnabled      bool `json:"logEnabled"`
	LockWindowSize  bool `json:"lockWindowSize"`
}

func (a *App) GetSettings() AppSettings {
	return AppSettings{
		PasswordEnabled: a.settings.PasswordEnabled(),
		LogEnabled:      a.settings.LogEnabled(),
		LockWindowSize:  a.settings.LockWindowSize(),
	}
}

// lockWindowSize is read by main() before the window exists, so the very first
// frame already has the right style instead of flickering resizable.
func (a *App) lockWindowSize() bool { return a.settings.LockWindowSize() }

// SetLockWindowSize fixes or frees the manager window size and persists the
// choice. Applied in place — a preference about this window that only took
// effect after a restart would read as broken.
//
// Ungated on requireUnlocked for the same reason as SetLogEnabled: it touches
// no profile data.
func (a *App) SetLockWindowSize(on bool) error {
	if err := a.settings.SetLockWindowSize(on); err != nil {
		return err
	}
	// Locking a maximised window would leave it stuck maximised: the restore
	// path goes through the maximise box we are about to remove.
	if on && a.ctx != nil && wruntime.WindowIsMaximised(a.ctx) {
		wruntime.WindowUnmaximise(a.ctx)
	}
	return applyWindowLock(on)
}

// SetLogEnabled turns chrome-mask.log on or off and persists the choice. It
// applies immediately — no restart — so a user turning it on to reproduce a
// problem captures that very next launch.
//
// Deliberately not gated on requireUnlocked: settings.json is not encrypted and
// this touches no profile data, so it stays usable even when the stores aren't
// open.
func (a *App) SetLogEnabled(on bool) error {
	if err := a.settings.SetLogEnabled(on); err != nil {
		return err
	}
	return logging.SetEnabled(on)
}

// GetKernelChoices lists the selectable browser kernels for the settings page.
func (a *App) GetKernelChoices() []browser.KernelChoice { return browser.KernelChoices() }

// SelectKernel switches to an official kernel already on disk.
func (a *App) SelectKernel(version string) error {
	if !browser.OfficialKernelInstalled(version) {
		return browser.ErrBrowserNotInstalled
	}
	if err := a.settings.SetKernelVersion(version); err != nil {
		return err
	}
	browser.SetKernelPath("")
	browser.SetKernelVersion(version)
	browser.ResetGPUProbe()
	return a.syncKernelVersion()
}

// KernelConflicts names the windows that could not be opened after switching to
// the kernel at path or, with path empty, to the official version: a newer
// kernel has written their data.
func (a *App) KernelConflicts(path, version string) []string {
	names := []string{}
	if a.store == nil {
		return names
	}
	if path != "" {
		version = browser.VersionAt(path)
	}
	for _, p := range a.store.List() {
		if !browser.CanOpen(p.UserDataDir, version) {
			names = append(names, p.Name)
		}
	}
	return names
}

// SetKernelPath switches to a kernel of the user's own. Empty goes back to the
// official kernel chosen before. Takes effect on the next launch; windows already open keep
// the kernel they started with.
//
// The claimed Chrome version follows the kernel, so switching also re-seeds it
// — otherwise every profile would keep advertising the version of the kernel it
// was last healed against while a different engine runs.
//
// A kernel of the user's own has to live under the data directory: that is
// where a download puts it, and it is what makes the data folder complete when
// it is copied to another computer. A path set by an older version stays in
// force until the user picks something else.
func (a *App) SetKernelPath(p string) error {
	if p != "" && !insideDataDir(p) {
		return uierr.New("kernelOutside")
	}
	if err := a.settings.SetKernelPath(p); err != nil {
		return err
	}
	browser.SetKernelPath(p)
	browser.ResetGPUProbe()
	return a.syncKernelVersion()
}

func insideDataDir(p string) bool {
	root, err1 := filepath.Abs(dataDir)
	abs, err2 := filepath.Abs(p)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(root, abs)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// syncKernelVersion makes the generator and every loaded profile claim the
// version of the kernel now in use. While locked the stores are closed; Unlock
// loads them against the new version.
func (a *App) syncKernelVersion() error {
	fingerprint.SetKernelVersion(browser.InstalledVersion())
	if a.store == nil {
		return nil
	}
	return a.store.SyncKernelVersion()
}

// IsLocked tells the UI whether to show the unlock screen on startup.
func (a *App) IsLocked() bool { return a.settings.PasswordEnabled() }

// Unlock verifies the access password and, on success, derives the data key and
// opens the encrypted stores. Returns an error the UI can show on a bad attempt.
//
// Verification and decryption both happen here in Go: the key never reaches the
// frontend, and a wrong password fails at AES-GCM authentication rather than at
// a JS `if`.
func (a *App) Unlock(password string) error {
	key, err := a.settings.DataKey(password)
	if err != nil {
		return err
	}
	if err := a.openStores(key); err != nil {
		return err
	}
	return nil
}

// SetAccessPassword enables the lock or changes the password, re-encrypting the
// data files with the key derived from the new one. `current` is required once a
// password exists.
func (a *App) SetAccessPassword(current, next string) error {
	if err := a.requireUnlocked(); err != nil {
		return err
	}
	change, err := a.settings.PreparePassword(current, next)
	if err != nil {
		return err
	}
	return a.rekey(change)
}

// DisableAccessPassword turns the lock off and writes the data back as
// plaintext, so the next start needs no password.
func (a *App) DisableAccessPassword(current string) error {
	if err := a.requireUnlocked(); err != nil {
		return err
	}
	if !a.settings.PasswordEnabled() {
		return nil
	}
	change, err := a.settings.PrepareDisable(current)
	if err != nil {
		return err
	}
	return a.rekey(change)
}

// rekey moves both data files and settings.json to a new password as one step.
//
// Three files cannot be replaced at once, and any mix of old and new is data no
// single password opens. So both data files are staged first, and the write of
// settings.json is the only thing that decides: before it the old password
// opens everything, after it the new one does. recoverRekey finishes or undoes
// whatever an interruption left.
func (a *App) rekey(change *settings.PasswordChange) error {
	err := a.store.Rekey(change.Key, func() error {
		return a.proxies.Rekey(change.Key, func() error {
			return a.settings.CommitPassword(change, true)
		})
	})
	if err != nil {
		return err
	}
	// The password has changed, so nothing below may report failure: the next
	// start picks up whatever is left.
	if fsutil.HasStaged(profilesPath()) || fsutil.HasStaged(proxiesPath()) {
		return nil
	}
	if err := a.settings.FinishRekey(); err != nil {
		log.Printf("rekey: could not clear the pending mark: %v", err)
	}
	return nil
}

// recoverRekey completes a password change that was interrupted after it took
// effect, or drops the leftovers of one that never did. It needs no password:
// the staged files are already encrypted. Must run before the stores open.
func recoverRekey(set *settings.Store) error {
	step := fsutil.DiscardStaged
	if set.RekeyPending() {
		step = fsutil.PromoteStaged
	}
	for _, p := range []string{profilesPath(), proxiesPath()} {
		if err := step(p); err != nil {
			return err
		}
	}
	return set.FinishRekey()
}

// ----- Proxy pool -----------------------------------------------------------

func (a *App) GetProxies() []*model.Proxy {
	if a.requireUnlocked() != nil {
		return nil
	}
	return a.proxies.List()
}

// xrayEntry fills a pool entry from a share link: the link is stored whole as
// the URL, since it is what the launcher needs and there is nothing shorter
// that means the same.
func xrayEntry(p *model.Proxy, link, remark string) error {
	link = strings.TrimSpace(link)
	node, err := xray.Parse(link)
	if err != nil {
		return err
	}
	p.URL = link
	p.Type = "xray"
	p.Name = strings.TrimSpace(remark)
	if p.Name == "" {
		p.Name = node.Name
	}
	if p.Name == "" {
		p.Name = node.HostPort()
	}
	return nil
}

// XrayFields reads a share link into the values of the manual form.
func (a *App) XrayFields(link string) (*xray.Fields, error) { return xray.ToFields(link) }

// XrayLink builds the share link for a node typed in by hand. The link is what
// gets stored; the form is only another way of writing one.
func (a *App) XrayLink(f xray.Fields) (string, error) { return f.ToLink() }

func (a *App) AddProxy(name, proxyURL, note string) (*model.Proxy, error) {
	if proxyURL == "" {
		return nil, uierr.New("proxyUrl")
	}
	if xray.IsLink(proxyURL) {
		p := &model.Proxy{ID: uuid.NewString(), Note: note}
		if err := xrayEntry(p, proxyURL, name); err != nil {
			return nil, err
		}
		return p, a.proxies.Put(p)
	}
	u, err := url.Parse(proxyURL)
	if err != nil {
		// Not returned as-is: the error quotes the URL, password included.
		return nil, uierr.New("proxyUrl")
	}
	typ := u.Scheme
	if typ == "" {
		typ = "http"
	}
	p := &model.Proxy{
		ID:   uuid.NewString(),
		Name: name,
		URL:  proxyURL,
		Type: typ,
		Note: note,
	}
	if p.Name == "" {
		p.Name = u.Host
	}
	return p, a.proxies.Put(p)
}

// AddProxyParts composes a proxy URL from separate fields. Used by the UI form
// that asks for type / host:port / user / pass separately so users don't have
// to hand-assemble URL strings with encoding quirks.
func (a *App) AddProxyParts(remark, typ, host, user, pass string) (*model.Proxy, error) {
	if host == "" {
		return nil, uierr.New("proxyHost")
	}
	// For an Xray node the "host" field carries the share link.
	if typ == "xray" || xray.IsLink(host) {
		p := &model.Proxy{ID: uuid.NewString()}
		if err := xrayEntry(p, host, remark); err != nil {
			return nil, err
		}
		return p, a.proxies.Put(p)
	}
	if typ == "" {
		typ = "http"
	}
	u := &url.URL{Scheme: typ, Host: host}
	if user != "" {
		u.User = url.UserPassword(user, pass)
	}
	full := u.String()
	p := &model.Proxy{
		ID: uuid.NewString(), Name: remark, URL: full, Type: typ,
	}
	if p.Name == "" {
		p.Name = host
	}
	return p, a.proxies.Put(p)
}

// ProxyUpdateResult reports an edit's blast radius beyond the pool entry
// itself. Profiles store the proxy URL rather than the pool ID, so changing an
// address has to repoint every profile that used it — without that the window
// keeps launching through the address the user just replaced.
//
// A struct rather than extra return values: multiple non-error returns
// serialise badly across the Wails boundary.
type ProxyUpdateResult struct {
	Proxy   *model.Proxy `json:"proxy"`
	Synced  int          `json:"synced"`  // profiles repointed at the new URL
	Running int          `json:"running"` // of those, how many are open right now
}

// finishProxyEdit persists nothing itself — the caller has already stored the
// proxy. It propagates the URL change into the profiles and reports the count.
//
// A repoint failure is logged, not returned: the proxy edit itself succeeded,
// and failing the whole call would suggest otherwise.
func (a *App) finishProxyEdit(p *model.Proxy, oldURL string) *ProxyUpdateResult {
	res := &ProxyUpdateResult{Proxy: p}
	ids, err := a.store.RewriteProxyURL(oldURL, p.URL)
	if err != nil {
		log.Printf("proxy %s: repointing profiles at the new URL failed: %v", p.ID, err)
		return res
	}
	res.Synced = len(ids)
	for _, id := range ids {
		if browser.Running(id) {
			res.Running++
		}
	}
	if res.Synced > 0 {
		// Running windows keep the old upstream: the proxy is resolved once at
		// launch, and the bridge in front of it is already up.
		log.Printf("proxy %s: repointed %d profile(s) (%d running, still on the old address until restarted)",
			p.ID, res.Synced, res.Running)
	}
	return res
}

func (a *App) UpdateProxy(p *model.Proxy) (*ProxyUpdateResult, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	oldURL := ""
	if prev, ok := a.proxies.Get(p.ID); ok {
		oldURL = prev.URL
	}
	if err := a.proxies.Put(p); err != nil {
		return nil, err
	}
	return a.finishProxyEdit(p, oldURL), nil
}

// UpdateProxyParts updates remark/type/host/user/pass on an existing proxy,
// preserving its ID and test history, and repoints the profiles that used the
// old URL.
func (a *App) UpdateProxyParts(id, remark, typ, host, user, pass string) (*ProxyUpdateResult, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	p, ok := a.proxies.Get(id)
	if !ok {
		return nil, uierr.New("proxyMissing")
	}
	if host == "" {
		return nil, uierr.New("proxyHost")
	}
	if typ == "xray" || xray.IsLink(host) {
		// On a copy: a link that does not parse must leave the entry as it was.
		next := *p
		if err := xrayEntry(&next, host, remark); err != nil {
			return nil, err
		}
		oldURL := p.URL
		*p = next
		if err := a.proxies.Put(p); err != nil {
			return nil, err
		}
		return a.finishProxyEdit(p, oldURL), nil
	}
	if typ == "" {
		typ = "http"
	}
	u := &url.URL{Scheme: typ, Host: host}
	if user != "" {
		u.User = url.UserPassword(user, pass)
	}
	// Read before mutating: Get hands back the stored pointer.
	oldURL := p.URL
	p.Name = remark
	p.URL = u.String()
	p.Type = typ
	if err := a.proxies.Put(p); err != nil {
		return nil, err
	}
	return a.finishProxyEdit(p, oldURL), nil
}

func (a *App) DeleteProxy(id string) error { return a.proxies.Delete(id) }

// TestProxyByID runs TestProxy on a stored proxy and persists the result.
func (a *App) TestProxyByID(id string) *ProxyTestResult {
	p, ok := a.proxies.Get(id)
	if !ok {
		return &ProxyTestResult{Error: uierr.New("proxyMissing").Error()}
	}
	res := a.TestProxy(p.URL)
	p.LastTested = time.Now().Unix()
	p.LastOK = res.OK
	p.LastIP = res.IP
	p.LastMs = res.Ms
	if res.OK {
		geo := res.Country
		if res.City != "" {
			geo += " / " + res.City
		}
		p.LastGeo = geo
		p.LastError = ""
	} else {
		p.LastError = res.Error
	}
	_ = a.proxies.Put(p)
	return res
}

type BulkImportResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
}

// ImportProxiesBulk parses a newline-delimited list of proxy URLs and stores each.
// Lines may be:
//
//	host:port@user:pass    (assumed http; the promoted shorthand — address first)
//	host:port              (assumed http)
//	host:port:user:pass    (assumed http)
//	socks5://host:port@user:pass
//	http://user:pass@host:port
//	socks5://host:port
//	vless://… / vmess://… / trojan://… / ss://…   (a share link, run through Xray)
//
// Append `{remark}` to any line to set Name.
func (a *App) ImportProxiesBulk(text string) BulkImportResult {
	lines := splitLines(text)
	added, skipped := 0, 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		// Extract optional {remark} suffix: "<url> {this is remark}"
		remark := ""
		if lb := strings.IndexByte(line, '{'); lb >= 0 {
			rb := strings.LastIndexByte(line, '}')
			if rb > lb {
				remark = strings.TrimSpace(line[lb+1 : rb])
				line = strings.TrimSpace(line[:lb])
			}
		}
		if xray.IsLink(line) {
			p := &model.Proxy{ID: uuid.NewString()}
			if xrayEntry(p, line, remark) == nil && a.proxies.Put(p) == nil {
				added++
			} else {
				skipped++
			}
			continue
		}
		rawURL := normalizeProxyLine(line)
		if rawURL == "" {
			skipped++
			continue
		}
		u, err := url.Parse(rawURL)
		if err != nil {
			skipped++
			continue
		}
		typ := u.Scheme
		if typ == "" {
			typ = "http"
		}
		name := remark
		if name == "" {
			name = u.Host
		}
		p := &model.Proxy{
			ID: uuid.NewString(), Name: name, URL: rawURL, Type: typ,
		}
		if err := a.proxies.Put(p); err == nil {
			added++
		} else {
			skipped++
		}
	}
	return BulkImportResult{Added: added, Skipped: skipped}
}

// splitLines splits on CR/LF and drops blank lines.
func splitLines(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
}

// normalizeProxyLine turns shorthand proxy lines into proper URLs. The
// promoted shorthand is address-first — "host:port@user:pass" — because that
// is how providers hand lists out; the standard URL form (credentials first)
// still passes through unchanged. Which side of the '@' is the address is
// decided by which one parses as host:port, so the two forms can't collide.
func normalizeProxyLine(line string) string {
	scheme, rest := "http", line
	for _, s := range []string{"http", "https", "socks5h", "socks5", "socks"} {
		if strings.HasPrefix(line, s+"://") {
			scheme, rest = s, line[len(s)+3:]
			break
		}
	}
	if at := strings.IndexByte(rest, '@'); at >= 0 {
		addr, cred := rest[:at], rest[at+1:]
		a, c := isHostPort(addr), isHostPort(cred)
		if a && c {
			// Both sides qualify (a numeric password does that). Treat the side
			// with a dotted host as the address; when that doesn't decide it,
			// fall back to the standard URL order rather than guessing a flip.
			a = dottedHost(addr) && !dottedHost(cred)
			c = !a
		}
		if a {
			// host:port@user:pass — flip into URL order.
			return scheme + "://" + cred + "@" + addr
		}
		if c {
			// user:pass@host:port — already URL order.
			return scheme + "://" + rest
		}
		return "" // neither side looks like an address
	}
	parts := strings.SplitN(rest, ":", 4)
	switch len(parts) {
	case 2:
		return scheme + "://" + rest
	case 4:
		return scheme + "://" + parts[2] + ":" + parts[3] + "@" + parts[0] + ":" + parts[1]
	}
	return ""
}

// isHostPort reports whether s is exactly "host:port" — one colon, numeric
// port. Deliberately strict: it is the discriminator between the two '@'
// orientations in normalizeProxyLine, so "user:pass" (non-numeric tail) must
// not qualify.
func isHostPort(s string) bool {
	i := strings.LastIndexByte(s, ':')
	if i <= 0 || i == len(s)-1 || strings.IndexByte(s[:i], ':') >= 0 {
		return false
	}
	for _, r := range s[i+1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// dottedHost reports whether the host part of "host:port" contains a dot —
// an IP or a domain, as opposed to a bare username that happens to have a
// numeric password.
func dottedHost(s string) bool {
	if i := strings.LastIndexByte(s, ':'); i > 0 {
		return strings.IndexByte(s[:i], '.') >= 0
	}
	return false
}
