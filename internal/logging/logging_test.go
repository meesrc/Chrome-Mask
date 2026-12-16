package logging

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The log file is created relative to the working directory, so each test runs
// in its own temp dir and restores logging state afterwards.
func inTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = SetEnabled(false)
		_ = os.Chdir(prev)
	})
	return dir
}

func TestDisabledByDefaultWritesNoFile(t *testing.T) {
	dir := inTempDir(t)
	if Enabled() {
		t.Fatal("logging must start disabled")
	}
	log.Printf("this must go nowhere")

	if _, err := os.Stat(filepath.Join(dir, FileName)); !os.IsNotExist(err) {
		t.Fatalf("a log file was created without being asked for (err=%v)", err)
	}
}

func TestEnableThenDisableStopsWriting(t *testing.T) {
	dir := inTempDir(t)
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if !Enabled() {
		t.Fatal("Enabled() should report true after SetEnabled(true)")
	}
	log.Printf("captured-while-on")

	if err := SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	log.Printf("must-not-appear")

	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if !strings.Contains(got, "captured-while-on") {
		t.Errorf("line logged while enabled is missing:\n%s", got)
	}
	if strings.Contains(got, "must-not-appear") {
		t.Errorf("kept writing after being disabled:\n%s", got)
	}
}

// The settings page calls this on every render, so repeating the current state
// must not truncate or reopen anything.
func TestRedundantCallsAreNoops(t *testing.T) {
	dir := inTempDir(t)
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	log.Printf("first-line")
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	log.Printf("second-line")
	if err := SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled(false); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"first-line", "second-line"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%q lost — a redundant enable truncated the file:\n%s", want, b)
		}
	}
}

// Opting out of routine logging must not mean a startup failure disappears
// without trace: a windowsgui build has no console to print to.
func TestEmergencyWritesEvenWhenDisabled(t *testing.T) {
	dir := inTempDir(t)
	if Enabled() {
		t.Fatal("precondition: logging should be off")
	}
	got := Emergency("settings.json unreadable: %v", "unexpected end of JSON input")
	if got != FileName {
		t.Fatalf("Emergency reported %q, want %q", got, FileName)
	}
	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatalf("no file written while logging was disabled: %v", err)
	}
	if !strings.Contains(string(b), "unexpected end of JSON input") {
		t.Errorf("reason missing from emergency log:\n%s", b)
	}
	if !strings.Contains(string(b), "FATAL") {
		t.Errorf("emergency line not marked FATAL:\n%s", b)
	}
	// It must not leave logging switched on as a side effect.
	if Enabled() {
		t.Error("Emergency turned routine logging on")
	}
}

// When logging IS on, the emergency note joins the same file rather than
// fighting over the handle.
func TestEmergencyAppendsToOpenLog(t *testing.T) {
	dir := inTempDir(t)
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	log.Printf("ordinary-line")
	Emergency("fatal-line")

	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ordinary-line", "fatal-line"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%q missing:\n%s", want, b)
		}
	}
}

// Re-enabling appends rather than starting over, so a session's earlier
// findings survive toggling the checkbox.
func TestReenableAppends(t *testing.T) {
	dir := inTempDir(t)
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	log.Printf("round-one")
	if err := SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	log.Printf("round-two")

	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "round-one") || !strings.Contains(string(b), "round-two") {
		t.Errorf("re-enabling did not append:\n%s", b)
	}
}
