package model

type Profile struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	UserAgent     string   `json:"userAgent"`
	Platform      string   `json:"platform"`
	Language      string   `json:"language"`
	Languages     []string `json:"languages"`
	Timezone      string   `json:"timezone"`
	Locale        string   `json:"locale"`
	ScreenW       int      `json:"screenW"`
	ScreenH       int      `json:"screenH"`
	HWConcurrency int      `json:"hwConcurrency"`
	DeviceMemory  int      `json:"deviceMemory"`
	// WebGL vendor/renderer are DERIVED, not settable: fingerprint-chromium
	// picks them at the C++ layer from --fingerprint seed + platform. We keep
	// them on the Profile so the UI can show what to expect, but they are not
	// passed to the browser.
	WebGLVendor   string `json:"webglVendor"`
	WebGLRenderer string `json:"webglRenderer"`

	// SpoofingOff lists fingerprint surfaces to leave un-spoofed, mapped to
	// --disable-spoofing. Valid entries: font, audio, canvas, clientrects, gpu.
	// Normally empty; used to diagnose which spoofed surface breaks a site.
	SpoofingOff []string `json:"spoofingOff"`

	Proxy       string `json:"proxy"`
	UserDataDir string `json:"userDataDir"`
	// StartURL is opened on launch. Empty means "open nothing extra" — with
	// RestoreTabs that hands the window to the restored session instead.
	StartURL string `json:"startUrl"`
	// RestoreTabs reopens the tabs that were left open last time, via
	// --restore-last-session. Defaults to true for new profiles; the zero value
	// is false, so profiles created before this field existed keep the old
	// behaviour until the user opts in.
	RestoreTabs bool `json:"restoreTabs"`

	// UA-CH (Sec-CH-UA) — must be consistent with UserAgent
	BrowserVersion     string `json:"browserVersion"`     // "122"
	BrowserFullVersion string `json:"browserFullVersion"` // "122.0.6261.128"
	UACHPlatform       string `json:"uachPlatform"`       // "Windows" / "macOS" / "Linux"
	PlatformVersion    string `json:"platformVersion"`    // "15.0.0" for Win11, "10.15.7" for macOS, etc.
	Architecture       string `json:"architecture"`       // "x86" / "arm"
	Bitness            string `json:"bitness"`            // "64"
	Mobile             bool   `json:"mobile"`

	// Additional fingerprint surface
	Vendor           string  `json:"vendor"`           // navigator.vendor
	MaxTouchPoints   int     `json:"maxTouchPoints"`   // 0 desktop, 5 phone, 10 tablet
	PixelRatio       float64 `json:"pixelRatio"`       // window.devicePixelRatio
	ColorDepth       int     `json:"colorDepth"`       // screen.colorDepth, usually 24
	DoNotTrack       string  `json:"doNotTrack"`       // "" (null) / "1" / "0"
	PdfViewerEnabled bool    `json:"pdfViewerEnabled"` // navigator.pdfViewerEnabled
	WebRTCMode       string  `json:"webrtcMode"`       // "" (default) / "proxy" / "disable"
	// GPUMode controls the GPU spoofing surface. "enable" spoofs the WebGL
	// vendor/renderer strings from the seed when the host has a real GPU (the
	// launch-time probe still forces spoofing off on software-rendered hosts —
	// see gpuprobe.go). "" / "disable" never spoofs: the profile reports the
	// host's true renderer, behaving exactly like a machine with no GPU. The
	// zero value maps to "disable" so the safe-by-consistency choice is also
	// what profiles from older builds get.
	GPUMode string `json:"gpuMode"` // "" / "disable" (default) / "enable"

	// Metadata
	// SortOrder pins the profile's position in the management list. Store.List
	// sorts by it; the UI's drag-and-drop rewrites it via Store.Reorder. Without
	// it the list order is Go map iteration order — reshuffled on every read.
	SortOrder    int      `json:"sortOrder"`
	Tags         []string `json:"tags"`
	LastLaunched int64    `json:"lastLaunched"` // unix seconds, 0 if never launched
	LaunchCount  int      `json:"launchCount"`
	Notes        string   `json:"notes"`

	// Account info (free-record; not used by launcher)
	Username  string `json:"username"`
	Password  string `json:"password"`
	TwoFA     string `json:"twoFa"`
	Group     string `json:"group"` // folder / grouping name

	// LockHash / LockSalt hold the per-profile launch password (PBKDF2, never
	// the password itself). Empty hash = no password. They only gate launching
	// from the app; the profile's data on disk is not encrypted by them. Only
	// App.SetProfilePassword writes them — UpdateProfile keeps the stored pair.
	LockHash string `json:"lockHash,omitempty"`
	LockSalt string `json:"lockSalt,omitempty"`
	// Hidden keeps the profile out of the management list unless its full
	// name is typed into the search box. A UI filter, not a security boundary.
	Hidden bool `json:"hidden,omitempty"`
}
