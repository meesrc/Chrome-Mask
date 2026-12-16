package migrate

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
)

// The bundle carries a profile's raw cookie/password key, so it is exactly as
// sensitive as the logins it protects. When a passphrase is given the key is
// sealed with it and must be repeated at import.
//
// An empty passphrase produces an UNENCRYPTED bundle (Plain below). That is a
// deliberate choice for the case where the app has no access password: the user
// has already declined to lock this machine, and forcing them to invent a
// throwaway secret for every export was friction they did not want. The bundle
// is then only as protected as the file itself — see the note on Plain.
const (
	kdfIterations = 600_000 // OWASP 2023 guidance for PBKDF2-HMAC-SHA256
	saltLen       = 16
	keyLen        = 32
)

// ErrWrongPassphrase is returned when sealed data fails to authenticate, which
// in practice means a mistyped passphrase (or a corrupted bundle).
var ErrWrongPassphrase = errors.New("passphrase is wrong or the bundle is damaged")

// ErrPassphraseRequired is returned when the bundle is encrypted but no
// passphrase was offered. Distinct from ErrWrongPassphrase so the UI can ask
// for one instead of claiming the password was mistyped.
var ErrPassphraseRequired = errors.New("this bundle is encrypted; enter the password used when it was exported")

type sealed struct {
	// Plain is the master key stored as-is, used when the bundle was exported
	// without a passphrase. Anyone holding such a bundle can decrypt the
	// profile's cookies, so it is written only when the user opted out of a
	// passphrase. Mutually exclusive with the fields below.
	Plain []byte `json:"plain,omitempty"`

	Salt       []byte `json:"salt,omitempty"`
	Nonce      []byte `json:"nonce,omitempty"`
	Ciphertext []byte `json:"ciphertext,omitempty"`
	Iterations int    `json:"iterations,omitempty"`
}

// encrypted reports whether opening this entry needs a passphrase.
func (s *sealed) encrypted() bool { return s != nil && len(s.Ciphertext) > 0 }

func sealWithPassphrase(plaintext []byte, passphrase string) (*sealed, error) {
	if passphrase == "" {
		// Store the key as-is. Callers gate this on the user's choice; see the
		// package note above.
		return &sealed{Plain: append([]byte(nil), plaintext...)}, nil
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	dk, err := pbkdf2.Key(sha256.New, passphrase, salt, kdfIterations, keyLen)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(dk)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return &sealed{
		Salt:       salt,
		Nonce:      nonce,
		Ciphertext: gcm.Seal(nil, nonce, plaintext, nil),
		Iterations: kdfIterations,
	}, nil
}

func openWithPassphrase(s *sealed, passphrase string) ([]byte, error) {
	if s == nil {
		return nil, errors.New("nothing to unseal")
	}
	// Unencrypted bundle: the passphrase is irrelevant, including a wrong one.
	// Nothing was ever protected, so refusing here would only be theatre.
	if !s.encrypted() {
		return append([]byte(nil), s.Plain...), nil
	}
	if passphrase == "" {
		return nil, ErrPassphraseRequired
	}
	iter := s.Iterations
	if iter <= 0 {
		iter = kdfIterations
	}
	dk, err := pbkdf2.Key(sha256.New, passphrase, s.Salt, iter, keyLen)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(dk)
	if err != nil {
		return nil, err
	}
	out, err := gcm.Open(nil, s.Nonce, s.Ciphertext, nil)
	if err != nil {
		// GCM authentication failure is indistinguishable from a bad key, and
		// a bad key here almost always means a typo.
		return nil, ErrWrongPassphrase
	}
	return out, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("aes: %w", err)
	}
	return cipher.NewGCM(block)
}
