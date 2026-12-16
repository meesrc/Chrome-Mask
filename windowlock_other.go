//go:build !windows

package main

// applyWindowLock is a no-op off Windows: the runtime style switch it performs
// is Win32-specific. The startup DisableResize option still applies everywhere,
// so the setting takes effect on the next launch.
func applyWindowLock(bool) error { return nil }
