package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestMissingFileIsDefaults(t *testing.T) {
	s, _ := newStore(t)
	if s.PasswordEnabled() {
		t.Fatal("a fresh install must not be locked")
	}
	if err := s.Verify("anything"); err != nil {
		t.Fatalf("with no password set, verify should pass: %v", err)
	}
}

// Notepad and PowerShell's `-Encoding utf8` prepend a UTF-8 BOM, which
// encoding/json rejects. Before this was handled, saving settings.json from an
// editor made the app refuse to start over three invisible bytes.
func TestBOMPrefixedFileStillLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	body := append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"passwordEnabled":false,"logEnabled":true}`)...)
	if err := os.WriteFile(path, body, 0644); err != nil {
		t.Fatal(err)
	}
	s, err := NewStore(path)
	if err != nil {
		t.Fatalf("a BOM should be tolerated, got: %v", err)
	}
	if !s.LogEnabled() {
		t.Fatal("settings behind the BOM were not read")
	}
}

// Genuinely corrupt content must still be an error. Silently falling back to
// defaults would report "no password" for a file that might well have had one,
// unlocking the UI and sending the app at encrypted data as if it were plain.
func TestCorruptFileIsAnErrorNotADefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"passwordEnabled":tr`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path); err == nil {
		t.Fatal("corrupt settings must not be silently treated as defaults")
	}
}

func TestLogIsOffByDefaultAndPersists(t *testing.T) {
	s, path := newStore(t)
	if s.LogEnabled() {
		t.Fatal("logging must be off on a fresh install")
	}
	if err := s.SetLogEnabled(true); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reopened.LogEnabled() {
		t.Fatal("log preference did not survive a reload")
	}
	if err := reopened.SetLogEnabled(false); err != nil {
		t.Fatal(err)
	}
	again, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if again.LogEnabled() {
		t.Fatal("turning logging off did not persist")
	}
}

// A settings.json written before the log preference existed must stay off
// rather than pick up a surprise default.
func TestLegacySettingsFileKeepsLoggingOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"passwordEnabled":false}`), 0644); err != nil {
		t.Fatal(err)
	}
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.LogEnabled() {
		t.Fatal("a settings file without the field must default to off")
	}
}

// Removing the access password clears password state only. Wiping the whole
// struct — as an earlier revision did — would silently switch logging off too.
func TestDisablePasswordKeepsLogPreference(t *testing.T) {
	s, _ := newStore(t)
	if err := setPassword(s, "", "hunter2"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLogEnabled(true); err != nil {
		t.Fatal(err)
	}
	if err := disablePassword(s, "hunter2"); err != nil {
		t.Fatal(err)
	}
	if s.PasswordEnabled() {
		t.Fatal("password should be off")
	}
	if !s.LogEnabled() {
		t.Fatal("disabling the password must not reset the log preference")
	}
}

func TestSetVerifyAndPersist(t *testing.T) {
	s, path := newStore(t)
	if err := setPassword(s, "", "hunter2"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if !s.PasswordEnabled() {
		t.Fatal("password should be enabled")
	}
	if err := s.Verify("hunter2"); err != nil {
		t.Fatalf("correct password rejected: %v", err)
	}
	if err := s.Verify("wrong"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: got %v", err)
	}

	// The password itself must never touch the disk.
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "hunter2") {
		t.Fatalf("password stored in plaintext: %s", b)
	}

	// Survives a reload.
	s2, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s2.PasswordEnabled() {
		t.Fatal("enabled flag lost across reload")
	}
	if err := s2.Verify("hunter2"); err != nil {
		t.Fatalf("password lost across reload: %v", err)
	}
}

func TestSaltIsRandomPerPassword(t *testing.T) {
	a, _ := newStore(t)
	b, _ := newStore(t)
	if err := setPassword(a, "", "same"); err != nil {
		t.Fatal(err)
	}
	if err := setPassword(b, "", "same"); err != nil {
		t.Fatal(err)
	}
	// Identical passwords must not produce identical hashes, or the file leaks
	// which installs share a password.
	if a.data.PasswordHash == b.data.PasswordHash {
		t.Fatal("same password produced the same hash — salt is not random")
	}
}

func TestChangingPasswordRequiresTheCurrentOne(t *testing.T) {
	s, _ := newStore(t)
	if err := setPassword(s, "", "first"); err != nil {
		t.Fatal(err)
	}
	if err := setPassword(s, "wrong", "second"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("changing without the current password must fail, got %v", err)
	}
	if err := s.Verify("first"); err != nil {
		t.Fatal("original password was changed despite the failed attempt")
	}
	if err := setPassword(s, "first", "second"); err != nil {
		t.Fatalf("change with correct current password: %v", err)
	}
	if err := s.Verify("second"); err != nil {
		t.Fatalf("new password not in effect: %v", err)
	}
}

func TestDisableRequiresCurrentPassword(t *testing.T) {
	s, path := newStore(t)
	if err := setPassword(s, "", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := disablePassword(s, "nope"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("disable without the password must fail, got %v", err)
	}
	if !s.PasswordEnabled() {
		t.Fatal("lock was removed by a failed attempt")
	}
	if err := disablePassword(s, "pw"); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if s.PasswordEnabled() {
		t.Fatal("still enabled after disable")
	}
	// And the stored hash is gone, not just the flag.
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "passwordHash") {
		t.Fatalf("hash left behind after disable: %s", b)
	}
}

func TestEmptyPasswordRejected(t *testing.T) {
	s, _ := newStore(t)
	if err := setPassword(s, "", ""); err == nil {
		t.Fatal("an empty password must be rejected")
	}
}

// A settings file that claims to be locked but has no hash must not brick the
// app — there would be no password that could ever open it.
func TestEnabledWithoutHashIsNotLocked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"passwordEnabled":true}`), 0644); err != nil {
		t.Fatal(err)
	}
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.PasswordEnabled() {
		t.Fatal("a hash-less lock must be treated as disabled")
	}
}

// The window lock is on by default, and every settings.json written before the
// key existed must still read as locked — otherwise upgrading the app would
// silently unlock every window.
func TestLockWindowSizeDefaultsOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"logEnabled":true}`), 0644); err != nil {
		t.Fatal(err)
	}
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.LockWindowSize() {
		t.Fatal("missing lockWindowSize must default to locked")
	}
}

// Unchecking it has to survive a reload: false is the zero value, so a plain
// bool field would be indistinguishable from "never set" and flip back on.
func TestLockWindowSizeOffPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetLockWindowSize(false); err != nil {
		t.Fatal(err)
	}
	again, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if again.LockWindowSize() {
		t.Fatal("unlocked must persist across a reload")
	}
	if err := again.SetLockWindowSize(true); err != nil {
		t.Fatal(err)
	}
	third, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if !third.LockWindowSize() {
		t.Fatal("re-locking must persist too")
	}
}

// Removing the access password rebuilds the settings struct field by field; a
// preference left out of that list would be reset as a side effect.
func TestDisablePasswordKeepsWindowLock(t *testing.T) {
	s, _ := newStore(t)
	if err := s.SetLockWindowSize(false); err != nil {
		t.Fatal(err)
	}
	if err := setPassword(s, "", "hunter2"); err != nil {
		t.Fatal(err)
	}
	if err := disablePassword(s, "hunter2"); err != nil {
		t.Fatal(err)
	}
	if s.LockWindowSize() {
		t.Fatal("removing the password must not re-lock the window size")
	}
}

func setPassword(s *Store, current, next string) error {
	c, err := s.PreparePassword(current, next)
	if err != nil {
		return err
	}
	return s.CommitPassword(c, false)
}

func disablePassword(s *Store, current string) error {
	c, err := s.PrepareDisable(current)
	if err != nil {
		return err
	}
	return s.CommitPassword(c, false)
}
