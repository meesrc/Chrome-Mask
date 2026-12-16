package fingerprint

import (
	"fmt"
	"strings"
	"testing"
)

// uaFamilyToken maps an OS family to the substring its rendered UA must carry.
var uaFamilyToken = map[string]string{
	"windows": "Windows NT",
	"macos":   "Macintosh",
	"linux":   "X11; Linux",
	"android": "Android",
}

func TestDeviceCatalogInvariants(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range Devices() {
		if d.ID == "" || seen[d.ID] {
			t.Fatalf("device ID empty or duplicated: %q", d.ID)
		}
		seen[d.ID] = true

		if d.Name == "" || d.Platform == "" || d.UACHPlatform == "" || d.PlatformVersion == "" ||
			d.WebGLVendor == "" || d.WebGLRenderer == "" {
			t.Errorf("%s: missing identity fields: %+v", d.ID, d)
		}
		if !strings.Contains(d.UATemplate, "%s") {
			t.Errorf("%s: UATemplate has no version placeholder: %q", d.ID, d.UATemplate)
		}
		if d.ScreenW <= 0 || d.ScreenH <= 0 || d.PixelRatio <= 0 || d.HWConcurrency <= 0 || d.DeviceMemory <= 0 {
			t.Errorf("%s: implausible hardware values: %+v", d.ID, d)
		}

		// UA string must actually describe the claimed OS family.
		ua := fmt.Sprintf(d.UATemplate, "122.0.0.0")
		if token := uaFamilyToken[d.OSFamily]; token == "" || !strings.Contains(ua, token) {
			t.Errorf("%s: UA %q does not match osFamily %q", d.ID, ua, d.OSFamily)
		}
		if d.Mobile {
			if d.OSFamily != "android" {
				t.Errorf("%s: Mobile=true on non-android family %q", d.ID, d.OSFamily)
			}
			if d.MaxTouchPoints == 0 {
				t.Errorf("%s: mobile device with zero MaxTouchPoints", d.ID)
			}
			if !strings.Contains(ua, "Mobile Safari") {
				t.Errorf("%s: mobile device UA lacks Mobile token: %q", d.ID, ua)
			}
		}
	}
}

// Apple Silicon Macs report architecture "arm", and so does the kernel for
// every macos profile. The catalog used to claim x86 for all of them, which put
// the stored value at odds with what the browser actually reports.
//
// The same test pins the two values that must NOT be "fixed" to match: real
// Chrome still reports navigator.platform "MacIntel" and an "Intel Mac OS X"
// UA token on Apple Silicon, because both are frozen for compatibility. arm
// alongside them is the genuine combination.
func TestMacDevicesUseAppleSiliconArchitecture(t *testing.T) {
	var sawArm, sawIntelMac bool
	for _, d := range Devices() {
		if d.OSFamily != "macos" {
			continue
		}
		if d.Platform != "MacIntel" {
			t.Errorf("%s: Platform = %q, want MacIntel — Chrome reports it on Apple Silicon too", d.ID, d.Platform)
		}
		ua := fmt.Sprintf(d.UATemplate, "148.0.0.0")
		if !strings.Contains(ua, "Intel Mac OS X") {
			t.Errorf("%s: UA %q dropped the frozen 'Intel Mac OS X' token", d.ID, ua)
		}
		if d.ID == "mac-intel-imac" {
			sawIntelMac = true
			if d.Architecture != "x86" {
				t.Errorf("%s: the one real Intel Mac must stay x86, got %q", d.ID, d.Architecture)
			}
			continue
		}
		if d.Architecture != "arm" {
			t.Errorf("%s: Apple Silicon device claims %q, want arm", d.ID, d.Architecture)
		}
		sawArm = true
	}
	if !sawArm || !sawIntelMac {
		t.Fatalf("catalog no longer covers both cases (arm=%v intel=%v)", sawArm, sawIntelMac)
	}
}

// Switching a profile to macOS in the UI goes through DefaultsForPlatform, not
// the device catalog, so it needs the same architecture or the cascade quietly
// writes x86 back.
func TestDefaultsForPlatformMacIsArm(t *testing.T) {
	withKernelVersion(t, "")
	b := DefaultsForPlatform("macOS", "")
	if b.Architecture != "arm" {
		t.Errorf("DefaultsForPlatform(macOS).Architecture = %q, want arm", b.Architecture)
	}
	if b.Platform != "MacIntel" {
		t.Errorf("Platform = %q, want MacIntel", b.Platform)
	}
	if !strings.Contains(b.UserAgent, "Intel Mac OS X") {
		t.Errorf("UA %q dropped the frozen 'Intel Mac OS X' token", b.UserAgent)
	}
}

func TestApplyDevicePreservesCallerVersion(t *testing.T) {
	withKernelVersion(t, "")
	b := ApplyDevice("pixel-8", "155.0.1.2")
	if b == nil {
		t.Fatal("known device returned nil")
	}
	// Caller's major survives into the UA; the rest is zeroed the way Chrome's
	// UA reduction does it.
	if !strings.Contains(b.UserAgent, "Chrome/155.0.0.0") || strings.Contains(b.UserAgent, "%s") {
		t.Fatalf("UA not rendered with caller version: %q", b.UserAgent)
	}
	if b.ID != "pixel-8" || !b.Mobile {
		t.Fatalf("wrong device data returned: %+v", b.Device)
	}
}

func TestApplyDeviceFallsBackToKernelThenDefault(t *testing.T) {
	withKernelVersion(t, "150.0.7000.99")
	if b := ApplyDevice("win-office", ""); !strings.Contains(b.UserAgent, "Chrome/150.0.0.0") {
		t.Fatalf("empty version should use kernel version, got %q", b.UserAgent)
	}

	withKernelVersion(t, "")
	if b := ApplyDevice("win-office", ""); !strings.Contains(b.UserAgent, "Chrome/122.0.0.0") {
		t.Fatalf("no kernel installed should use built-in default, got %q", b.UserAgent)
	}
}

func TestApplyDeviceUnknownIDReturnsNil(t *testing.T) {
	if b := ApplyDevice("no-such-device", ""); b != nil {
		t.Fatalf("unknown device should return nil, got %+v", b)
	}
}
