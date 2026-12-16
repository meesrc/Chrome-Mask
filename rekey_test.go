package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/ghostmask/ghostmask/internal/fsutil"
	"github.com/ghostmask/ghostmask/internal/model"
)

// snapshotEachStep runs fn and copies the data directory as it stands before
// every single change fn makes to the disk, plus once at the end. Each copy is
// exactly what a kill at that moment would leave.
func snapshotEachStep(t *testing.T, work string, fn func()) (dirs, steps []string) {
	t.Helper()
	snap := func(step string) {
		dir := t.TempDir()
		copyTree(t, filepath.Join(work, dataDir), filepath.Join(dir, dataDir))
		dirs, steps = append(dirs, dir), append(steps, step)
	}
	fsutil.TestHook = snap
	defer func() { fsutil.TestHook = nil }()
	fn()
	fsutil.TestHook = nil
	snap("done")
	return dirs, steps
}

// openWith starts the app in dir and checks that one password opens ALL data.
func openWith(t *testing.T, dir, password string) error {
	t.Helper()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	if app.IsLocked() {
		if err := app.Unlock(password); err != nil {
			return err
		}
	} else if password != "" {
		return fmt.Errorf("not locked, so %q is not what opened it", password)
	}
	if ps := app.GetProfiles(); len(ps) != 1 || ps[0].Password != "acct-secret" {
		return fmt.Errorf("profiles incomplete: %+v", ps)
	}
	if px := app.GetProxies(); len(px) != 1 || px[0].URL != "http://bob:pw@1.2.3.4:8080" {
		return fmt.Errorf("proxies incomplete: %+v", px)
	}
	// Recovery must also leave nothing behind for a later start to misread.
	if app.settings.RekeyPending() || fsutil.HasStaged(profilesPath()) || fsutil.HasStaged(proxiesPath()) {
		return fmt.Errorf("recovery left staged state behind")
	}
	return nil
}

func TestPasswordChangeSurvivesInterruptionAtEveryStep(t *testing.T) {
	for _, c := range []struct{ name, old, next string }{
		{"enable", "", "new-pw"},
		{"change", "old-pw", "new-pw"},
		{"disable", "old-pw", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			work := inTempWorkdir(t)
			app := NewApp()
			if err := app.store.Put(&model.Profile{ID: "p1", Password: "acct-secret"}); err != nil {
				t.Fatal(err)
			}
			if _, err := app.AddProxy("px", "http://bob:pw@1.2.3.4:8080", ""); err != nil {
				t.Fatal(err)
			}
			if c.old != "" {
				if err := app.SetAccessPassword("", c.old); err != nil {
					t.Fatal(err)
				}
			}

			dirs, steps := snapshotEachStep(t, work, func() {
				var err error
				if c.next == "" {
					err = app.DisableAccessPassword(c.old)
				} else {
					err = app.SetAccessPassword(c.old, c.next)
				}
				if err != nil {
					t.Fatal(err)
				}
			})

			oldWorks, newWorks := 0, 0
			for i, dir := range dirs {
				// Interrupt the recovery itself at each of its own steps too.
				again, _ := snapshotEachStep(t, dir, func() {
					if err := os.Chdir(dir); err != nil {
						t.Fatal(err)
					}
					NewApp()
				})
				for j, d := range append([]string{dir}, again...) {
					errOld := openWith(t, d, c.old)
					if errOld == nil {
						oldWorks++
						continue
					}
					if errNew := openWith(t, d, c.next); errNew != nil {
						t.Errorf("killed before %q (recovery %d): neither password opens the data\n old: %v\n new: %v",
							steps[i], j, errOld, errNew)
						continue
					}
					newWorks++
				}
			}
			t.Logf("%d interruption points %q; old password opens %d states, new opens %d",
				len(steps), steps, oldWorks, newWorks)
			if oldWorks == 0 || newWorks == 0 {
				t.Error("the snapshots never crossed the commit point; the test proves nothing")
			}
			if err := openWith(t, dirs[len(dirs)-1], c.next); err != nil {
				t.Errorf("after an uninterrupted change the new password must work: %v", err)
			}
			if err := os.Chdir(work); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A change that fails outright must leave the running app on the old password,
// able to keep saving.
func TestFailedPasswordChangeKeepsOldPassword(t *testing.T) {
	work := inTempWorkdir(t)
	app := NewApp()
	if err := app.store.Put(&model.Profile{ID: "p1", Password: "acct-secret"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AddProxy("px", "http://bob:pw@1.2.3.4:8080", ""); err != nil {
		t.Fatal(err)
	}
	if err := app.SetAccessPassword("", "old-pw"); err != nil {
		t.Fatal(err)
	}

	// Make the commit fail: a non-empty directory cannot be renamed over.
	set := filepath.Join(dataDir, "settings.json")
	saved, err := os.ReadFile(set)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(set)
	if err := os.MkdirAll(filepath.Join(set, "block"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := app.SetAccessPassword("old-pw", "new-pw"); err == nil {
		t.Fatal("the change reported success although settings.json could not be written")
	}
	if err := os.RemoveAll(set); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(set, saved, 0644); err != nil {
		t.Fatal(err)
	}

	if err := app.settings.Verify("old-pw"); err != nil {
		t.Errorf("the running app forgot the old password: %v", err)
	}
	p, _ := app.store.Get("p1")
	if err := app.store.Put(p); err != nil {
		t.Fatal(err)
	}
	if err := openWith(t, work, "old-pw"); err != nil {
		t.Errorf("old password no longer opens the data: %v", err)
	}
}
