//go:build !windows

package browser

import "syscall"

// Chromium exits cleanly on SIGTERM.
func requestExit(pid int) bool { return syscall.Kill(pid, syscall.SIGTERM) == nil }

func requestClose(int) {}
