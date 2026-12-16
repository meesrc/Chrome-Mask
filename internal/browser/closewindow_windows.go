package browser

import (
	"syscall"
	"unsafe"
)

const (
	wmClose   = 0x0010
	wmCommand = 0x0111
	// IDC_EXIT in Chromium's chrome_command_ids.h: the "Exit" menu item.
	idcExit = 34031
)

var (
	procEnumWindows     = user32.NewProc("EnumWindows")
	procGetWindowPID    = user32.NewProc("GetWindowThreadProcessId")
	procGetClassName    = user32.NewProc("GetClassNameW")
	procGetWindow       = user32.NewProc("GetWindow")
	procIsWindowVisible = user32.NewProc("IsWindowVisible")
	procPostMessage     = user32.NewProc("PostMessageW")

	// One callback for the life of the process: Windows callbacks are never
	// freed and their number is capped, so making one per call would run out.
	enumBrowserWindows = syscall.NewCallback(func(hwnd, lparam uintptr) uintptr {
		q := (*windowQuery)(*(*unsafe.Pointer)(unsafe.Pointer(&lparam)))
		var pid uint32
		procGetWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != q.pid {
			return 1
		}
		if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 {
			return 1
		}
		if owner, _, _ := procGetWindow.Call(hwnd, 4 /* GW_OWNER */); owner != 0 {
			return 1 // a bubble or dialog
		}
		var name [64]uint16
		procGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
		if syscall.UTF16ToString(name[:]) == "Chrome_WidgetWin_1" {
			q.found = append(q.found, hwnd)
		}
		return 1
	})
)

type windowQuery struct {
	pid   uint32
	found []uintptr
}

func browserWindows(pid int) []uintptr {
	q := &windowQuery{pid: uint32(pid)}
	procEnumWindows.Call(enumBrowserWindows, uintptr(unsafe.Pointer(q)))
	return q.found
}

// requestExit asks the browser to quit the way its own Exit menu item does,
// which writes cookies to disk and records every window for session restore.
// It reports whether there was a window to ask. Messages are posted, not sent,
// so a hung browser cannot hang us.
func requestExit(pid int) bool {
	w := browserWindows(pid)
	if len(w) == 0 {
		return false
	}
	ok, _, _ := procPostMessage.Call(w[0], wmCommand, idcExit, 0)
	return ok != 0
}

// requestClose closes the windows one by one. Only a fallback for a kernel that
// ignored requestExit: Chromium then remembers just the last window's tabs.
func requestClose(pid int) {
	for _, h := range browserWindows(pid) {
		procPostMessage.Call(h, wmClose, 0, 0)
	}
}
