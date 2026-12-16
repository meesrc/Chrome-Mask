//go:build windows

package browser

import "syscall"

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
)

// hostScreenSize returns the primary display's resolution in pixels, or (0,0)
// when it cannot be determined. Used only to size a profile's first window;
// callers must handle the zero case.
func hostScreenSize() (int, int) {
	const smCxScreen, smCyScreen = 0, 1
	w, _, _ := procGetSystemMetrics.Call(smCxScreen)
	h, _, _ := procGetSystemMetrics.Call(smCyScreen)
	return int(w), int(h)
}
