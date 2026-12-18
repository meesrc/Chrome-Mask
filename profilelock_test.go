package main

import (
	"strings"
	"testing"

	"github.com/ghostmask/ghostmask/internal/model"
)

func lockedApp(t *testing.T) (*App, *model.Profile) {
	t.Helper()
	inTempWorkdir(t)
	old := profileLockIterations
	profileLockIterations = 1000
	t.Cleanup(func() { profileLockIterations = old })
	app := NewApp()
	p := app.CreateProfile("shop", "")
	if err := app.SetProfilePassword(p.ID, "", "s3cret"); err != nil {
		t.Fatalf("set password: %v", err)
	}
	return app, p
}

func stored(t *testing.T, app *App, id string) *model.Profile {
	t.Helper()
	p, ok := app.store.Get(id)
	if !ok {
		t.Fatal("profile gone")
	}
	return p
}

func TestLockedProfileDoesNotLaunchWithoutItsPassword(t *testing.T) {
	app, p := lockedApp(t)
	if err := app.LaunchProfile(p.ID); err == nil || !strings.Contains(err.Error(), "launchLocked") {
		t.Fatalf("plain launch of a locked profile: %v", err)
	}
	if err := app.LaunchProfileUnlocked(p.ID, "wrong"); err == nil || !strings.Contains(err.Error(), "launchWrongPassword") {
		t.Fatalf("wrong password: %v", err)
	}
	if err := app.LaunchProfileUnlocked(p.ID, ""); err == nil || !strings.Contains(err.Error(), "launchWrongPassword") {
		t.Fatalf("empty password: %v", err)
	}
	if n := app.LaunchProfiles([]string{p.ID}); n != 0 {
		t.Fatalf("batch launch started %d locked profiles", n)
	}
	if got := stored(t, app, p.ID); got.LaunchCount != 0 {
		t.Fatal("a refused launch was counted")
	}
	if !checkProfilePassword(stored(t, app, p.ID), "s3cret") {
		t.Fatal("the right password is refused")
	}
}

func TestPasswordIsNotStoredAndSurvivesAnEdit(t *testing.T) {
	app, p := lockedApp(t)
	got := stored(t, app, p.ID)
	if got.LockHash == "" || strings.Contains(got.LockHash+got.LockSalt, "s3cret") {
		t.Fatalf("hash %q salt %q", got.LockHash, got.LockSalt)
	}
	// What the edit form sends back: the profile with the pair blanked.
	edit := *got
	edit.Name = "renamed"
	edit.Hidden = true
	edit.LockHash, edit.LockSalt = "", ""
	if err := app.UpdateProfile(&edit); err != nil {
		t.Fatal(err)
	}
	got = stored(t, app, p.ID)
	if got.Name != "renamed" || !got.Hidden {
		t.Fatal("the edit was not saved")
	}
	if !profileLocked(got) || !checkProfilePassword(got, "s3cret") {
		t.Fatal("saving an edit removed the launch password")
	}
	// Nor can an edit plant a pair of its own.
	edit.LockHash, edit.LockSalt = "AAAA", "AAAA"
	_ = app.UpdateProfile(&edit)
	if !checkProfilePassword(stored(t, app, p.ID), "s3cret") {
		t.Fatal("an edit replaced the launch password")
	}
}

func TestChangingOrRemovingNeedsTheCurrentPassword(t *testing.T) {
	app, p := lockedApp(t)
	if err := app.SetProfilePassword(p.ID, "wrong", ""); err == nil {
		t.Fatal("removed with the wrong password")
	}
	if err := app.SetProfilePassword(p.ID, "", "other"); err == nil {
		t.Fatal("changed without the current password")
	}
	if err := app.SetProfilePassword(p.ID, "s3cret", "other"); err != nil {
		t.Fatal(err)
	}
	got := stored(t, app, p.ID)
	if checkProfilePassword(got, "s3cret") || !checkProfilePassword(got, "other") {
		t.Fatal("the change did not take")
	}
	if err := app.SetProfilePassword(p.ID, "other", ""); err != nil {
		t.Fatal(err)
	}
	if profileLocked(stored(t, app, p.ID)) {
		t.Fatal("still locked after removal")
	}
}

func TestDamagedLockStaysLocked(t *testing.T) {
	p := &model.Profile{LockHash: "x", LockSalt: "not base64 !"}
	if checkProfilePassword(p, "") || checkProfilePassword(p, "x") {
		t.Fatal("a damaged lock opened")
	}
	if !checkProfilePassword(&model.Profile{}, "anything") {
		t.Fatal("a profile without a password must open")
	}
}

func TestNewProfileCannotArriveLocked(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()
	p := app.CreateFromPreview(&model.Profile{Name: "n", LockHash: "AAAA", LockSalt: "AAAA"})
	if profileLocked(stored(t, app, p.ID)) {
		t.Fatal("a preview carried a launch password in")
	}
}
