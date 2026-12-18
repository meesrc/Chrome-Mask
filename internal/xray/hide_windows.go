package xray

import (
	"os/exec"
	"syscall"
)

// Xray is a console program; started from a GUI process it would otherwise
// open a console window per browser window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
