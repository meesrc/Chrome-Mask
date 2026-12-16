package fsutil

import (
	"bytes"
	"os"
	"path/filepath"
)

// utf8BOM is the byte order mark Windows editors like to prepend.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// TrimBOM strips a leading UTF-8 byte order mark.
//
// JSON must not carry one (RFC 8259) and encoding/json rejects it outright, but
// Notepad and PowerShell's `-Encoding utf8` both add one silently. Someone who
// opens profiles.json or settings.json to check a value and saves it gets three
// invisible bytes and an app that refuses to start — a failure with no visible
// connection to its cause. We never write a BOM ourselves; this only forgives
// files that went through an editor.
func TrimBOM(b []byte) []byte {
	return bytes.TrimPrefix(b, utf8BOM)
}

// WriteFileAtomic replaces the file at path via temp file + rename, so a crash
// mid-write leaves either the old content or the new content — never a
// truncated file. The temp file is created in the target's directory to keep
// the rename on a single volume (cross-volume renames degrade to copy+delete).
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	hook("write " + path)
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	// No-op after a successful rename; cleans up the orphan on any error path.
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// CreateTemp uses 0600; widen to the caller's requested mode.
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	hook("replace " + path)
	return os.Rename(tmpName, path)
}
