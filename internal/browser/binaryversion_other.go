//go:build !windows

package browser

// binaryVersion is Windows-only; elsewhere version.txt is the only source.
func binaryVersion(string) string { return "" }
