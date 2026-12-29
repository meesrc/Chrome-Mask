package fingerprint

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// withKernelVersion pins the package-global kernel version for one test and
// restores the previous value afterwards, keeping tests order-independent.
func withKernelVersion(t *testing.T, full string) {
	t.Helper()
	_, prev := KernelVersion()
	SetKernelVersion(full)
	t.Cleanup(func() { SetKernelVersion(prev) })
}

func TestKernelVersionParsing(t *testing.T) {
	withKernelVersion(t, "")
	cases := []struct{ in, wantMajor, wantFull string }{
		{"148.0.7778.215", "148", "148.0.7778.215"},
		{"  148.0.7778.215\n", "148", "148.0.7778.215"}, // version.txt often has a trailing newline
		{"148", "148", "148"},
		{"", "", ""},
	}
	for _, c := range cases {
		SetKernelVersion(c.in)
		major, full := KernelVersion()
		if major != c.wantMajor || full != c.wantFull {
			t.Errorf("SetKernelVersion(%q) → (%q, %q), want (%q, %q)", c.in, major, full, c.wantMajor, c.wantFull)
		}
	}
}

func TestRandomWithHintsRespectsOSHint(t *testing.T) {
	withKernelVersion(t, "")
	wantUACH := map[string]string{
		"windows": "Windows",
		"macos":   "macOS",
		"linux":   "Linux",
		"android": "Android",
	}
	for osHint, uach := range wantUACH {
		// Several rounds because the pool pick is random within the family.
		for i := 0; i < 10; i++ {
			p := RandomWithHints("t", osHint, "")
			if p.UACHPlatform != uach {
				t.Fatalf("osHint=%q produced UACHPlatform=%q, want %q", osHint, p.UACHPlatform, uach)
			}
		}
	}
}

func TestRandomProfileInternalConsistency(t *testing.T) {
	withKernelVersion(t, "")
	seen := map[string]bool{}
	for i := 0; i < 30; i++ {
		p := Random("t")
		if p.ID == "" || seen[p.ID] {
			t.Fatalf("profile ID empty or duplicated: %q", p.ID)
		}
		seen[p.ID] = true
		// The UA string carries the REDUCED version ("148.0.0.0"), which is what
		// Chrome actually sends and what the kernel derives on its own. The
		// four-part version belongs in the client hints, not here — a UA quoting
		// it is a shape no real Chrome produces.
		if !strings.Contains(p.UserAgent, "Chrome/"+UAVersion(p.BrowserFullVersion)) {
			t.Fatalf("UA %q does not carry reduced version of %q", p.UserAgent, p.BrowserFullVersion)
		}
		if strings.Contains(p.UserAgent, "Chrome/"+p.BrowserFullVersion) && strings.Count(p.BrowserFullVersion, ".") == 3 {
			t.Fatalf("UA %q leaks the full four-part version", p.UserAgent)
		}
		if !strings.HasPrefix(p.BrowserFullVersion, p.BrowserVersion+".") && p.BrowserFullVersion != p.BrowserVersion {
			t.Fatalf("major %q is not a prefix of full %q", p.BrowserVersion, p.BrowserFullVersion)
		}
		if len(p.Languages) == 0 || p.Languages[0] != p.Language {
			t.Fatalf("Languages %v inconsistent with Language %q", p.Languages, p.Language)
		}
		if p.Timezone == "" || p.HWConcurrency <= 0 {
			t.Fatalf("missing basics: tz=%q cores=%d", p.Timezone, p.HWConcurrency)
		}
		// Screen defaults to the custom window mode: 0×0 = no --window-size,
		// first launch maximized, size remembered by Chromium afterwards.
		if p.ScreenW != 0 || p.ScreenH != 0 {
			t.Fatalf("screen = %dx%d, want 0x0 (custom window default)", p.ScreenW, p.ScreenH)
		}
		if p.Mobile != (p.UACHPlatform == "Android") {
			t.Fatalf("Mobile=%v inconsistent with UACHPlatform=%q", p.Mobile, p.UACHPlatform)
		}
		// Not "proxy": Chromium never proxies UDP, so that setting lets WebRTC
		// reach STUN directly and publish the host's real IP past the profile's
		// proxy. "disable" turns off non-proxied UDP and WebRTC falls back to
		// TCP, which does go through the proxy.
		if p.WebRTCMode != "disable" {
			t.Fatalf("WebRTCMode = %q, want default %q", p.WebRTCMode, "disable")
		}
	}
}

// Chrome's UA reduction zeroes everything after the major. The kernel emits
// the reduced form on its own, so anything we generate or display has to match
// it — otherwise the manager shows a UA the browser never sends.
func TestUAVersionReducesToMajor(t *testing.T) {
	cases := map[string]string{
		"148.0.7778.215": "148.0.0.0",
		"122.0.6261.128": "122.0.0.0",
		"150":            "150.0.0.0",
		" 131.0.1.2 ":    "131.0.0.0",
		"":               "",
	}
	for in, want := range cases {
		if got := UAVersion(in); got != want {
			t.Errorf("UAVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRandomWithHintsLangHintOverridesLocaleAndTimezone(t *testing.T) {
	withKernelVersion(t, "")
	p := RandomWithHints("t", "windows", "zh-CN")
	if p.Language != "zh-CN" || p.Locale != "zh-CN" {
		t.Fatalf("lang/locale = %q/%q, want zh-CN", p.Language, p.Locale)
	}
	if len(p.Languages) != 2 || p.Languages[0] != "zh-CN" || p.Languages[1] != "zh" {
		t.Fatalf("Languages = %v, want [zh-CN zh]", p.Languages)
	}
	if p.Timezone != "Asia/Shanghai" {
		t.Fatalf("Timezone = %q, want Asia/Shanghai (from langToTZ)", p.Timezone)
	}

	// A tag with no region and no timezone mapping: language applied, timezone
	// left as randomly picked (still non-empty).
	p2 := RandomWithHints("t", "windows", "eo")
	if len(p2.Languages) != 1 || p2.Languages[0] != "eo" {
		t.Fatalf("Languages = %v, want [eo]", p2.Languages)
	}
	if p2.Timezone == "" {
		t.Fatal("timezone must keep its random value when the lang has no mapping")
	}
}

func TestRandomUsesInstalledKernelVersion(t *testing.T) {
	withKernelVersion(t, "150.0.7000.99")
	p := Random("t")
	if p.BrowserFullVersion != "150.0.7000.99" || p.BrowserVersion != "150" {
		t.Fatalf("profile version = %q/%q, want kernel 150.0.7000.99", p.BrowserVersion, p.BrowserFullVersion)
	}
	// The kernel's major reaches the UA; its build/patch reach only the hints.
	if !strings.Contains(p.UserAgent, "Chrome/150.0.0.0") {
		t.Fatalf("UA %q does not carry the kernel version in reduced form", p.UserAgent)
	}
}

func TestForHostMirrorsTheMachine(t *testing.T) {
	withKernelVersion(t, "")
	env := HostEnv{
		ScreenW: 2560, ScreenH: 1600,
		HWConcurrency: 20, DeviceMemory: 32, PixelRatio: 1.5,
		Language: "zh-CN",
		// Deliberately not the timezone zh-CN would imply: a real user's
		// language and location need not agree, and the host's actual zone is
		// the honest value.
		Timezone: "Europe/Berlin",
	}
	p := ForHost("host", env)

	// Screen is NOT mirrored: the custom window mode (0×0) is more
	// host-consistent than pinning --window-size to the full screen, which
	// would make window.outer* equal screen.* — a shape no maximized browser
	// with a taskbar ever shows.
	if p.ScreenW != 0 || p.ScreenH != 0 {
		t.Errorf("screen = %dx%d, want 0x0 (custom window default)", p.ScreenW, p.ScreenH)
	}
	if p.HWConcurrency != 20 || p.DeviceMemory != 32 || p.PixelRatio != 1.5 {
		t.Errorf("hardware not taken from host: %+v", p)
	}
	if p.Language != "zh-CN" || p.Locale != "zh-CN" {
		t.Errorf("language = %q/%q, want zh-CN", p.Language, p.Locale)
	}
	if len(p.Languages) != 2 || p.Languages[0] != "zh-CN" || p.Languages[1] != "zh" {
		t.Errorf("languages = %v, want [zh-CN zh]", p.Languages)
	}
	if p.Timezone != "Europe/Berlin" {
		t.Errorf("timezone = %q; the host's real zone must win over the language default", p.Timezone)
	}
	// The OS identity comes from the machine, not from a dice roll.
	wantUACH := map[string]string{"windows": "Windows", "darwin": "macOS", "linux": "Linux"}[runtime.GOOS]
	if wantUACH != "" && p.UACHPlatform != wantUACH {
		t.Errorf("UACHPlatform = %q, want the host's %q", p.UACHPlatform, wantUACH)
	}
	if !strings.Contains(p.UserAgent, "Chrome/"+UAVersion(p.BrowserFullVersion)) {
		t.Errorf("UA %q inconsistent with version %q", p.UserAgent, p.BrowserFullVersion)
	}
}

// A browser that withholds a value (deviceMemory is not universal) must still
// produce a complete profile rather than zeros.
func TestForHostFillsGapsWhenTheBrowserWithholdsValues(t *testing.T) {
	withKernelVersion(t, "")
	p := ForHost("host", HostEnv{Language: "en-US"})
	if p.HWConcurrency <= 0 || p.DeviceMemory <= 0 || p.PixelRatio <= 0 {
		t.Errorf("hardware left unset: %+v", p)
	}
	if p.Timezone == "" {
		t.Error("timezone left empty")
	}
	if p.UserAgent == "" || p.UACHPlatform == "" {
		t.Error("identity left empty")
	}
}

func TestDefaultsForPlatform(t *testing.T) {
	withKernelVersion(t, "")
	cases := []struct {
		uach         string
		wantPlatform string
		wantMobile   bool
	}{
		{"Windows", "Win32", false},
		{"macOS", "MacIntel", false},
		{"Linux", "Linux x86_64", false},
		{"Android", "Linux armv8l", true},
	}
	for _, c := range cases {
		b := DefaultsForPlatform(c.uach, "130.0.1.2")
		if b.Platform != c.wantPlatform {
			t.Errorf("%s: Platform = %q, want %q", c.uach, b.Platform, c.wantPlatform)
		}
		if !strings.Contains(b.UserAgent, "Chrome/130.0.0.0") {
			t.Errorf("%s: UA %q must keep the caller's major in reduced form", c.uach, b.UserAgent)
		}
		if b.Mobile != c.wantMobile {
			t.Errorf("%s: Mobile = %v, want %v", c.uach, b.Mobile, c.wantMobile)
		}
		if c.wantMobile && (b.MaxTouchPoints == 0 || b.PixelRatio <= 1) {
			t.Errorf("%s: mobile bundle missing touch/dpr: %+v", c.uach, b)
		}
		if b.WebGLVendor == "" || b.WebGLRenderer == "" || b.PlatformVersion == "" {
			t.Errorf("%s: incomplete bundle: %+v", c.uach, b)
		}
	}

	// Unknown platform name falls back to Windows rather than returning junk.
	if b := DefaultsForPlatform("BeOS", ""); b.Platform != "Win32" {
		t.Errorf("unknown platform fell through to %q, want Win32 fallback", b.Platform)
	}
}

// The country shortcut in the UI fills language, languages and timezone in one
// go. Its list and langToTZ are two halves of the same table: a country whose
// tag has no timezone entry silently leaves the profile on the previous zone,
// which is exactly the language/timezone mismatch detectors look for.
func TestEveryCountryTagResolvesToATimezone(t *testing.T) {
	// Mirrors COUNTRY_OPTS in frontend/dist/app.js. Keep both in sync.
	tags := []string{
		// 亚洲主要国家
		"zh-CN", "ja-JP", "ko-KR", "hi-IN", "id-ID", "en-SG", "ms-MY", "km-KH",
		// 其余地区
		"en-US", "en-GB", "de-DE", "fr-FR", "es-ES", "it-IT", "nl-NL", "pl-PL",
		"ru-RU", "pt-BR", "tr-TR", "ar-SA", "th-TH", "vi-VN", "zh-TW",
	}
	for _, tag := range tags {
		if tz := LangToTimezone(tag); tz == "" {
			t.Errorf("%s has no timezone; picking that country would leave the zone stale", tag)
		}
	}
}

// A timezone that does not exist would be rejected by the kernel and leave the
// profile on the host zone — worse than not spoofing at all, because the UI
// would claim otherwise.
func TestAllMappedTimezonesAreLoadable(t *testing.T) {
	for tag, tz := range langToTZ {
		if _, err := time.LoadLocation(tz); err != nil {
			t.Errorf("%s -> %q is not a loadable IANA zone: %v", tag, tz, err)
		}
	}
}

func TestRandomNeverPicksAndroidByItself(t *testing.T) {
	withKernelVersion(t, "")
	for range 300 {
		if p := Random("t"); p.UACHPlatform == "Android" {
			t.Fatal("picked Android, which no kernel can present")
		}
	}
}

// An unhinted profile claims the OS the browser really runs on. Anything else
// pairs one OS's claims with another OS's fonts and rendering.
func TestRandomDefaultsToHostOS(t *testing.T) {
	withKernelVersion(t, "")
	want := map[string]string{"windows": "Windows", "macos": "macOS", "linux": "Linux"}[hostOSFamily()]
	for range 50 {
		if p := Random("t"); p.UACHPlatform != want {
			t.Fatalf("Random picked %q on a %q host", p.UACHPlatform, want)
		}
		if p := RandomWithHints("t", "", "en-US"); p.UACHPlatform != want {
			t.Fatalf("RandomWithHints(\"\") picked %q on a %q host", p.UACHPlatform, want)
		}
	}
	// An explicit choice is still honoured.
	if p := RandomWithHints("t", "linux", ""); p.UACHPlatform != "Linux" {
		t.Fatalf("explicit linux hint gave %q", p.UACHPlatform)
	}
}
