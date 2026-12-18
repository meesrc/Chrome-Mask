package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"

	"github.com/ghostmask/ghostmask/internal/model"
	"github.com/ghostmask/ghostmask/internal/uierr"
)

// A profile's launch password. It stops the app from starting that window
// until the password is typed; it does not encrypt the window's data, which
// stays readable in user-data/ like every other profile's.

// A variable so tests do not spend a second per hash.
var profileLockIterations = 600_000

func profileLocked(p *model.Profile) bool { return p.LockHash != "" }

func deriveProfileLock(password string, salt []byte) (string, error) {
	k, err := pbkdf2.Key(sha256.New, password, salt, profileLockIterations, 32)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(k), nil
}

// checkProfilePassword reports whether password opens p. A profile without a
// password opens with anything; a stored pair that cannot be read opens with
// nothing, rather than turning a damaged file into an unlocked window.
func checkProfilePassword(p *model.Profile, password string) bool {
	if !profileLocked(p) {
		return true
	}
	salt, err := base64.StdEncoding.DecodeString(p.LockSalt)
	if err != nil || len(salt) == 0 {
		return false
	}
	got, err := deriveProfileLock(password, salt)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(p.LockHash)) == 1
}

// SetProfilePassword sets, changes or (next == "") removes a profile's launch
// password. Changing or removing one needs the current password.
func (a *App) SetProfilePassword(id, current, next string) error {
	if err := a.requireUnlocked(); err != nil {
		return err
	}
	p, ok := a.store.Get(id)
	if !ok {
		return uierr.New("profileMissing")
	}
	if !checkProfilePassword(p, current) {
		return uierr.New("launchWrongPassword")
	}
	cp := *p
	if next == "" {
		cp.LockHash, cp.LockSalt = "", ""
		return a.store.Put(&cp)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	hash, err := deriveProfileLock(next, salt)
	if err != nil {
		return err
	}
	cp.LockHash, cp.LockSalt = hash, base64.StdEncoding.EncodeToString(salt)
	return a.store.Put(&cp)
}
