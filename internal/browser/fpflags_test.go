package browser

import (
	"slices"
	"strings"
	"testing"

	"github.com/ghostmask/ghostmask/internal/model"
)

func flagValue(args []string, name string) (string, bool) {
	for _, a := range args {
		if strings.HasPrefix(a, name+"=") {
			return strings.TrimPrefix(a, name+"="), true
		}
		if a == name {
			return "", true
		}
	}
	return "", false
}

func sampleProfile() *model.Profile {
	return &model.Profile{
		ID:                 "profile-abc",
		UACHPlatform:       "Windows",
		PlatformVersion:    "15.0.0",
		BrowserVersion:     "148",
		BrowserFullVersion: "148.0.7778.215",
		HWConcurrency:      8,
		Timezone:           "Asia/Shanghai",
		Language:           "zh-CN",
		Languages:          []string{"zh-CN", "zh"},
		ScreenW:            1920,
		ScreenH:            1080,
	}
}

func TestBuildFingerprintFlagsCoreIdentity(t *testing.T) {
	plan := buildFingerprintFlags(sampleProfile(), 148, Caps{}, true)

	want := map[string]string{
		"--fingerprint-platform":             "windows",
		"--fingerprint-platform-version":     "15.0.0",
		"--fingerprint-brand":                "Chrome",
		"--fingerprint-brand-version":        "148.0.7778.215",
		"--fingerprint-hardware-concurrency": "8",
		"--timezone":                         "Asia/Shanghai",
		"--lang":                             "zh-CN",
		"--accept-lang":                      "zh-CN,zh",
		"--window-size":                      "1920,1080",
	}
	for flag, expected := range want {
		got, ok := flagValue(plan.Args, flag)
		if !ok {
			t.Errorf("missing flag %s", flag)
			continue
		}
		if got != expected {
			t.Errorf("%s = %q, want %q", flag, got, expected)
		}
	}

	// The UA string must NOT be forced: the kernel derives UA and Sec-CH-UA
	// together, and overriding only the string desyncs them.
	if _, ok := flagValue(plan.Args, "--user-agent"); ok {
		t.Error("--user-agent must not be passed; the kernel owns UA/UA-CH coherence")
	}
}

// ScreenW/H == 0 is the custom window mode: no --window-size, so Chromium
// restores the bounds the user last dragged the window to. The maximize flag
// for the very first launch lives in the launcher (windowModeArgs), not here.
func TestNoWindowSizeInCustomWindowMode(t *testing.T) {
	p := sampleProfile()
	p.ScreenW, p.ScreenH = 0, 0
	if _, ok := flagValue(buildFingerprintFlags(p, 148, Caps{}, true).Args, "--window-size"); ok {
		t.Fatal("--window-size must be absent when the profile pins no resolution")
	}
}

// screenW/H mean two different things depending on the kernel, and getting it
// backwards is silent: upstream registers --fingerprint-screen-* and reads them
// nowhere, so emitting them there would spoof nothing AND drop the window
// sizing that was the only thing making window.outer* consistent.
func TestScreenFlagsFollowKernelCapability(t *testing.T) {
	p := sampleProfile() // 1920x1080

	stock := buildFingerprintFlags(p, 148, Caps{}, true).Args
	if v, ok := flagValue(stock, "--window-size"); !ok || v != "1920,1080" {
		t.Errorf("without the capability the resolution must size the window, got %q (present=%v)", v, ok)
	}
	if _, ok := flagValue(stock, "--fingerprint-screen-width"); ok {
		t.Error("upstream reads --fingerprint-screen-width nowhere; emitting it is a lie")
	}

	patched := buildFingerprintFlags(p, 144, Caps{ScreenSpoofing: true}, true).Args
	w, okW := flagValue(patched, "--fingerprint-screen-width")
	h, okH := flagValue(patched, "--fingerprint-screen-height")
	if !okW || !okH || w != "1920" || h != "1080" {
		t.Errorf("patched kernel must spoof screen.*, got %q x %q", w, h)
	}
	if _, ok := flagValue(patched, "--window-size"); ok {
		t.Error("window sizing belongs to windowModeArgs once screen.* is spoofed")
	}
}

// The kernel derives BOTH client hints from --fingerprint-brand-version: it
// truncates to the major for Sec-CH-UA and uses the whole string for
// Sec-CH-UA-Full-Version-List. Passing only the major made navigator
// .userAgentData.getHighEntropyValues() report uaFullVersion "148", a shape no
// real Chrome produces. Verified against a live 148 kernel.
func TestBrandVersionIsTheFullVersion(t *testing.T) {
	v, ok := flagValue(buildFingerprintFlags(sampleProfile(), 148, Caps{}, true).Args, "--fingerprint-brand-version")
	if !ok {
		t.Fatal("--fingerprint-brand-version missing")
	}
	if v != "148.0.7778.215" {
		t.Fatalf("brand-version = %q, want the full four-part version", v)
	}
	if strings.Count(v, ".") != 3 {
		t.Fatalf("brand-version %q is not four-part; real Chrome always reports four", v)
	}
}

// A profile stored before BrowserFullVersion existed still has to launch, and
// the major alone is better than emitting no version at all.
func TestBrandVersionFallsBackToMajor(t *testing.T) {
	p := sampleProfile()
	p.BrowserFullVersion = ""

	v, ok := flagValue(buildFingerprintFlags(p, 148, Caps{}, true).Args, "--fingerprint-brand-version")
	if !ok || v != "148" {
		t.Fatalf("brand-version = %q (present=%v), want fallback to major %q", v, ok, "148")
	}
}

func TestSeedIsStableAndPositive(t *testing.T) {
	a := buildFingerprintFlags(sampleProfile(), 148, Caps{}, true)
	b := buildFingerprintFlags(sampleProfile(), 148, Caps{}, true)

	seedA, _ := flagValue(a.Args, "--fingerprint")
	seedB, _ := flagValue(b.Args, "--fingerprint")
	if seedA == "" || seedA != seedB {
		t.Fatalf("seed unstable across builds: %q vs %q", seedA, seedB)
	}
	if strings.HasPrefix(seedA, "-") {
		t.Errorf("seed %q is negative; --fingerprint expects a positive int32", seedA)
	}

	other := sampleProfile()
	other.ID = "profile-xyz"
	seedOther, _ := flagValue(buildFingerprintFlags(other, 148, Caps{}, true).Args, "--fingerprint")
	if seedOther == seedA {
		t.Error("different profile IDs produced the same seed")
	}
}

func TestDisableSpoofingIsVersionGated(t *testing.T) {
	p := sampleProfile()
	p.SpoofingOff = []string{"canvas", "GPU", "bogus", "canvas"}

	modern := buildFingerprintFlags(p, 148, Caps{}, true)
	got, ok := flagValue(modern.Args, "--disable-spoofing")
	if !ok {
		t.Fatal("expected --disable-spoofing on kernel 148")
	}
	if got != "canvas,gpu" {
		t.Errorf("--disable-spoofing = %q, want %q (normalized, de-duped, invalid dropped)", got, "canvas,gpu")
	}

	legacy := buildFingerprintFlags(p, 132, Caps{}, true)
	if _, ok := flagValue(legacy.Args, "--disable-spoofing"); ok {
		t.Error("--disable-spoofing must be dropped on kernels below 144")
	}
	if len(legacy.Notes) == 0 {
		t.Error("dropping a flag must be recorded in Notes, not done silently")
	}
}

func TestUnsupportedPlatformIsNotedNotEmitted(t *testing.T) {
	p := sampleProfile()
	p.UACHPlatform = "Android"

	plan := buildFingerprintFlags(p, 148, Caps{}, true)
	if _, ok := flagValue(plan.Args, "--fingerprint-platform"); ok {
		t.Error("Android must not be emitted as a desktop kernel platform")
	}
	if len(plan.Notes) == 0 {
		t.Error("unsupported platform must surface a note")
	}
}

// deviceMemory is settable only on our own kernel; upstream hard-codes 8 and
// ignores the switch, so sending it there would put the UI and the browser out
// of sync with no way to tell.
func TestDeviceMemoryNeedsCapability(t *testing.T) {
	p := sampleProfile()
	p.DeviceMemory = 16

	stock := buildFingerprintFlags(p, 151, Caps{}, true).Args
	if _, ok := flagValue(stock, "--fingerprint-device-memory"); ok {
		t.Error("--fingerprint-device-memory must not be sent to a kernel that cannot read it")
	}

	patched := buildFingerprintFlags(p, 151, Caps{DeviceMemory: true}, true)
	v, ok := flagValue(patched.Args, "--fingerprint-device-memory")
	if !ok || v != "16" {
		t.Fatalf("device-memory = %q (present=%v), want 16", v, ok)
	}
}

// Only powers of two in [2,32] exist in a real Chrome. Anything else is a
// signal in itself, so it is dropped with a note instead of passed through.
func TestDeviceMemoryRejectsImpossibleValues(t *testing.T) {
	for _, bad := range []int{1, 6, 12, 64} {
		p := sampleProfile()
		p.DeviceMemory = bad
		plan := buildFingerprintFlags(p, 151, Caps{DeviceMemory: true}, true)
		if _, ok := flagValue(plan.Args, "--fingerprint-device-memory"); ok {
			t.Errorf("deviceMemory=%d was sent; no real Chrome reports it", bad)
		}
		if len(plan.Notes) == 0 {
			t.Errorf("deviceMemory=%d dropped without a note", bad)
		}
	}
	for _, good := range []int{2, 4, 8, 16, 32} {
		p := sampleProfile()
		p.DeviceMemory = good
		if _, ok := flagValue(buildFingerprintFlags(p, 151, Caps{DeviceMemory: true}, true).Args,
			"--fingerprint-device-memory"); !ok {
			t.Errorf("deviceMemory=%d should be accepted", good)
		}
	}
}

// The kernel only swaps the WebGL vendor/renderer strings; every capability
// still comes from the real driver. Measured on a GPU-less VMware host, a
// profile claiming "NVIDIA GeForce RTX 4080" reported 19 capability parameters
// byte-identical to Microsoft Basic Render Driver — which is what detectors
// compare. So on a software-rendered host the strings are left alone.
func TestGPUSpoofingOffWhenHostIsSoftwareRendered(t *testing.T) {
	p := sampleProfile()
	p.GPUMode = "enable" // the probe only decides once the profile opts in

	accel := buildFingerprintFlags(p, 151, Caps{}, true)
	if _, ok := flagValue(accel.Args, "--disable-spoofing"); ok {
		t.Error("GPU spoofing must stay on when the host is hardware accelerated")
	}

	soft := buildFingerprintFlags(p, 151, Caps{}, false)
	v, ok := flagValue(soft.Args, "--disable-spoofing")
	if !ok || !strings.Contains(v, "gpu") {
		t.Fatalf("--disable-spoofing = %q (present=%v), want it to contain gpu", v, ok)
	}
	if len(soft.Notes) == 0 {
		t.Error("the automatic decision must be explained in the log")
	}
}

// An explicit choice in profiles.json must not be duplicated or overridden.
func TestGPUAutoDisableMergesWithExplicitSurfaces(t *testing.T) {
	p := sampleProfile()
	p.GPUMode = "enable"
	p.SpoofingOff = []string{"canvas", "gpu"}

	got, _ := flagValue(buildFingerprintFlags(p, 151, Caps{}, false).Args, "--disable-spoofing")
	if got != "canvas,gpu" {
		t.Errorf("--disable-spoofing = %q, want canvas,gpu with no duplicate", got)
	}

	p2 := sampleProfile()
	p2.GPUMode = "enable"
	p2.SpoofingOff = []string{"canvas"}
	got2, _ := flagValue(buildFingerprintFlags(p2, 151, Caps{}, false).Args, "--disable-spoofing")
	if got2 != "canvas,gpu" {
		t.Errorf("--disable-spoofing = %q, want gpu appended to the explicit list", got2)
	}
}

// gpuMode "disable" — and the zero value profiles from older builds carry, and
// any unrecognised value — forces GPU spoofing off no matter what the host
// looks like. Only an explicit "enable" hands the decision to the probe.
func TestGPUModeDefaultsToNoSpoofing(t *testing.T) {
	for _, mode := range []string{"", "disable", "nonsense"} {
		p := sampleProfile()
		p.GPUMode = mode
		plan := buildFingerprintFlags(p, 151, Caps{}, true) // even on a real GPU
		v, ok := flagValue(plan.Args, "--disable-spoofing")
		if !ok || !strings.Contains(v, "gpu") {
			t.Errorf("gpuMode %q: --disable-spoofing = %q (present=%v), want gpu forced off",
				mode, v, ok)
		}
		if len(plan.Notes) == 0 {
			t.Errorf("gpuMode %q: forcing the surface off must be noted in the log", mode)
		}
	}

	p := sampleProfile()
	p.GPUMode = "enable"
	if _, ok := flagValue(buildFingerprintFlags(p, 151, Caps{}, true).Args, "--disable-spoofing"); ok {
		t.Error("gpuMode enable on an accelerated host must keep GPU spoofing on")
	}
}

func TestSoftwareRendererDetection(t *testing.T) {
	for _, s := range []string{
		"ANGLE (Microsoft, Microsoft Basic Render Driver (0x0000008C) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		"ANGLE (Google, Vulkan 1.3.0 (SwiftShader Device))",
		"llvmpipe (LLVM 15.0.7, 256 bits)",
		"none", "",
	} {
		if isAcceleratedRenderer(s) {
			t.Errorf("%q should be treated as software rendered", s)
		}
	}
	for _, s := range []string{
		"ANGLE (NVIDIA, NVIDIA GeForce RTX 4060 Ti (0x00002805) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		"ANGLE (Intel, Intel(R) UHD Graphics 630 Direct3D11 vs_5_0 ps_5_0, D3D11)",
		"ANGLE (AMD, AMD Radeon RX 6800 XT Direct3D11 vs_5_0 ps_5_0, D3D11)",
	} {
		if !isAcceleratedRenderer(s) {
			t.Errorf("%q should be treated as hardware accelerated", s)
		}
	}
}

// --proxy-server routes TCP only, and the credential bridge is an HTTP proxy,
// so WebRTC's STUN traffic leaves over UDP straight from the host. "proxy" mode
// does not stop that — it only hides local interfaces. Silence here would mean
// a user who configured a proxy still leaks their real IP with no indication.
func TestWebRTCNeverLeaksByDefault(t *testing.T) {
	// Every mode except the explicit "direct" must emit the only policy that
	// does not leak. Unrecognised values included: a typo in profiles.json, or
	// a value written by an older build, must fail safe rather than silently
	// expose the host IP.
	for _, mode := range []string{"", "disable", "proxy", "nonsense"} {
		p := sampleProfile()
		p.WebRTCMode = mode
		args := buildFingerprintFlags(p, 151, Caps{}, true).Args
		v, ok := flagValue(args, "--webrtc-ip-handling-policy")
		if !ok || v != "disable_non_proxied_udp" {
			t.Errorf("mode %q: policy = %q (present=%v), want disable_non_proxied_udp",
				mode, v, ok)
		}
		if !slices.Contains(args, "--disable-non-proxied-udp") {
			t.Errorf("mode %q: --disable-non-proxied-udp missing", mode)
		}
	}

	// "direct" is the deliberate opt-out: Chromium's own default, no flags.
	p := sampleProfile()
	p.WebRTCMode = "direct"
	args := buildFingerprintFlags(p, 151, Caps{}, true).Args
	if _, ok := flagValue(args, "--webrtc-ip-handling-policy"); ok {
		t.Error("direct mode must not pin a policy")
	}
}

// Choosing "direct" while a proxy is configured is the one combination that
// still exposes the real IP. Silence there would mean a user who configured a
// proxy leaks with no indication anywhere.
func TestDirectWebRTCWithProxyIsFlagged(t *testing.T) {
	p := sampleProfile()
	p.Proxy = "socks5://user:pass@1.2.3.4:1080"
	p.WebRTCMode = "direct"
	found := false
	for _, n := range buildFingerprintFlags(p, 151, Caps{}, true).Notes {
		if strings.Contains(n, "WebRTC") {
			found = true
		}
	}
	if !found {
		t.Error("proxy + direct WebRTC should be flagged as a leak")
	}

	// proxy mode with a proxy is the correct pairing — no warning.
	p2 := sampleProfile()
	p2.Proxy = "socks5://user:pass@1.2.3.4:1080"
	p2.WebRTCMode = "proxy"
	for _, n := range buildFingerprintFlags(p2, 151, Caps{}, true).Notes {
		if strings.Contains(n, "WebRTC") {
			t.Errorf("proxy mode must not be flagged, got %q", n)
		}
	}
}

// --accept-lang drives navigator.language; --lang drives ICU's default locale,
// which Intl.DateTimeFormat().resolvedOptions().locale reports. Measured with
// --lang=ja-JP --accept-lang=zh-CN,zh the browser said navigator.language=zh-CN
// but Intl locale=ja. A profile hand-edited into that state must not be able to
// ship the contradiction, so the web-visible value wins.
func TestUILanguageFollowsTheWebVisibleOne(t *testing.T) {
	p := sampleProfile()
	p.Language = "ja-JP"
	p.Languages = []string{"zh-CN", "zh"}

	plan := buildFingerprintFlags(p, 151, Caps{}, true)
	lang, _ := flagValue(plan.Args, "--lang")
	accept, _ := flagValue(plan.Args, "--accept-lang")
	if lang != "zh-CN" {
		t.Errorf("--lang = %q, want zh-CN so Intl matches navigator.language", lang)
	}
	if accept != "zh-CN,zh" {
		t.Errorf("--accept-lang = %q, want zh-CN,zh", accept)
	}
	if len(plan.Notes) == 0 {
		t.Error("the override must be explained in the log")
	}
}

func TestUILanguageUsedWhenLanguagesEmpty(t *testing.T) {
	p := sampleProfile()
	p.Language = "de-DE"
	p.Languages = nil
	args := buildFingerprintFlags(p, 151, Caps{}, true).Args
	if v, _ := flagValue(args, "--lang"); v != "de-DE" {
		t.Errorf("--lang = %q, want de-DE", v)
	}
}
