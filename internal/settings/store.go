// Package settings holds app-level preferences that aren't tied to a profile.
//
// Scope note on the access password: it gates the UI at startup, nothing more.
// profiles.json, the proxy list and every profile's cookies stay exactly as
// readable on disk as they were — anyone with access to the folder can read them
// without the password, or delete settings.json to clear it. It is a shoulder-
// surfing deterrent, not encryption, and the UI says so.
package settings

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"

	"github.com/ghostmask/ghostmask/internal/fsutil"
	"github.com/ghostmask/ghostmask/internal/secretstore"
)

const (
	kdfIterations = 600_000 // OWASP 2023 guidance for PBKDF2-HMAC-SHA256
	saltLen       = 16
	keyLen        = 32
)

var ErrWrongPassword = errors.New("access password is wrong")

// Settings is the on-disk shape. The password is never stored, only a salted
// PBKDF2 hash of it.
type Settings struct {
	PasswordEnabled bool   `json:"passwordEnabled"`
	PasswordHash    string `json:"passwordHash,omitempty"` // base64
	PasswordSalt    string `json:"passwordSalt,omitempty"` // base64
	PasswordIters   int    `json:"passwordIters,omitempty"`

	// LogEnabled turns chrome-mask.log on. Off by default — and the zero value
	// is false, so an existing settings.json stays off without migration.
	LogEnabled bool `json:"logEnabled"`

	// LockWindowSize keeps the manager window at a fixed size — no drag-resize,
	// no maximise button. A pointer, not a bool: the default is ON, so "absent
	// from settings.json" (every existing install) has to be distinguishable
	// from "the user unchecked it".
	LockWindowSize *bool `json:"lockWindowSize,omitempty"`

	// KernelPath selects which browser build to launch: a directory or the
	// executable itself. Empty — the default — means the managed download in
	// fp-chromium/. Explicit rather than auto-detected, so a self-built kernel
	// left on disk cannot silently change which browser every profile runs.
	KernelPath string `json:"kernelPath,omitempty"`
}

type Store struct {
	mu   sync.Mutex
	path string
	data Settings
}

// NewStore loads settings from path, treating a missing file as defaults.
func NewStore(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, err
	}
	b = fsutil.TrimBOM(b)
	if len(b) > 0 {
		if err := json.Unmarshal(b, &s.data); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.path, b, 0644)
}

// PasswordEnabled reports whether the UI should ask for a password at startup.
// It also requires a hash to actually be present, so a half-written settings
// file can't lock the user out of their own app.
func (s *Store) PasswordEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.PasswordEnabled && s.data.PasswordHash != "" && s.data.PasswordSalt != ""
}

func derive(password string, salt []byte, iters int) ([]byte, error) {
	if iters <= 0 {
		iters = kdfIterations
	}
	return pbkdf2.Key(sha256.New, password, salt, iters, keyLen)
}

// SetPassword enables the lock with a new password. When one is already set,
// current must match it — otherwise anyone who walks up to an unlocked app
// could silently change the password.
func (s *Store) SetPassword(current, next string) error {
	if next == "" {
		return errors.New("password must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.data.PasswordEnabled && s.data.PasswordHash != "" {
		if err := s.verifyLocked(current); err != nil {
			return err
		}
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	key, err := derive(next, salt, kdfIterations)
	if err != nil {
		return err
	}
	s.data.PasswordEnabled = true
	s.data.PasswordSalt = base64.StdEncoding.EncodeToString(salt)
	s.data.PasswordHash = base64.StdEncoding.EncodeToString(key)
	s.data.PasswordIters = kdfIterations
	return s.save()
}

// DisablePassword turns the lock off, requiring the current password so it
// can't be switched off by someone who didn't know it.
func (s *Store) DisablePassword(current string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.data.PasswordEnabled {
		return nil
	}
	if err := s.verifyLocked(current); err != nil {
		return err
	}
	// Clear the password fields only. Wiping the whole struct would silently
	// reset unrelated preferences — turning the log off as a side effect of
	// removing the password is not something the user asked for.
	s.data = Settings{
		LogEnabled:     s.data.LogEnabled,
		KernelPath:     s.data.KernelPath,
		LockWindowSize: s.data.LockWindowSize,
	}
	return s.save()
}

// LogEnabled reports whether the app should write chrome-mask.log.
func (s *Store) LogEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.LogEnabled
}

// SetLogEnabled persists the log preference. Independent of the password: the
// settings file itself is not encrypted, so this works locked or unlocked.
func (s *Store) SetLogEnabled(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.LogEnabled == on {
		return nil
	}
	s.data.LogEnabled = on
	return s.save()
}

// LockWindowSize reports whether the manager window is size-locked. Unset
// means locked: that is the default, and it must not flip when an older
// settings.json without the key is loaded.
func (s *Store) LockWindowSize() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.LockWindowSize == nil || *s.data.LockWindowSize
}

// SetLockWindowSize persists the window lock. Ungated like the log switch —
// settings.json is not the encrypted file, so this works locked or unlocked.
func (s *Store) SetLockWindowSize(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.LockWindowSize != nil && *s.data.LockWindowSize == on {
		return nil
	}
	v := on
	s.data.LockWindowSize = &v
	return s.save()
}

// KernelPath returns the selected kernel, or "" for the managed install.
func (s *Store) KernelPath() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.KernelPath
}

// SetKernelPath persists the kernel choice. Ungated like the log switch:
// settings.json is not the encrypted file and holds no profile data.
func (s *Store) SetKernelPath(p string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p = strings.TrimSpace(p)
	if s.data.KernelPath == p {
		return nil
	}
	s.data.KernelPath = p
	return s.save()
}

// Verify checks a password attempt.
func (s *Store) Verify(password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.verifyLocked(password)
}

// DataKey derives the key used to encrypt profiles.json / proxies.json.
//
// It is derived from the password and the stored salt — deliberately NOT from
// anything machine-specific — so copying chrome-mask-data to another device and
// typing the same password reproduces the same key and the files open there. A
// separate info string keeps this key distinct from the verifier hash, so the
// value stored in settings.json is not itself the decryption key.
func (s *Store) DataKey(password string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.verifyLocked(password); err != nil {
		return nil, err
	}
	if s.data.PasswordSalt == "" {
		return nil, errors.New("no password is set")
	}
	salt, err := base64.StdEncoding.DecodeString(s.data.PasswordSalt)
	if err != nil {
		return nil, err
	}
	iters := s.data.PasswordIters
	if iters <= 0 {
		iters = kdfIterations
	}
	return secretstore.DeriveKey(password, append([]byte("chrome-mask-data-key:"), salt...), iters)
}

func (s *Store) verifyLocked(password string) error {
	if s.data.PasswordHash == "" || s.data.PasswordSalt == "" {
		return nil // nothing set: everything matches
	}
	salt, err := base64.StdEncoding.DecodeString(s.data.PasswordSalt)
	if err != nil {
		return ErrWrongPassword
	}
	want, err := base64.StdEncoding.DecodeString(s.data.PasswordHash)
	if err != nil {
		return ErrWrongPassword
	}
	got, err := derive(password, salt, s.data.PasswordIters)
	if err != nil {
		return err
	}
	// Constant time: a timing-varying compare leaks how much of the hash matched.
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return ErrWrongPassword
	}
	return nil
}
