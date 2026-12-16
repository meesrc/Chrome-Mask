package main

import (
	"errors"
	"syscall"
	"unsafe"
)

// Window size lock, Windows implementation.
//
// Wails v2 only takes DisableResize as a startup option and exposes no runtime
// switch for it, so the settings toggle has to touch the window style itself:
// drop WS_THICKFRAME (the drag-resize border) and WS_MAXIMIZEBOX (double-click
// on the title bar counts as a maximise, so leaving it in would still change the
// size). Deliberately not emulated with WindowSetMinSize == WindowSetMaxSize:
// that keeps the resize cursor and only snaps the window back, and winc scales
// those values by window DPI while the sizes we would read back are physical
// pixels — wrong lock size on any display that isn't at 100%.
// gwlStyle is a var, not a const: GWL_STYLE is -16 and a constant conversion
// to uintptr will not compile.
var gwlStyle = int32(-16)

const (
	wsThickFrame   = 0x00040000
	wsMaximizeBox  = 0x00010000
	swpNoSize      = 0x0001
	swpNoMove      = 0x0002
	swpNoZOrder    = 0x0004
	swpNoActivate  = 0x0010
	swpFrameChange = 0x0020
)

var (
	user32                     = syscall.NewLazyDLL("user32.dll")
	procEnumWindows            = user32.NewProc("EnumWindows")
	procGetWindowThreadProcess = user32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible        = user32.NewProc("IsWindowVisible")
	procGetWindow              = user32.NewProc("GetWindow")
	procGetWindowLongW         = user32.NewProc("GetWindowLongW")
	procSetWindowLongW         = user32.NewProc("SetWindowLongW")
	procSetWindowPos           = user32.NewProc("SetWindowPos")

	kernel32              = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentProcess = kernel32.NewProc("GetCurrentProcessId")
)

// mainWindowHandle finds our own top-level window. Matching on the title would
// be shorter but would also match a second running copy of the app and lock
// that one instead; the owning process id cannot be confused that way.
func mainWindowHandle() (uintptr, error) {
	self, _, _ := procGetCurrentProcess.Call()
	var found uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var pid uint32
		procGetWindowThreadProcess.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if uintptr(pid) != self {
			return 1 // keep enumerating
		}
		if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 {
			return 1
		}
		if owner, _, _ := procGetWindow.Call(hwnd, 4 /* GW_OWNER */); owner != 0 {
			return 1 // a dialog or tooltip, not the main frame
		}
		found = hwnd
		return 0
	})
	procEnumWindows.Call(cb, 0)
	if found == 0 {
		return 0, errors.New("main window not found")
	}
	return found, nil
}

// applyWindowLock turns drag-resizing of the manager window on or off, in
// place. A failure here is reported so the settings page can tell the user to
// restart instead of silently leaving the window resizable.
func applyWindowLock(lock bool) error {
	hwnd, err := mainWindowHandle()
	if err != nil {
		return err
	}
	style, _, _ := procGetWindowLongW.Call(hwnd, uintptr(gwlStyle))
	want := style
	if lock {
		want &^= wsThickFrame | wsMaximizeBox
	} else {
		want |= wsThickFrame | wsMaximizeBox
	}
	if want == style {
		return nil
	}
	procSetWindowLongW.Call(hwnd, uintptr(gwlStyle), want)
	// Without SWP_FRAMECHANGED the non-client area keeps the old frame until
	// something else forces a recalc — the maximise button would stay drawn.
	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0,
		swpNoSize|swpNoMove|swpNoZOrder|swpNoActivate|swpFrameChange)
	return nil
}
