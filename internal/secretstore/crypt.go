// Package secretstore encrypts the app's own data files at rest with a key
// derived from the user's access password.
//
// Portability is the whole point of deriving the key from the password rather
// than from an OS keystore: Windows DPAPI (what Chromium uses for cookies) seals
// data to one machine account, so a copied folder is unreadable elsewhere. A
// password-derived key travels with the files — copy chrome-mask-data to any
// machine, type the password, and it opens.
//
// Scope: this covers the files this app writes (profiles.json, proxies.json),
// including the account/password/2FA fields stored on a profile. It does NOT
// cover the browser's own user-data — those cookie stores are encrypted by
// Chromium against the local machine, which is what the migration bundle
// (internal/migrate) exists to move.
package secretstore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	envelopeVersion = 1
	KeyLen          = 32
	nonceLen        = 12
)

// ErrCannotDecrypt means the key is wrong or the file was tampered with; AES-GCM
// cannot tell those apart, and in practice it is a wrong password.
var ErrCannotDecrypt = errors.New("cannot decrypt: wrong password or damaged file")

// envelope is the on-disk form of an encrypted file. It is itself JSON so the
// file stays greppable/inspectable, and so plaintext files can be told apart by
// looking for the marker field.
type envelope struct {
	Marker     string `json:"__chromeMaskEncrypted"`
	Version    int    `json:"v"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"data"`
}

const marker = "v1"

// DeriveKey turns a password plus salt into the data key. Callers keep the salt
// with the settings so every install derives the same key from the same
// password.
func DeriveKey(password string, salt []byte, iterations int) ([]byte, error) {
	if iterations <= 0 {
		return nil, errors.New("iterations must be positive")
	}
	return pbkdf2.Key(sha256.New, password, salt, iterations, KeyLen)
}

// IsEncrypted reports whether b looks like an envelope this package wrote. Used
// to decide whether a file needs decrypting, so enabling and disabling the
// password can convert existing files in place.
func IsEncrypted(b []byte) bool {
	var e envelope
	if err := json.Unmarshal(b, &e); err != nil {
		return false
	}
	return e.Marker == marker
}

// Encrypt wraps plaintext in an envelope.
func Encrypt(plaintext, key []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	ct := gcm.Seal(nil, nonce, plaintext, nil)
	return json.MarshalIndent(envelope{
		Marker:     marker,
		Version:    envelopeVersion,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ct),
	}, "", "  ")
}

// Decrypt unwraps an envelope. Data that isn't an envelope is returned as-is:
// that is how a store opened with a key still reads a file written before the
// password was turned on.
func Decrypt(b, key []byte) ([]byte, error) {
	if !IsEncrypted(b) {
		return b, nil
	}
	var e envelope
	if err := json.Unmarshal(b, &e); err != nil {
		return nil, err
	}
	if e.Version > envelopeVersion {
		return nil, fmt.Errorf("encrypted with a newer format (v%d)", e.Version)
	}
	nonce, err := base64.StdEncoding.DecodeString(e.Nonce)
	if err != nil {
		return nil, ErrCannotDecrypt
	}
	ct, err := base64.StdEncoding.DecodeString(e.Ciphertext)
	if err != nil {
		return nil, ErrCannotDecrypt
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	out, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, ErrCannotDecrypt
	}
	return out, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != KeyLen {
		return nil, fmt.Errorf("key must be %d bytes, got %d", KeyLen, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
