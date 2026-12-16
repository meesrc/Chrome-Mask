//go:build !windows

package migrate

import "errors"

// errNoDPAPI keeps the package compiling on non-Windows hosts. Chromium uses a
// different key store there (kwallet/gnome-keyring/Keychain), so portable
// cookie migration would need a separate implementation per platform.
var errNoDPAPI = errors.New("cookie key migration is implemented for Windows only")

func dpapiUnprotect([]byte) ([]byte, error) { return nil, errNoDPAPI }
func dpapiProtect([]byte) ([]byte, error)   { return nil, errNoDPAPI }
