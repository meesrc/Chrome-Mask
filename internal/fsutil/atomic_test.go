package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrimBOM(t *testing.T) {
	bom := []byte{0xEF, 0xBB, 0xBF}
	cases := []struct {
		name string
		in   []byte
		want string
	}{
		{"with BOM", append(append([]byte{}, bom...), []byte(`{"a":1}`)...), `{"a":1}`},
		{"without BOM", []byte(`{"a":1}`), `{"a":1}`},
		{"empty", []byte{}, ""},
		{"BOM only", bom, ""},
		// Only a LEADING mark is a BOM; the same bytes mid-file are data.
		{"mid-content sequence kept", append([]byte(`{"a":"`), append(append([]byte{}, bom...), []byte(`"}`)...)...),
			"{\"a\":\"\xEF\xBB\xBF\"}"},
	}
	for _, c := range cases {
		if got := string(TrimBOM(c.in)); got != c.want {
			t.Errorf("%s: TrimBOM = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWriteFileAtomicCreatesAndOverwrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")

	if err := WriteFileAtomic(path, []byte("first"), 0644); err != nil {
		t.Fatalf("create: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "first" {
		t.Fatalf("content after create = %q, want %q", b, "first")
	}

	// Overwriting an existing file must succeed (rename-over-existing works on
	// Windows too — that's the whole point of using os.Rename here).
	if err := WriteFileAtomic(path, []byte("second"), 0644); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "second" {
		t.Fatalf("content after overwrite = %q, want %q", b, "second")
	}
}

func TestWriteFileAtomicLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	for i := 0; i < 3; i++ {
		if err := WriteFileAtomic(path, []byte("x"), 0644); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "data.json" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("directory should contain only data.json, got %v", names)
	}
}

func TestWriteFileAtomicMissingDirFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-such-dir", "data.json")
	if err := WriteFileAtomic(path, []byte("x"), 0644); err == nil {
		t.Fatal("expected error writing into a non-existent directory")
	}
}
