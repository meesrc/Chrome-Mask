package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghostmask/ghostmask/internal/model"
)

// copyTree duplicates a directory, standing in for "the user copied
// chrome-mask-data to another computer".
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAccessPasswordEncryptsDataAndSurvivesACopyToAnotherMachine(t *testing.T) {
	work := inTempWorkdir(t)
	app := NewApp()

	// A profile with the kind of secrets that must not sit in plaintext.
	p := &model.Profile{
		ID: "p1", Name: "账号A",
		Username: "alice@example.com", Password: "s3cret-pw", TwoFA: "OTP-SEED-XYZ",
	}
	if err := app.store.Put(p); err != nil {
		t.Fatal(err)
	}

	if err := app.SetAccessPassword("", "my-access-password"); err != nil {
		t.Fatalf("enable password: %v", err)
	}

	// On disk, the secrets must be gone.
	profilesPath := filepath.Join(work, dataDir, "profiles.json")
	raw, err := os.ReadFile(profilesPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"alice@example.com", "s3cret-pw", "OTP-SEED-XYZ", "账号A"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("%q is still readable in profiles.json", leak)
		}
	}

	// --- "another machine": a fresh working directory holding only a copy of
	// chrome-mask-data. Nothing machine-specific comes along.
	other := t.TempDir()
	copyTree(t, filepath.Join(work, dataDir), filepath.Join(other, dataDir))
	if err := os.Chdir(other); err != nil {
		t.Fatal(err)
	}

	app2 := NewApp()
	if !app2.IsLocked() {
		t.Fatal("the copied install should start locked")
	}
	if got := app2.GetProfiles(); got != nil {
		t.Fatalf("profiles readable while locked: %+v", got)
	}
	if err := app2.Unlock("wrong-password"); err == nil {
		t.Fatal("a wrong password unlocked the copy")
	}
	if err := app2.Unlock("my-access-password"); err != nil {
		t.Fatalf("correct password failed on the copied data: %v", err)
	}

	got := app2.GetProfiles()
	if len(got) != 1 {
		t.Fatalf("expected 1 profile after unlock, got %d", len(got))
	}
	if got[0].Name != "账号A" || got[0].Password != "s3cret-pw" || got[0].TwoFA != "OTP-SEED-XYZ" {
		t.Fatalf("data did not survive the move intact: %+v", got[0])
	}
}

func TestDisablingPasswordRestoresPlaintextAndUnlockedStart(t *testing.T) {
	work := inTempWorkdir(t)
	app := NewApp()
	if err := app.store.Put(&model.Profile{ID: "p1", Name: "kept"}); err != nil {
		t.Fatal(err)
	}
	if err := app.SetAccessPassword("", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := app.DisableAccessPassword("pw"); err != nil {
		t.Fatalf("disable: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(work, dataDir, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "kept") {
		t.Fatalf("data was not written back as plaintext: %s", raw)
	}

	app2 := NewApp()
	if app2.IsLocked() {
		t.Fatal("should start unlocked once the password is removed")
	}
	if len(app2.GetProfiles()) != 1 {
		t.Fatal("profile lost when the password was removed")
	}
}

// Turning the password on must convert data that already exists, not strand it.
func TestEnablingPasswordConvertsExistingPlaintext(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()
	if err := app.store.Put(&model.Profile{ID: "old", Name: "预先存在"}); err != nil {
		t.Fatal(err)
	}
	if err := app.SetAccessPassword("", "pw"); err != nil {
		t.Fatal(err)
	}
	app2 := NewApp()
	if err := app2.Unlock("pw"); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	list := app2.GetProfiles()
	if len(list) != 1 || list[0].Name != "预先存在" {
		t.Fatalf("pre-existing profile did not survive encryption: %+v", list)
	}
}
