package main

import (
	"strings"
	"testing"
)

// With an access password set, the migration bundle is sealed with that same
// password: one secret to remember instead of two. Anything else is rejected at
// export, because a typo would otherwise only be discovered on the far machine
// at import time.
func TestBundlePassphraseMustBeTheAccessPasswordWhenOneIsSet(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()
	if err := app.SetAccessPassword("", "my-access-password"); err != nil {
		t.Fatal(err)
	}

	if err := app.checkBundlePassphrase("my-access-password"); err != nil {
		t.Fatalf("the access password should be accepted: %v", err)
	}
	err := app.checkBundlePassphrase("some-other-password")
	if err == nil {
		t.Fatal("a passphrase that is not the access password must be refused")
	}
	if !strings.Contains(err.Error(), "AccessPw") {
		t.Errorf("error should point at the access password, got: %v", err)
	}
	if err := app.checkBundlePassphrase(""); err == nil {
		t.Fatal("empty must be refused")
	}
}

// Without an access password there is nothing to check against, so the user
// picks a passphrase for this bundle.
func TestBundlePassphraseIsFreeChoiceWithoutAnAccessPassword(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()
	if app.IsLocked() {
		t.Fatal("precondition: no access password expected")
	}
	if err := app.checkBundlePassphrase("anything-i-like"); err != nil {
		t.Fatalf("any non-empty passphrase should be accepted: %v", err)
	}
}

// With no access password, an empty passphrase is allowed and exports an
// unencrypted bundle: a user who declined to lock the app is not asking to
// invent a throwaway secret per export. Once an access password exists, the
// bundle rides on it and empty is refused again.
func TestEmptyPassphraseAllowedOnlyWithoutAnAccessPassword(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()

	if err := app.checkBundlePassphrase(""); err != nil {
		t.Fatalf("no access password: empty should be allowed, got %v", err)
	}

	if err := app.SetAccessPassword("", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := app.checkBundlePassphrase(""); err == nil {
		t.Fatal("empty must be refused once an access password exists")
	}
}

// Changing the access password moves the bundle passphrase with it — the check
// reads current state rather than a value captured at startup.
func TestBundlePassphraseFollowsAPasswordChange(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()
	if err := app.SetAccessPassword("", "first-pw"); err != nil {
		t.Fatal(err)
	}
	if err := app.SetAccessPassword("first-pw", "second-pw"); err != nil {
		t.Fatal(err)
	}
	if err := app.checkBundlePassphrase("second-pw"); err != nil {
		t.Fatalf("the new access password should be accepted: %v", err)
	}
	if err := app.checkBundlePassphrase("first-pw"); err == nil {
		t.Fatal("the old access password must stop working")
	}
}

// Removing the access password hands the choice back to the user rather than
// leaving exports stuck on a password that no longer exists.
func TestBundlePassphraseIsFreeAgainAfterRemovingThePassword(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()
	if err := app.SetAccessPassword("", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := app.DisableAccessPassword("pw"); err != nil {
		t.Fatal(err)
	}
	if err := app.checkBundlePassphrase("unrelated-passphrase"); err != nil {
		t.Fatalf("with the password gone any passphrase should do: %v", err)
	}
}

// Export and import both touch the profile store, which is nil while locked.
func TestBundleCallsAreRefusedWhileLocked(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()
	if err := app.SetAccessPassword("", "pw"); err != nil {
		t.Fatal(err)
	}

	locked := NewApp() // fresh start: password set, stores not opened
	if !locked.IsLocked() {
		t.Fatal("precondition: should start locked")
	}
	if _, err := locked.ExportBundleDialog(nil, "pw"); err != ErrLocked {
		t.Errorf("export while locked = %v, want ErrLocked", err)
	}
	if _, err := locked.ImportBundleDialog("pw"); err != ErrLocked {
		t.Errorf("import while locked = %v, want ErrLocked", err)
	}
}
