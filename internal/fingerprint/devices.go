package fingerprint

import "fmt"

// Device is a realistic preset: when the user picks "Pixel 8" we apply all of
// that device's screen / GPU / DPR / touch etc. in one go.
type Device struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	OSFamily        string  `json:"osFamily"`
	UACHPlatform    string  `json:"uachPlatform"`
	Platform        string  `json:"platform"`
	PlatformVersion string  `json:"platformVersion"`
	Architecture    string  `json:"architecture"`
	Bitness         string  `json:"bitness"`
	UATemplate      string  `json:"-"` // not sent to frontend raw
	ScreenW         int     `json:"screenW"`
	ScreenH         int     `json:"screenH"`
	PixelRatio      float64 `json:"pixelRatio"`
	HWConcurrency   int     `json:"hwConcurrency"`
	DeviceMemory    int     `json:"deviceMemory"`
	MaxTouchPoints  int     `json:"maxTouchPoints"`
	WebGLVendor     string  `json:"webglVendor"`
	WebGLRenderer   string  `json:"webglRenderer"`
	Mobile          bool    `json:"mobile"`
}

const (
	uaWin       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36"
	uaWinArm    = "Mozilla/5.0 (Windows NT 10.0; ARM64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36"
	uaMac       = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36"
	uaLinux     = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36"
	uaPixel     = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Mobile Safari/537.36"
	uaPixel9Pro = "Mozilla/5.0 (Linux; Android 15; Pixel 9 Pro) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Mobile Safari/537.36"
	uaS24       = "Mozilla/5.0 (Linux; Android 14; SM-S921B) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Mobile Safari/537.36"
	uaS25Ultra  = "Mozilla/5.0 (Linux; Android 15; SM-S938B) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Mobile Safari/537.36"
	uaOnePlus12 = "Mozilla/5.0 (Linux; Android 14; CPH2573) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Mobile Safari/537.36"
	uaXiaomi14  = "Mozilla/5.0 (Linux; Android 14; 23127PN0CG) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Mobile Safari/537.36"
	uaTabletAndroid = "Mozilla/5.0 (Linux; Android 14; SM-X910) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36"
)

var devices = []Device{
	// ---------- Windows ----------
	{ID: "win-office", Name: "Windows Office Laptop (Intel UHD)",
		OSFamily: "windows", UACHPlatform: "Windows", Platform: "Win32",
		PlatformVersion: "15.0.0", Architecture: "x86", Bitness: "64", UATemplate: uaWin,
		ScreenW: 1920, ScreenH: 1080, PixelRatio: 1, HWConcurrency: 8, DeviceMemory: 16, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (Intel)", WebGLRenderer: "ANGLE (Intel, Intel(R) UHD Graphics 630 Direct3D11 vs_5_0 ps_5_0, D3D11)"},
	{ID: "win-gaming", Name: "Windows Gaming PC (NVIDIA RTX 4070)",
		OSFamily: "windows", UACHPlatform: "Windows", Platform: "Win32",
		PlatformVersion: "15.0.0", Architecture: "x86", Bitness: "64", UATemplate: uaWin,
		ScreenW: 2560, ScreenH: 1440, PixelRatio: 1, HWConcurrency: 16, DeviceMemory: 32, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (NVIDIA)", WebGLRenderer: "ANGLE (NVIDIA, NVIDIA GeForce RTX 4070 Direct3D11 vs_5_0 ps_5_0, D3D11)"},
	{ID: "win-alienware-4k", Name: "Alienware 4K (RTX 4090)",
		OSFamily: "windows", UACHPlatform: "Windows", Platform: "Win32",
		PlatformVersion: "15.0.0", Architecture: "x86", Bitness: "64", UATemplate: uaWin,
		ScreenW: 3840, ScreenH: 2160, PixelRatio: 1.5, HWConcurrency: 24, DeviceMemory: 64, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (NVIDIA)", WebGLRenderer: "ANGLE (NVIDIA, NVIDIA GeForce RTX 4090 Direct3D11 vs_5_0 ps_5_0, D3D11)"},
	{ID: "win-laptop-hidpi", Name: "Windows HiDPI Laptop (AMD)",
		OSFamily: "windows", UACHPlatform: "Windows", Platform: "Win32",
		PlatformVersion: "15.0.0", Architecture: "x86", Bitness: "64", UATemplate: uaWin,
		ScreenW: 1536, ScreenH: 864, PixelRatio: 1.5, HWConcurrency: 12, DeviceMemory: 16, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (AMD)", WebGLRenderer: "ANGLE (AMD, AMD Radeon RX 680M Direct3D11 vs_5_0 ps_5_0, D3D11)"},
	{ID: "win-thinkpad-t14", Name: "ThinkPad T14 (Core Ultra 7)",
		OSFamily: "windows", UACHPlatform: "Windows", Platform: "Win32",
		PlatformVersion: "15.0.0", Architecture: "x86", Bitness: "64", UATemplate: uaWin,
		ScreenW: 1920, ScreenH: 1200, PixelRatio: 1, HWConcurrency: 14, DeviceMemory: 32, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (Intel)", WebGLRenderer: "ANGLE (Intel, Intel(R) Graphics Direct3D11 vs_5_0 ps_5_0, D3D11)"},
	{ID: "win-surface-laptop-7", Name: "Surface Laptop 7 (Snapdragon X Elite, ARM64)",
		OSFamily: "windows", UACHPlatform: "Windows", Platform: "Win32",
		PlatformVersion: "15.0.0", Architecture: "arm", Bitness: "64", UATemplate: uaWinArm,
		ScreenW: 1440, ScreenH: 960, PixelRatio: 2, HWConcurrency: 12, DeviceMemory: 16, MaxTouchPoints: 10,
		WebGLVendor: "Google Inc. (Qualcomm)", WebGLRenderer: "ANGLE (Qualcomm, Adreno(TM) X1-85 GPU Direct3D11 vs_5_0 ps_5_0, D3D11)"},
	{ID: "win-budget", Name: "Windows Ultrabook (Intel Iris Xe)",
		OSFamily: "windows", UACHPlatform: "Windows", Platform: "Win32",
		PlatformVersion: "10.0.0", Architecture: "x86", Bitness: "64", UATemplate: uaWin,
		ScreenW: 1366, ScreenH: 768, PixelRatio: 1, HWConcurrency: 4, DeviceMemory: 8, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (Intel)", WebGLRenderer: "ANGLE (Intel, Intel(R) Iris(R) Xe Graphics Direct3D11 vs_5_0 ps_5_0, D3D11)"},

	// ---------- macOS ----------
	//
	// Apple Silicon machines report Architecture "arm", which is also what the
	// kernel emits for --fingerprint-platform=macos regardless of what we store.
	//
	// Platform "MacIntel" and the "Intel Mac OS X 10_15_7" UA token stay as they
	// are on purpose — real Chrome reports both on Apple Silicon too (they are
	// frozen for compatibility). Seeing "arm" next to them is the genuine
	// combination, NOT a contradiction to be tidied up.
	{ID: "mac-air-m2", Name: "MacBook Air M2 13\"",
		OSFamily: "macos", UACHPlatform: "macOS", Platform: "MacIntel",
		PlatformVersion: "14.4.1", Architecture: "arm", Bitness: "64", UATemplate: uaMac,
		ScreenW: 1470, ScreenH: 956, PixelRatio: 2, HWConcurrency: 8, DeviceMemory: 8, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (Apple)", WebGLRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M2, Unspecified Version)"},
	{ID: "mac-air-m3", Name: "MacBook Air M3 13\"",
		OSFamily: "macos", UACHPlatform: "macOS", Platform: "MacIntel",
		PlatformVersion: "15.2.0", Architecture: "arm", Bitness: "64", UATemplate: uaMac,
		ScreenW: 1470, ScreenH: 956, PixelRatio: 2, HWConcurrency: 8, DeviceMemory: 16, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (Apple)", WebGLRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M3, Unspecified Version)"},
	{ID: "mac-pro-m3", Name: "MacBook Pro M3 Pro 14\"",
		OSFamily: "macos", UACHPlatform: "macOS", Platform: "MacIntel",
		PlatformVersion: "14.4.1", Architecture: "arm", Bitness: "64", UATemplate: uaMac,
		ScreenW: 1512, ScreenH: 982, PixelRatio: 2, HWConcurrency: 11, DeviceMemory: 18, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (Apple)", WebGLRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M3 Pro, Unspecified Version)"},
	{ID: "mac-pro-m4-max", Name: "MacBook Pro M4 Max 16\"",
		OSFamily: "macos", UACHPlatform: "macOS", Platform: "MacIntel",
		PlatformVersion: "15.2.0", Architecture: "arm", Bitness: "64", UATemplate: uaMac,
		ScreenW: 1728, ScreenH: 1117, PixelRatio: 2, HWConcurrency: 16, DeviceMemory: 48, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (Apple)", WebGLRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M4 Max, Unspecified Version)"},
	{ID: "mac-studio-m2-ultra", Name: "Mac Studio M2 Ultra + Studio Display",
		OSFamily: "macos", UACHPlatform: "macOS", Platform: "MacIntel",
		PlatformVersion: "15.2.0", Architecture: "arm", Bitness: "64", UATemplate: uaMac,
		ScreenW: 2560, ScreenH: 1440, PixelRatio: 2, HWConcurrency: 24, DeviceMemory: 64, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (Apple)", WebGLRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M2 Ultra, Unspecified Version)"},
	{ID: "mac-mini-m4", Name: "Mac mini M4 (4K display)",
		OSFamily: "macos", UACHPlatform: "macOS", Platform: "MacIntel",
		PlatformVersion: "15.2.0", Architecture: "arm", Bitness: "64", UATemplate: uaMac,
		ScreenW: 2560, ScreenH: 1440, PixelRatio: 2, HWConcurrency: 10, DeviceMemory: 16, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (Apple)", WebGLRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M4, Unspecified Version)"},
	// The one genuinely Intel Mac in the catalog, so x86 is the honest value.
	// Note the kernel reports "arm" for every macOS profile regardless — this
	// preset cannot be represented faithfully until upstream restores an
	// architecture flag. Architecture is derived/not emitted, so the mismatch
	// costs nothing at launch; it would matter if that flag ever comes back.
	{ID: "mac-intel-imac", Name: "iMac 27\" (Intel)",
		OSFamily: "macos", UACHPlatform: "macOS", Platform: "MacIntel",
		PlatformVersion: "13.6.3", Architecture: "x86", Bitness: "64", UATemplate: uaMac,
		ScreenW: 2560, ScreenH: 1440, PixelRatio: 2, HWConcurrency: 12, DeviceMemory: 32, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (Intel Inc.)", WebGLRenderer: "ANGLE (Intel Inc., Intel(R) Iris(TM) Plus Graphics 655, OpenGL 4.1)"},

	// ---------- Linux ----------
	{ID: "linux-desktop", Name: "Linux Desktop (Mesa Intel)",
		OSFamily: "linux", UACHPlatform: "Linux", Platform: "Linux x86_64",
		PlatformVersion: "6.8.0", Architecture: "x86", Bitness: "64", UATemplate: uaLinux,
		ScreenW: 1920, ScreenH: 1080, PixelRatio: 1, HWConcurrency: 8, DeviceMemory: 16, MaxTouchPoints: 0,
		WebGLVendor: "Mesa/X.org", WebGLRenderer: "Mesa Intel(R) UHD Graphics 630 (CFL GT2)"},
	{ID: "linux-workstation", Name: "Linux Workstation (NVIDIA RTX 3060)",
		OSFamily: "linux", UACHPlatform: "Linux", Platform: "Linux x86_64",
		PlatformVersion: "6.8.0", Architecture: "x86", Bitness: "64", UATemplate: uaLinux,
		ScreenW: 2560, ScreenH: 1440, PixelRatio: 1, HWConcurrency: 16, DeviceMemory: 32, MaxTouchPoints: 0,
		WebGLVendor: "Google Inc. (NVIDIA Corporation)", WebGLRenderer: "ANGLE (NVIDIA Corporation, NVIDIA GeForce RTX 3060/PCIe/SSE2, OpenGL 4.6.0)"},
	{ID: "linux-framework-13", Name: "Framework 13 (Ryzen 7 7840U)",
		OSFamily: "linux", UACHPlatform: "Linux", Platform: "Linux x86_64",
		PlatformVersion: "6.8.0", Architecture: "x86", Bitness: "64", UATemplate: uaLinux,
		ScreenW: 2256, ScreenH: 1504, PixelRatio: 2, HWConcurrency: 16, DeviceMemory: 32, MaxTouchPoints: 0,
		WebGLVendor: "Mesa", WebGLRenderer: "AMD Radeon 780M (radeonsi, gfx1103_r1, LLVM 17.0.6, DRM 3.54, 6.8.0)"},
	{ID: "linux-steamdeck", Name: "Steam Deck OLED (SteamOS)",
		OSFamily: "linux", UACHPlatform: "Linux", Platform: "Linux x86_64",
		PlatformVersion: "6.5.0", Architecture: "x86", Bitness: "64", UATemplate: uaLinux,
		ScreenW: 1280, ScreenH: 800, PixelRatio: 1, HWConcurrency: 8, DeviceMemory: 16, MaxTouchPoints: 10,
		WebGLVendor: "Mesa", WebGLRenderer: "AMD Custom GPU 0405 (radeonsi, vangogh, LLVM 17.0.6, DRM 3.54, 6.5.0-valve)"},
	{ID: "linux-ubuntu-xps", Name: "Dell XPS 13 (Ubuntu)",
		OSFamily: "linux", UACHPlatform: "Linux", Platform: "Linux x86_64",
		PlatformVersion: "6.8.0", Architecture: "x86", Bitness: "64", UATemplate: uaLinux,
		ScreenW: 1920, ScreenH: 1200, PixelRatio: 1.5, HWConcurrency: 12, DeviceMemory: 16, MaxTouchPoints: 0,
		WebGLVendor: "Mesa/X.org", WebGLRenderer: "Mesa Intel(R) Graphics (RPL-P)"},

	// ---------- Android 手机 ----------
	{ID: "pixel-8", Name: "Pixel 8",
		OSFamily: "android", UACHPlatform: "Android", Platform: "Linux armv8l",
		PlatformVersion: "14.0.0", Architecture: "arm", Bitness: "64", UATemplate: uaPixel,
		ScreenW: 412, ScreenH: 915, PixelRatio: 2.625, HWConcurrency: 9, DeviceMemory: 8, MaxTouchPoints: 5, Mobile: true,
		WebGLVendor: "Google Inc. (ARM)", WebGLRenderer: "ANGLE (ARM, Mali-G715 MC11, OpenGL ES 3.2)"},
	{ID: "pixel-8-pro", Name: "Pixel 8 Pro",
		OSFamily: "android", UACHPlatform: "Android", Platform: "Linux armv8l",
		PlatformVersion: "14.0.0", Architecture: "arm", Bitness: "64", UATemplate: uaPixel,
		ScreenW: 448, ScreenH: 998, PixelRatio: 3, HWConcurrency: 9, DeviceMemory: 12, MaxTouchPoints: 5, Mobile: true,
		WebGLVendor: "Google Inc. (ARM)", WebGLRenderer: "ANGLE (ARM, Mali-G715 MC11, OpenGL ES 3.2)"},
	{ID: "pixel-9-pro", Name: "Pixel 9 Pro",
		OSFamily: "android", UACHPlatform: "Android", Platform: "Linux armv8l",
		PlatformVersion: "15.0.0", Architecture: "arm", Bitness: "64", UATemplate: uaPixel9Pro,
		ScreenW: 448, ScreenH: 998, PixelRatio: 3, HWConcurrency: 8, DeviceMemory: 16, MaxTouchPoints: 5, Mobile: true,
		WebGLVendor: "Google Inc. (ARM)", WebGLRenderer: "ANGLE (ARM, Mali-G725 Immortalis MC12, OpenGL ES 3.2)"},
	{ID: "galaxy-s24", Name: "Samsung Galaxy S24",
		OSFamily: "android", UACHPlatform: "Android", Platform: "Linux armv8l",
		PlatformVersion: "14.0.0", Architecture: "arm", Bitness: "64", UATemplate: uaS24,
		ScreenW: 384, ScreenH: 832, PixelRatio: 3, HWConcurrency: 10, DeviceMemory: 8, MaxTouchPoints: 5, Mobile: true,
		WebGLVendor: "Google Inc. (Qualcomm)", WebGLRenderer: "ANGLE (Qualcomm, Adreno (TM) 750, OpenGL ES 3.2 V@676)"},
	{ID: "galaxy-s25-ultra", Name: "Samsung Galaxy S25 Ultra",
		OSFamily: "android", UACHPlatform: "Android", Platform: "Linux armv8l",
		PlatformVersion: "15.0.0", Architecture: "arm", Bitness: "64", UATemplate: uaS25Ultra,
		ScreenW: 412, ScreenH: 915, PixelRatio: 3.5, HWConcurrency: 8, DeviceMemory: 12, MaxTouchPoints: 10, Mobile: true,
		WebGLVendor: "Google Inc. (Qualcomm)", WebGLRenderer: "ANGLE (Qualcomm, Adreno (TM) 830, OpenGL ES 3.2 V@775)"},
	{ID: "oneplus-12", Name: "OnePlus 12",
		OSFamily: "android", UACHPlatform: "Android", Platform: "Linux armv8l",
		PlatformVersion: "14.0.0", Architecture: "arm", Bitness: "64", UATemplate: uaOnePlus12,
		ScreenW: 412, ScreenH: 919, PixelRatio: 3, HWConcurrency: 8, DeviceMemory: 16, MaxTouchPoints: 10, Mobile: true,
		WebGLVendor: "Google Inc. (Qualcomm)", WebGLRenderer: "ANGLE (Qualcomm, Adreno (TM) 750, OpenGL ES 3.2 V@676)"},
	{ID: "xiaomi-14", Name: "Xiaomi 14",
		OSFamily: "android", UACHPlatform: "Android", Platform: "Linux armv8l",
		PlatformVersion: "14.0.0", Architecture: "arm", Bitness: "64", UATemplate: uaXiaomi14,
		ScreenW: 390, ScreenH: 844, PixelRatio: 3, HWConcurrency: 8, DeviceMemory: 12, MaxTouchPoints: 10, Mobile: true,
		WebGLVendor: "Google Inc. (Qualcomm)", WebGLRenderer: "ANGLE (Qualcomm, Adreno (TM) 750, OpenGL ES 3.2 V@676)"},
	{ID: "redmi-note-13", Name: "Redmi Note 13",
		OSFamily: "android", UACHPlatform: "Android", Platform: "Linux armv8l",
		PlatformVersion: "13.0.0", Architecture: "arm", Bitness: "64", UATemplate: uaPixel,
		ScreenW: 393, ScreenH: 851, PixelRatio: 2.75, HWConcurrency: 8, DeviceMemory: 6, MaxTouchPoints: 5, Mobile: true,
		WebGLVendor: "Google Inc. (Qualcomm)", WebGLRenderer: "ANGLE (Qualcomm, Adreno (TM) 710, OpenGL ES 3.2 V@676)"},

	// ---------- Android 平板 ----------
	{ID: "galaxy-tab-s9-ultra", Name: "Galaxy Tab S9 Ultra",
		OSFamily: "android", UACHPlatform: "Android", Platform: "Linux armv8l",
		PlatformVersion: "14.0.0", Architecture: "arm", Bitness: "64", UATemplate: uaTabletAndroid,
		ScreenW: 1280, ScreenH: 800, PixelRatio: 2, HWConcurrency: 8, DeviceMemory: 12, MaxTouchPoints: 10,
		WebGLVendor: "Google Inc. (Qualcomm)", WebGLRenderer: "ANGLE (Qualcomm, Adreno (TM) 740, OpenGL ES 3.2 V@676)"},
}

// Devices returns the full catalog.
func Devices() []Device { return devices }

// DeviceBundle mirrors Device but with a concrete UserAgent (full version
// substituted in) — what the UI applies to state.preview.
type DeviceBundle struct {
	Device
	UserAgent string `json:"userAgent"`
}

// ApplyDevice looks up a device by ID and returns a bundle with UA rendered
// against the given Chrome full version (preserves user's current version).
func ApplyDevice(id, browserFullVersion string) *DeviceBundle {
	for _, d := range devices {
		if d.ID == id {
			ver := browserFullVersion
			if ver == "" {
				if _, full := KernelVersion(); full != "" {
					ver = full
				} else {
					ver = "122.0.6261.128"
				}
			}
			return &DeviceBundle{Device: d, UserAgent: fmt.Sprintf(d.UATemplate, UAVersion(ver))}
		}
	}
	return nil
}
