package fingerprint

import (
	"fmt"
	"math/rand"
	"runtime"
	"strings"

	"github.com/ghostmask/ghostmask/internal/model"
	"github.com/google/uuid"
)

type browserSpec struct {
	majorVersion    string
	fullVersion     string
	osFamily        string // "windows" / "macos" / "linux"
	uaTemplate      string // %s = fullVersion
	platform        string // navigator.platform
	uachPlatform    string // UA-CH "Sec-CH-UA-Platform"
	platformVersion string
	architecture    string
	bitness         string
}

var browsers = []browserSpec{
	{
		majorVersion: "122", fullVersion: "122.0.6261.128",
		osFamily:   "windows",
		uaTemplate: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36",
		platform:   "Win32", uachPlatform: "Windows",
		platformVersion: "15.0.0", architecture: "x86", bitness: "64",
	},
	{
		majorVersion: "121", fullVersion: "121.0.6167.185",
		osFamily:   "windows",
		uaTemplate: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36",
		platform:   "Win32", uachPlatform: "Windows",
		platformVersion: "10.0.0", architecture: "x86", bitness: "64",
	},
	{
		majorVersion: "122", fullVersion: "122.0.6261.112",
		osFamily:   "macos",
		uaTemplate: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36",
		platform:   "MacIntel", uachPlatform: "macOS",
		// arm: the default macOS identity is Apple Silicon, which is both the
		// common machine today and what the kernel reports for macos profiles.
		// "MacIntel" and the UA's "Intel Mac OS X" token stay — real Chrome
		// reports those on Apple Silicon too, so this trio is the true one.
		platformVersion: "13.6.3", architecture: "arm", bitness: "64",
	},
	{
		majorVersion: "122", fullVersion: "122.0.6261.112",
		osFamily:   "linux",
		uaTemplate: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36",
		platform:   "Linux x86_64", uachPlatform: "Linux",
		platformVersion: "6.5.0", architecture: "x86", bitness: "64",
	},
	{
		majorVersion: "122", fullVersion: "122.0.6261.105",
		osFamily:   "android",
		uaTemplate: "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Mobile Safari/537.36",
		platform:   "Linux armv8l", uachPlatform: "Android",
		platformVersion: "14.0.0", architecture: "arm", bitness: "64",
	},
}

var webglByOS = map[string][]struct{ vendor, renderer string }{
	"windows": {
		{"Google Inc. (NVIDIA)", "ANGLE (NVIDIA, NVIDIA GeForce GTX 1060 Direct3D11 vs_5_0 ps_5_0, D3D11)"},
		{"Google Inc. (Intel)", "ANGLE (Intel, Intel(R) UHD Graphics 630 Direct3D11 vs_5_0 ps_5_0, D3D11)"},
		{"Google Inc. (AMD)", "ANGLE (AMD, AMD Radeon RX 580 Direct3D11 vs_5_0 ps_5_0, D3D11)"},
	},
	"macos": {
		{"Google Inc. (Apple)", "ANGLE (Apple, ANGLE Metal Renderer: Apple M1, Unspecified Version)"},
		{"Google Inc. (Intel Inc.)", "ANGLE (Intel Inc., Intel(R) Iris(TM) Plus Graphics 655, OpenGL 4.1)"},
	},
	"linux": {
		{"Mesa/X.org", "Mesa Intel(R) UHD Graphics 630 (CFL GT2)"},
		{"Google Inc. (NVIDIA Corporation)", "ANGLE (NVIDIA Corporation, NVIDIA GeForce GTX 1060/PCIe/SSE2, OpenGL 4.5.0)"},
	},
	"android": {
		{"Google Inc. (ARM)", "ANGLE (ARM, Mali-G715 MC11, OpenGL ES 3.2)"},
		{"Google Inc. (Qualcomm)", "ANGLE (Qualcomm, Adreno (TM) 740, OpenGL ES 3.2 V@676)"},
	},
}

var hwCores = []int{4, 8, 12, 16}
var memSizes = []int{4, 8, 16, 32}
var timezones = []string{"America/New_York", "Europe/London", "Asia/Shanghai", "Asia/Tokyo", "Europe/Berlin"}

// LangToTimezone maps a BCP-47 language tag to a plausible regional timezone.
// Used so a profile with langHint="zh-CN" gets Asia/Shanghai, etc.
var langToTZ = map[string]string{
	// 与前端 COUNTRY_OPTS 一一对应。缺一条就会出现「选了国家但时区没填上」——
	// profile 停在上一个时区，正是检测方最爱找的语言/时区错配。两边必须同改。
	"zh-CN": "Asia/Shanghai",
	"ja-JP": "Asia/Tokyo",
	"ko-KR": "Asia/Seoul",
	"hi-IN": "Asia/Kolkata",
	"id-ID": "Asia/Jakarta",
	"en-SG": "Asia/Singapore",
	"ms-MY": "Asia/Kuala_Lumpur",
	"km-KH": "Asia/Phnom_Penh",
	"en-US": "America/New_York",
	"en-GB": "Europe/London",
	"de-DE": "Europe/Berlin",
	"fr-FR": "Europe/Paris",
	"es-ES": "Europe/Madrid",
	"it-IT": "Europe/Rome",
	"nl-NL": "Europe/Amsterdam",
	"pl-PL": "Europe/Warsaw",
	"ru-RU": "Europe/Moscow",
	"pt-BR": "America/Sao_Paulo",
	"tr-TR": "Europe/Istanbul",
	"ar-SA": "Asia/Riyadh",
	"th-TH": "Asia/Bangkok",
	"vi-VN": "Asia/Ho_Chi_Minh",
	"zh-TW": "Asia/Taipei",
}

func LangToTimezone(lang string) string { return langToTZ[lang] }

var uachToFamily = map[string]string{
	"Windows": "windows",
	"macOS":   "macos",
	"Linux":   "linux",
	"Android": "android",
}

// PlatformBundle is the set of OS-dependent fields that must stay in sync.
// Used by the UI to cascade when the user switches UA-CH Platform.
type PlatformBundle struct {
	Platform        string  `json:"platform"` // navigator.platform
	UserAgent       string  `json:"userAgent"`
	PlatformVersion string  `json:"platformVersion"`
	Architecture    string  `json:"architecture"`
	Bitness         string  `json:"bitness"`
	WebGLVendor     string  `json:"webglVendor"`
	WebGLRenderer   string  `json:"webglRenderer"`
	Mobile          bool    `json:"mobile"`
	MaxTouchPoints  int     `json:"maxTouchPoints"`
	PixelRatio      float64 `json:"pixelRatio"`
}

// DefaultsForPlatform returns a consistent OS-specific bundle for the given
// UA-CH Platform name ("Windows" / "macOS" / "Linux"). browserFullVersion is
// preserved if present (so switching platform doesn't change Chrome version).
func DefaultsForPlatform(uachPlatform, browserFullVersion string) PlatformBundle {
	fam := uachToFamily[uachPlatform]
	if fam == "" {
		fam = "windows"
	}
	var spec browserSpec
	// prefer exact fullVersion match in this family, else first of family
	for _, b := range browsers {
		if b.osFamily == fam && b.fullVersion == browserFullVersion {
			spec = b
			break
		}
	}
	if spec.osFamily == "" {
		for _, b := range browsers {
			if b.osFamily == fam {
				spec = b
				break
			}
		}
	}
	if spec.osFamily == "" {
		return PlatformBundle{}
	}
	if _, full := KernelVersion(); full != "" {
		spec.fullVersion = full
	}
	useVer := browserFullVersion
	if useVer == "" {
		useVer = spec.fullVersion
	}
	gl := webglByOS[fam][0]
	mobile := fam == "android"
	touch := 0
	dpr := 1.0
	if mobile {
		touch = 5
		dpr = 2.75
	}
	return PlatformBundle{
		Platform:        spec.platform,
		UserAgent:       fmt.Sprintf(spec.uaTemplate, UAVersion(useVer)),
		PlatformVersion: spec.platformVersion,
		Architecture:    spec.architecture,
		Bitness:         spec.bitness,
		WebGLVendor:     gl.vendor,
		WebGLRenderer:   gl.renderer,
		Mobile:          mobile,
		MaxTouchPoints:  touch,
		PixelRatio:      dpr,
	}
}

var locales = map[string][2]string{
	"America/New_York": {"en-US", "en"},
	"Europe/London":    {"en-GB", "en"},
	"Asia/Shanghai":    {"zh-CN", "zh"},
	"Asia/Tokyo":       {"ja-JP", "ja"},
	"Europe/Berlin":    {"de-DE", "de"},
}

func Random(name string) *model.Profile               { return RandomWithHints(name, "", "") }
func RandomWithOS(name, osHint string) *model.Profile { return RandomWithHints(name, osHint, "") }

// RandomWithHints biases by OS family and optionally overrides language/locale.
// An empty osHint means THIS machine's OS, not any OS: fonts, text rendering
// and GPU strings all come from the host, so a Windows machine claiming macOS
// contradicts itself in ways checks do notice (verified against a real managed
// challenge). Claiming another OS is still possible, but only by asking for it.
// langHint is a BCP-47 tag like "zh-CN" — when provided, it replaces the
// randomly-picked language so the profile speaks the user's actual language by
// default. Timezone stays random (real users often have mismatched lang/tz).
func RandomWithHints(name, osHint, langHint string) *model.Profile {
	if osHint == "" {
		osHint = hostOSFamily()
	}
	p := randomCore(name, osHint)
	if langHint != "" {
		p.Language = langHint
		p.Locale = langHint
		if idx := strings.Index(langHint, "-"); idx > 0 {
			p.Languages = []string{langHint, langHint[:idx]}
		} else {
			p.Languages = []string{langHint}
		}
		if tz := LangToTimezone(langHint); tz != "" {
			p.Timezone = tz
		}
	}
	return p
}

// HostEnv carries what only the renderer can observe about the machine —
// screen size, core count, language, timezone. The Go side supplies the rest
// (OS identity, kernel version), so neither half has to guess.
type HostEnv struct {
	ScreenW       int     `json:"screenW"`
	ScreenH       int     `json:"screenH"`
	HWConcurrency int     `json:"hwConcurrency"`
	DeviceMemory  int     `json:"deviceMemory"`
	PixelRatio    float64 `json:"pixelRatio"`
	Language      string  `json:"language"`
	Timezone      string  `json:"timezone"`
}

// ForHost builds a profile that mirrors the machine it runs on instead of
// inventing one.
//
// This is the create page's starting point: a fingerprint matching the real
// host is the conservative default, because every value is mutually consistent
// by construction — the timezone belongs to the language, the screen size is one
// that actually exists, the core count is real. A randomised profile only beats
// it when the point is to look like a *different* machine, which is what the
// 随机指纹 button is for.
//
// Anything the caller leaves at zero falls back to the random generator's pick,
// so a browser that withholds a value (deviceMemory is not universal) still
// yields a complete profile.
func ForHost(name string, env HostEnv) *model.Profile {
	// Start from a random profile for this OS so every field has a plausible
	// value, then overwrite what the host actually told us.
	p := randomCore(name, hostOSFamily())

	// env.ScreenW/H are deliberately NOT applied: profiles default to the
	// custom window mode (ScreenW/H = 0 — first launch maximized, size
	// remembered by Chromium afterwards). A maximized window on the host's
	// real screen is already the most host-consistent shape; pinning
	// --window-size to the full screen size would make window.outer* equal
	// screen.*, which a normal maximized browser never shows (taskbar).
	if env.HWConcurrency > 0 {
		p.HWConcurrency = env.HWConcurrency
	}
	if env.DeviceMemory > 0 {
		p.DeviceMemory = env.DeviceMemory
	}
	if env.PixelRatio > 0 {
		p.PixelRatio = env.PixelRatio
	}
	if env.Language != "" {
		p.Language = env.Language
		p.Locale = env.Language
		if idx := strings.Index(env.Language, "-"); idx > 0 {
			p.Languages = []string{env.Language, env.Language[:idx]}
		} else {
			p.Languages = []string{env.Language}
		}
	}
	// The host's real timezone, not the one derived from its language: those
	// legitimately differ (a zh-CN user in Berlin), and the true pairing is the
	// consistent one here.
	if env.Timezone != "" {
		p.Timezone = env.Timezone
	}
	return p
}

// hostOSFamily maps the running OS onto the generator's browser table.
func hostOSFamily() string {
	switch runtime.GOOS {
	case "windows":
		return "windows"
	case "darwin":
		return "macos"
	case "linux":
		return "linux"
	}
	return "windows"
}

func randomCore(name, osHint string) *model.Profile {
	// Without a (known) hint: any system the kernels can really present, which
	// leaves out Android.
	var pool, desktop []browserSpec
	for _, b := range browsers {
		if b.osFamily == osHint {
			pool = append(pool, b)
		}
		if b.osFamily != "android" {
			desktop = append(desktop, b)
		}
	}
	if len(pool) == 0 {
		pool = desktop
	}
	b := pool[rand.Intn(len(pool))]
	if major, full := KernelVersion(); full != "" {
		b.majorVersion = major
		b.fullVersion = full
	}
	tz := timezones[rand.Intn(len(timezones))]
	loc := locales[tz]
	gl := webglByOS[b.osFamily][rand.Intn(len(webglByOS[b.osFamily]))]

	return &model.Profile{
		ID:        uuid.NewString(),
		Name:      name,
		UserAgent: fmt.Sprintf(b.uaTemplate, UAVersion(b.fullVersion)),
		Platform:  b.platform,
		Language:  loc[0],
		Languages: []string{loc[0], loc[1]},
		Timezone:  tz,
		Locale:    loc[0],
		// 0×0 means "custom window": no --window-size is passed, the first
		// visible launch opens at 6/7 of the host screen (centered), and
		// Chromium itself remembers the bounds the user drags to (Preferences'
		// window_placement). Since the kernel cannot spoof screen.* anyway, a
		// pinned size buys no stealth — a normal window on the real screen is
		// the most plausible shape.
		ScreenW: 0,
		ScreenH: 0,

		HWConcurrency: hwCores[rand.Intn(len(hwCores))],
		DeviceMemory:  memSizes[rand.Intn(len(memSizes))],
		// Display-only: the kernel derives the real WebGL strings from the
		// --fingerprint seed plus the platform. These are our best guess at
		// what it will report, shown so the UI isn't blank.
		WebGLVendor:   gl.vendor,
		WebGLRenderer: gl.renderer,
		// No start page by default: a fingerprint-test site used to open on
		// every launch, which is noise for normal use (and announces what the
		// profile is for). Empty means the window opens blank.
		StartURL: "",
		// Reopen last session's tabs unless the user turns it off.
		RestoreTabs: true,

		BrowserVersion:     b.majorVersion,
		BrowserFullVersion: b.fullVersion,
		UACHPlatform:       b.uachPlatform,
		PlatformVersion:    b.platformVersion,
		Architecture:       b.architecture,
		Bitness:            b.bitness,
		Mobile:             b.osFamily == "android",

		Vendor:           "Google Inc.",
		MaxTouchPoints:   ternInt(b.osFamily == "android", 5, 0),
		PixelRatio:       ternFloat(b.osFamily == "android", 2.75, 1.0),
		ColorDepth:       24,
		DoNotTrack:       "",
		PdfViewerEnabled: true,
		// Keep WebRTC present but pinned to the public interface. Disabling it
		// outright is itself a signal — real browsers have WebRTC — while
		// leaving it at Chromium's default would leak the local IP past the
		// proxy via ICE candidates.
		// disable, not proxy. Chromium never proxies UDP, so "proxy" lets WebRTC
		// reach STUN directly and expose the host's real public IP — the whole
		// point of configuring a proxy is defeated. "disable" turns off
		// non-proxied UDP; WebRTC then falls back to TCP, which does go through
		// the proxy, so it keeps working and the peer sees the proxy address.
		WebRTCMode: "disable",
		// GPU spoofing off by default: the spoofed strings only swap the WebGL
		// vendor/renderer text while every measurable capability still comes
		// from the real driver, so the safe default is to report the host
		// renderer honestly. "enable" hands the decision to the launch-time
		// probe (spoof on real GPUs, stay honest on software rendering).
		GPUMode: "disable",
	}
}

func ternInt(cond bool, a, b int) int {
	if cond {
		return a
	}
	return b
}

func ternFloat(cond bool, a, b float64) float64 {
	if cond {
		return a
	}
	return b
}
