//go:build windows

package migrate

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// dpapiUnprotect unwraps a DPAPI blob using the *current* Windows user's
// credentials. Works only on the machine+account that produced the blob — which
// is exactly why a migrated profile can't read its own cookies without help.
func dpapiUnprotect(in []byte) ([]byte, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("empty DPAPI blob")
	}
	inBlob := windows.DataBlob{Size: uint32(len(in)), Data: &in[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, 0, &out); err != nil {
		return nil, fmt.Errorf("CryptUnprotectData: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	// Copy before LocalFree; the returned slice aliases OS-owned memory.
	res := make([]byte, out.Size)
	copy(res, unsafe.Slice(out.Data, out.Size))
	return res, nil
}

// dpapiProtect wraps data for the current Windows user. Used on import to
// re-seal the profile's master key so the local Chromium can read it.
func dpapiProtect(in []byte) ([]byte, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("empty payload")
	}
	inBlob := windows.DataBlob{Size: uint32(len(in)), Data: &in[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&inBlob, nil, nil, 0, nil, 0, &out); err != nil {
		return nil, fmt.Errorf("CryptProtectData: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	res := make([]byte, out.Size)
	copy(res, unsafe.Slice(out.Data, out.Size))
	return res, nil
}
