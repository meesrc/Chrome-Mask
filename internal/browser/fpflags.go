package browser

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strings"

	"github.com/ghostmask/ghostmask/internal/model"
)

// uachToFPPlatform maps our UA-CH platform names to the values
// --fingerprint-platform accepts. Android is absent on purpose: the managed
// kernel is desktop Chromium, so a mobile platform value is not honoured.
var uachToFPPlatform = map[string]string{
	"Windows": "windows",
	"macOS":   "macos",
	"Linux":   "linux",
}

// validSpoofSurfaces are the values --disable-spoofing accepts (Chrome 144+).
var validSpoofSurfaces = map[string]bool{
	"font": true, "audio": true, "canvas": true, "clientrects": true, "gpu": true,
}

// validDeviceMemory is every value navigator.deviceMemory can hold in a real
// Chrome: ApproximatedDeviceMemory rounds physical RAM to a power of two and
// clamps it to [2,32] on desktop. Reporting 6 or 64 would be a signal on its
// own, so anything outside this set is refused rather than passed through.
var validDeviceMemory = map[int]bool{2: true, 4: true, 8: true, 16: true, 32: true}

// flagPlan is the result of translating a Profile into launch flags. Notes
// records what was dropped or adjusted and why, so a mismatch between the UI
// and the running browser is diagnosable from chrome-mask.log rather than
// silently wrong.
type flagPlan struct {
	Args  []string
	Notes []string
}

// buildFingerprintFlags maps a Profile onto fingerprint-chromium's CLI.
//
// Design notes:
//
//   - We deliberately do NOT pass --user-agent. The kernel derives both the UA
//     string and the Sec-CH-UA client-hint headers from --fingerprint-brand,
//     --fingerprint-brand-version, --fingerprint-platform and
//     --fingerprint-platform-version. Overriding only the UA string would
//     desync it from the headers, which is a trivially detected mismatch.
//
//   - Canvas / WebGL / audio / font / clientrects noise is not configured
//     per-surface. It is all derived from the single --fingerprint seed at the
//     C++ layer. The only control we expose is turning a surface OFF via
//     --disable-spoofing.
//
//   - kernelMajor gates flags that upstream renamed or retired. 0 means the
//     version is unknown, in which case we stay conservative and emit only
//     flags that have been stable across every release.
// hostGPUAccelerated is false when WebGL on this machine falls back to software
// rendering. The GPU strings are then left alone: the kernel only swaps the
// vendor/renderer text while every capability still comes from the real driver,
// so claiming a discrete card on a software renderer is a louder signal than
// reporting the software renderer honestly. See gpuprobe.go. It is only
// consulted when the profile's GPUMode is "enable"; the default ("disable" or
// empty) turns GPU spoofing off unconditionally, so the launcher may skip the
// probe entirely and pass anything here.
func buildFingerprintFlags(p *model.Profile, kernelMajor int, caps Caps, hostGPUAccelerated bool) flagPlan {
	var plan flagPlan
	add := func(format string, a ...any) {
		plan.Args = append(plan.Args, fmt.Sprintf(format, a...))
	}
	note := func(format string, a ...any) {
		plan.Notes = append(plan.Notes, fmt.Sprintf(format, a...))
	}

	// The seed drives every noise-based surface. Deriving it from the profile
	// ID keeps a profile's fingerprint stable across launches without having
	// to persist the seed itself.
	add("--fingerprint=%d", seedFromID(p.ID))

	if plat, ok := uachToFPPlatform[p.UACHPlatform]; ok {
		add("--fingerprint-platform=%s", plat)
	} else if p.UACHPlatform != "" {
		note("platform %q is not supported by the desktop kernel; left at host default", p.UACHPlatform)
	}
	if p.PlatformVersion != "" {
		add("--fingerprint-platform-version=%s", p.PlatformVersion)
	}

	// Brand is always Chrome for now — the generator only produces Chrome
	// identities. The kernel also accepts Edge / Opera / Vivaldi.
	add("--fingerprint-brand=Chrome")
	// Pass the FULL four-part version. The kernel feeds this into both client
	// hints, truncating it to the major itself for Sec-CH-UA while using the
	// whole string for Sec-CH-UA-Full-Version-List. Passing only the major (as
	// an earlier revision did) left uaFullVersion reporting "148" — a shape no
	// real Chrome ever reports, and trivially detected.
	if v := p.BrowserFullVersion; v != "" {
		add("--fingerprint-brand-version=%s", v)
	} else if p.BrowserVersion != "" {
		add("--fingerprint-brand-version=%s", p.BrowserVersion)
	}

	if p.HWConcurrency > 0 {
		add("--fingerprint-hardware-concurrency=%d", p.HWConcurrency)
	}
	// deviceMemory is ours: upstream hard-codes 8 for every profile, which hides
	// the host's real RAM but correlates all profiles on the machine. Our kernel
	// reads this switch. Only powers of two in [2,32] pass — that is the whole
	// set ApproximatedDeviceMemory can produce on desktop, so any other number
	// would be a signal in itself. Out-of-set values are dropped here rather
	// than sent and silently ignored, so the note explains what happened.
	if p.DeviceMemory > 0 {
		if !caps.DeviceMemory {
			note("deviceMemory needs a kernel that reads --fingerprint-device-memory; " +
				"this one hard-codes 8, dropped")
		} else if validDeviceMemory[p.DeviceMemory] {
			add("--fingerprint-device-memory=%d", p.DeviceMemory)
		} else {
			note("deviceMemory=%d is not a value real Chrome reports (2/4/8/16/32), dropped",
				p.DeviceMemory)
		}
	}
	if p.Timezone != "" {
		add("--timezone=%s", p.Timezone)
	}
	// --lang and --accept-lang must agree, and the reason is not obvious:
	// --accept-lang drives navigator.language / navigator.languages / the
	// Accept-Language header, while --lang drives ICU's default locale, which
	// is what Intl.DateTimeFormat().resolvedOptions().locale reports. Measured
	// with --lang=ja-JP --accept-lang=zh-CN,zh: navigator.language said zh-CN
	// but Intl said ja. That self-contradiction is exactly what fingerprint
	// scanners score against, so the web-visible value wins and the UI
	// language follows it.
	uiLang := p.Language
	if len(p.Languages) > 0 && p.Languages[0] != "" {
		if p.Language != "" && p.Languages[0] != p.Language {
			note("language %q disagrees with languages[0] %q; using the latter for "+
				"--lang so Intl and navigator.language cannot contradict each other",
				p.Language, p.Languages[0])
		}
		uiLang = p.Languages[0]
	}
	if uiLang != "" {
		add("--lang=%s", uiLang)
	}
	if al := acceptLanguage(p); al != "" {
		add("--accept-lang=%s", al)
	}
	if p.ScreenW > 0 && p.ScreenH > 0 {
		if caps.ScreenSpoofing {
			// A patched kernel reports these as screen.width/height, so they
			// become a real per-profile fingerprint surface rather than a
			// window size. The window itself is sized by windowModeArgs, which
			// keeps it comfortably inside the claimed screen — a window exactly
			// as large as the screen is not what a real desktop looks like.
			add("--fingerprint-screen-width=%d", p.ScreenW)
			add("--fingerprint-screen-height=%d", p.ScreenH)
		} else {
			// Upstream cannot spoof screen.* — it registers those switches and
			// reads them nowhere. Matching the window to the claimed resolution
			// at least keeps window.outer* consistent with it.
			add("--window-size=%d,%d", p.ScreenW, p.ScreenH)
		}
	}

	plan.Args = append(plan.Args, webRTCFlags(p)...)
	// "direct" with a proxy configured is the one combination that still leaks:
	// WebRTC keeps non-proxied UDP, and Chromium never proxies UDP, so STUN
	// exposes the host's real IP no matter what the upstream proxy is.
	if strings.TrimSpace(p.Proxy) != "" && p.WebRTCMode == "direct" {
		note("proxy is set but WebRTC mode is \"direct\": UDP bypasses the proxy, " +
			"so STUN will expose the host's real IP — use \"proxy\"")
	}

	surfaces := normalizeSpoofingOff(p.SpoofingOff)
	if !slices.Contains(surfaces, "gpu") {
		switch {
		case p.GPUMode != "enable":
			// "disable" — and the zero value, so profiles from older builds land
			// here too — means: never spoof GPU, report the host renderer as a
			// no-GPU machine would. Only an explicit "enable" opts into spoofing.
			surfaces = append(surfaces, "gpu")
			note("gpuMode is not \"enable\"; GPU spoofing off, host renderer reported as-is")
		case !hostGPUAccelerated:
			surfaces = append(surfaces, "gpu")
			note("host WebGL is software-rendered; GPU spoofing disabled " +
				"(a claimed discrete card with software-renderer limits is detectable)")
		}
	}
	if len(surfaces) > 0 {
		if kernelMajor >= 144 {
			add("--disable-spoofing=%s", strings.Join(surfaces, ","))
		} else {
			note("--disable-spoofing needs kernel 144+; kernel reports %d, dropped %s",
				kernelMajor, strings.Join(surfaces, ","))
		}
	}

	return plan
}

// webRTCFlags decides whether WebRTC can reach the network outside the proxy.
//
// Chromium offers four IP-handling policies, and with a proxy configured only
// ONE of them does not leak:
//
//	default                          multiple routes + non-proxied UDP  → leaks
//	default_public_and_private_...   non-proxied UDP                    → leaks
//	default_public_interface_only    non-proxied UDP                    → leaks
//	disable_non_proxied_udp          no non-proxied UDP                 → safe
//
// The first three all keep non-proxied UDP enabled, and Chromium never proxies
// UDP: net/socket/socks5_client_socket.cc implements only the CONNECT command
// (no UDP ASSOCIATE) and services/network/p2p/socket_udp.cc opens a plain
// system socket — the word "proxy" does not appear in it. So WebRTC's STUN
// traffic leaves the host directly and the STUN server sees the real public IP,
// whatever the upstream proxy is.
//
// disable_non_proxied_udp is therefore what "route WebRTC through the proxy"
// actually means. It does not switch WebRTC off: enable_nonproxied_udp=false
// makes it fall back to TCP, and the TCP P2P socket DOES go through the proxy
// (services/network/p2p/socket_tcp.cc uses ProxyResolvingClientSocketFactory).
// The peer then sees the proxy address. Only pure-UDP peer-to-peer scenarios,
// which cannot fall back, stop working.
func webRTCFlags(p *model.Profile) []string {
	switch p.WebRTCMode {
	case "direct":
		// Chromium's own default: full WebRTC, real IP exposed. Only sane when
		// the profile has no proxy at all.
		return nil
	default:
		// "disable", "proxy", and anything unrecognised all land here.
		//
		// disable and proxy are deliberately the same: Chromium has no switch
		// that turns WebRTC off, and disable_non_proxied_udp is the only policy
		// of the four that does not leak once a proxy is configured. Detection
		// sites report this state as "WebRTC disabled" either way, because no
		// UDP candidate is ever gathered. Keeping both names is a UI nicety;
		// giving them different flags would mean inventing a difference that
		// the engine cannot express.
		//
		// Defaulting to this branch also means a profile with a missing or
		// misspelled mode cannot silently leak.
		return []string{
			"--disable-non-proxied-udp",
			"--webrtc-ip-handling-policy=disable_non_proxied_udp",
		}
	}
}

// acceptLanguage builds the Accept-Language header value. Chromium sends a
// quality-weighted list; the kernel handles the weighting, so we only need the
// ordered tags.
func acceptLanguage(p *model.Profile) string {
	if len(p.Languages) > 0 {
		return strings.Join(p.Languages, ",")
	}
	return p.Language
}

// normalizeSpoofingOff filters user input down to values the kernel accepts,
// de-duplicating and preserving order.
func normalizeSpoofingOff(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.ToLower(strings.TrimSpace(s))
		if validSpoofSurfaces[s] && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// seedFromID returns a stable positive int32 derived from the profile ID. The
// kernel takes --fingerprint as a signed 32-bit int, so the sign bit is masked
// off to avoid a negative value being rejected.
func seedFromID(id string) int32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return int32(h.Sum32() & 0x7fffffff)
}
