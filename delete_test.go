package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ghostmask/ghostmask/internal/model"
)

// removeUserData resolves against the process working directory (dataDir is a
// relative constant), so these tests run from a temp dir.
func inTempWorkdir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	// t.TempDir may hand back a symlinked path (/var -> /private/var); resolve it
	// so comparisons against filepath.Abs results line up.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return dir
	}
	return real
}

func mkProfileDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "Cookies"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveUserDataDeletesManagedDir(t *testing.T) {
	inTempWorkdir(t)
	root, err := managedUserDataRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "p1")
	mkProfileDir(t, dir)

	removed, err := removeUserData(&model.Profile{ID: "p1", UserDataDir: dir})
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if !removed {
		t.Fatal("a managed profile directory should be deleted")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("directory still exists")
	}
}

// The important one: a profile whose data dir was pointed somewhere else — a
// real Chrome profile, a documents folder — must never be deleted.
func TestRemoveUserDataRefusesPathsOutsideManagedRoot(t *testing.T) {
	work := inTempWorkdir(t)

	outside := filepath.Join(work, "somewhere-else", "Real Chrome Profile")
	mkProfileDir(t, outside)

	root, err := managedUserDataRoot()
	if err != nil {
		t.Fatal(err)
	}
	// The root must exist for the "root itself" case to be a meaningful check —
	// otherwise its post-condition passes for the wrong reason.
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	escaping := filepath.Join(root, "..", "..", "escaped")
	mkProfileDir(t, escaping)

	for name, dir := range map[string]string{
		"outside the data dir entirely": outside,
		"escaping via ..":               escaping,
		"the managed root itself":       root,
	} {
		t.Run(name, func(t *testing.T) {
			removed, err := removeUserData(&model.Profile{ID: "x", UserDataDir: dir})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if removed {
				t.Fatal("reported deletion of a path outside the managed root")
			}
			if _, err := os.Stat(dir); err != nil {
				t.Fatalf("path outside the managed root was deleted: %v", err)
			}
		})
	}
}

func TestRemoveUserDataEmptyPathIsNoop(t *testing.T) {
	inTempWorkdir(t)
	removed, err := removeUserData(&model.Profile{ID: "x"})
	if err != nil || removed {
		t.Fatalf("empty UserDataDir should be a no-op, got removed=%v err=%v", removed, err)
	}
}

func TestDeleteProfileRemovesStoreEntryAndData(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()

	root, err := managedUserDataRoot()
	if err != nil {
		t.Fatal(err)
	}
	p := &model.Profile{ID: "p1", Name: "gone", UserDataDir: filepath.Join(root, "p1")}
	mkProfileDir(t, p.UserDataDir)
	if err := app.store.Put(p); err != nil {
		t.Fatal(err)
	}

	res, err := app.DeleteProfile("p1")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if res.Deleted != 1 || res.DataRemoved != 1 || res.DataKept != 0 {
		t.Fatalf("result = %+v, want deleted=1 dataRemoved=1 dataKept=0", res)
	}
	if _, ok := app.store.Get("p1"); ok {
		t.Fatal("profile still in the store")
	}
	if _, err := os.Stat(p.UserDataDir); !os.IsNotExist(err) {
		t.Fatal("browser data still on disk")
	}
}

func TestDeleteProfileReportsKeptCustomDir(t *testing.T) {
	work := inTempWorkdir(t)
	app := NewApp()

	custom := filepath.Join(work, "my-own-folder")
	mkProfileDir(t, custom)
	p := &model.Profile{ID: "p2", Name: "custom", UserDataDir: custom}
	if err := app.store.Put(p); err != nil {
		t.Fatal(err)
	}

	res, err := app.DeleteProfile("p2")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if res.Deleted != 1 || res.DataRemoved != 0 || res.DataKept != 1 {
		t.Fatalf("result = %+v, want deleted=1 dataRemoved=0 dataKept=1", res)
	}
	if _, err := os.Stat(custom); err != nil {
		t.Fatalf("custom directory was deleted: %v", err)
	}
}
