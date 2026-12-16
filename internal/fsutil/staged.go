package fsutil

import (
	"errors"
	"os"
)

// Staged files make a change that spans several files all-or-nothing. Each new
// version is written beside its target; one atomic write elsewhere (the commit)
// decides whether they count; then they are moved into place. Interrupted
// before the commit they are discarded, after it they are promoted, and either
// way the files agree with one another.

const stagedSuffix = ".staged"

// TestHook, when set, runs before every step that changes the disk. Tests use
// it to capture the state an interruption at that point would leave behind.
var TestHook func(step string)

func hook(step string) {
	if TestHook != nil {
		TestHook(step)
	}
}

// WriteStaged writes data beside path without touching path itself.
func WriteStaged(path string, data []byte, perm os.FileMode) error {
	return WriteFileAtomic(path+stagedSuffix, data, perm)
}

// PromoteStaged moves a staged version over path. Nothing staged is not an
// error: it means an earlier attempt already got this far.
func PromoteStaged(path string) error {
	if !HasStaged(path) {
		return nil
	}
	hook("promote " + path)
	return os.Rename(path+stagedSuffix, path)
}

// DiscardStaged removes a staged version, if any.
func DiscardStaged(path string) error {
	if !HasStaged(path) {
		return nil
	}
	hook("discard " + path)
	if err := os.Remove(path + stagedSuffix); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// HasStaged reports whether a staged version of path exists.
func HasStaged(path string) bool {
	_, err := os.Stat(path + stagedSuffix)
	return err == nil
}
