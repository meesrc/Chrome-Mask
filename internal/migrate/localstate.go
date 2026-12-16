package migrate

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ghostmask/ghostmask/internal/fsutil"
)

// dpapiPrefix marks a Local State key blob as DPAPI-wrapped. Chromium writes
// "DPAPI" + CryptProtectData(rawKey) and base64s the result.
const dpapiPrefix = "DPAPI"

// localStatePath is where Chromium keeps the profile-wide encryption key.
func localStatePath(userDataDir string) string {
	return filepath.Join(userDataDir, "Local State")
}

// readMasterKey returns the profile's raw AES-256 cookie/password key by
// unwrapping os_crypt.encrypted_key from Local State.
//
// This is the one piece of a profile that cannot simply be copied to another
// machine: the blob is sealed by DPAPI against the current Windows account, so
// a copied profile finds a key it cannot open and every v10-encrypted cookie
// and saved password becomes unreadable. Carrying the *raw* key in the bundle
// (passphrase-encrypted) and re-sealing it on the target is what makes logins
// survive the move.
func readMasterKey(userDataDir string) ([]byte, error) {
	b, err := os.ReadFile(localStatePath(userDataDir))
	if err != nil {
		return nil, err
	}
	var ls struct {
		OSCrypt struct {
			EncryptedKey string `json:"encrypted_key"`
		} `json:"os_crypt"`
	}
	if err := json.Unmarshal(b, &ls); err != nil {
		return nil, fmt.Errorf("parse Local State: %w", err)
	}
	if ls.OSCrypt.EncryptedKey == "" {
		// A profile that has never stored anything encrypted has no key yet.
		// Not an error: there is simply nothing to carry over.
		return nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(ls.OSCrypt.EncryptedKey)
	if err != nil {
		return nil, fmt.Errorf("decode encrypted_key: %w", err)
	}
	if len(raw) <= len(dpapiPrefix) || string(raw[:len(dpapiPrefix)]) != dpapiPrefix {
		return nil, fmt.Errorf("encrypted_key is not a DPAPI blob")
	}
	return dpapiUnprotect(raw[len(dpapiPrefix):])
}

// writeMasterKey re-seals rawKey with the local machine's DPAPI and stores it
// back into Local State, preserving every other setting in that file.
func writeMasterKey(userDataDir string, rawKey []byte) error {
	path := localStatePath(userDataDir)
	// Preserve unknown fields: Local State holds far more than os_crypt, and
	// rewriting it from a narrow struct would silently drop the rest.
	var ls map[string]any
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &ls); err != nil {
			return fmt.Errorf("parse Local State: %w", err)
		}
	}
	if ls == nil {
		ls = map[string]any{}
	}

	sealed, err := dpapiProtect(rawKey)
	if err != nil {
		return err
	}
	blob := append([]byte(dpapiPrefix), sealed...)

	osc, _ := ls["os_crypt"].(map[string]any)
	if osc == nil {
		osc = map[string]any{}
	}
	osc["encrypted_key"] = base64.StdEncoding.EncodeToString(blob)
	// A stale app-bound key would take precedence over the one we just wrote
	// and leave the profile unable to decrypt anything.
	delete(osc, "app_bound_encrypted_key")
	ls["os_crypt"] = osc

	out, err := json.Marshal(ls)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, out, 0644)
}
