// Package settings holds app-level preferences that aren't tied to a profile.
//
// The access password both gates the UI and, through DataKey, encrypts
// profiles.json and proxies.json. settings.json itself is never encrypted, and
// neither is the browser's own user-data.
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
	"github.com/ghostmask/ghostmask/internal/uierr"
)

const (
	kdfIterations = 600_000 // OWASP 2023 guidance for PBKDF2-HMAC-SHA256
	saltLen       = 16
	keyLen        = 32
)

var ErrWrongPassword = uierr.New("wrongPassword")

// Settings is the on-disk shape. The password is never stored, only a salted
// PBKDF2 hash of it.
type Settings struct {
	PasswordEnabled bool   `json:"passwordEnabled"`
	PasswordHash    string `json:"passwordHash,omitempty"` // base64
	PasswordSalt    string `json:"passwordSalt,omitempty"` // base64
	PasswordIters   int    `json:"passwordIters,omitempty"`

	// RekeyPending is set by the write that puts a new password in force and
	// cleared once the data files encrypted for it are in place. Found set at
	// startup, it means the app was interrupted between the two.
	RekeyPending bool `json:"rekeyPending,omitempty"`

	// LogEnabled turns chrome-mask.log on. Off by default — and the zero value
	// is false, so an existing settings.json stays off without migration.
	LogEnabled bool `json:"logEnabled"`

	// LockWindowSize keeps the manager window at a fixed size — no drag-resize,
	// no maximise button. A pointer, not a bool: the default is ON, so "absent
	// from settings.json" (every existing install) has to be distinguishable
	// from "the user unchecked it".
	LockWindowSize *bool `json:"lockWindowSize,omitempty"`

	// KernelPath selects which browser build to launch: a directory or the
	// executable itself. Empty — the default — means the official kernel named by
	// KernelVersion. Explicit rather than auto-detected, so a self-built kernel
	// left on disk cannot silently change which browser every profile runs.
	KernelPath string `json:"kernelPath,omitempty"`

	// KernelVersion is the official kernel the user picked. Empty means never
	// picked, which keeps an existing install on the kernel it already has. Kept
	// while KernelPath overrides it.
	KernelVersion string `json:"kernelVersion,omitempty"`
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

// PasswordChange is a verified but not yet saved change to the access password.
// Splitting it from the save lets the caller re-encrypt the data files first and
// make the save the single step that decides which password is in force.
type PasswordChange struct {
	next Settings
	// Key encrypts the data files under the new password; nil when the change
	// removes the password.
	Key []byte
}

// PreparePassword verifies current and computes the change to next, writing
// nothing. When a password is already set, current must match it — otherwise
// anyone who walks up to an unlocked app could silently change it.
func (s *Store) PreparePassword(current, next string) (*PasswordChange, error) {
	if next == "" {
		return nil, errors.New("password must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.data.PasswordEnabled && s.data.PasswordHash != "" {
		if err := s.verifyLocked(current); err != nil {
			return nil, err
		}
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	hash, err := derive(next, salt, kdfIterations)
	if err != nil {
		return nil, err
	}
	key, err := dataKey(next, salt, kdfIterations)
	if err != nil {
		return nil, err
	}
	return &PasswordChange{Key: key, next: Settings{
		PasswordEnabled: true,
		PasswordSalt:    base64.StdEncoding.EncodeToString(salt),
		PasswordHash:    base64.StdEncoding.EncodeToString(hash),
		PasswordIters:   kdfIterations,
	}}, nil
}

// PrepareDisable is PreparePassword for turning the lock off. It requires the
// current password so the lock can't be removed by someone who didn't know it.
func (s *Store) PrepareDisable(current string) (*PasswordChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.PasswordEnabled {
		if err := s.verifyLocked(current); err != nil {
			return nil, err
		}
	}
	return &PasswordChange{}, nil
}

// CommitPassword saves the change. rekeying records that staged data files are
// waiting to be moved into place; FinishRekey clears it.
func (s *Store) CommitPassword(c *PasswordChange, rekeying bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Replace the password fields only: wiping the whole struct would silently
	// reset unrelated preferences.
	prev := s.data
	s.data.PasswordEnabled = c.next.PasswordEnabled
	s.data.PasswordSalt = c.next.PasswordSalt
	s.data.PasswordHash = c.next.PasswordHash
	s.data.PasswordIters = c.next.PasswordIters
	s.data.RekeyPending = rekeying
	if err := s.save(); err != nil {
		// Not on disk, so not in force: memory must keep agreeing with the file.
		s.data = prev
		return err
	}
	return nil
}

// RekeyPending reports whether a committed password change still has staged
// data files to move into place.
func (s *Store) RekeyPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.RekeyPending
}

// FinishRekey records that every staged data file is in place.
func (s *Store) FinishRekey() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.data.RekeyPending {
		return nil
	}
	s.data.RekeyPending = false
	if err := s.save(); err != nil {
		s.data.RekeyPending = true
		return err
	}
	return nil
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

// KernelVersion returns the chosen official kernel, or "" when none was chosen.
func (s *Store) KernelVersion() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.KernelVersion
}

// SetKernelVersion selects an official kernel, dropping any KernelPath in the
// same write.
func (s *Store) SetKernelVersion(v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.data
	s.data.KernelPath, s.data.KernelVersion = "", v
	if err := s.save(); err != nil {
		s.data = prev
		return err
	}
	return nil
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
	return dataKey(password, salt, iters)
}

func dataKey(password string, salt []byte, iters int) ([]byte, error) {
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
