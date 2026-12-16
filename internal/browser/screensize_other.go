//go:build !windows

package browser

// hostScreenSize is unavailable off Windows; (0,0) makes windowModeArgs fall
// back to --start-maximized for the first visible launch.
func hostScreenSize() (int, int) { return 0, 0 }
