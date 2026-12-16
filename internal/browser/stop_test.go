package browser

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Not a test: run as a child process, it stands in for a hung browser. It has
// no window to close and never ends by itself.
func TestHelperHungBrowser(t *testing.T) {
	if os.Getenv("CM_HUNG_BROWSER") == "" {
		t.Skip("helper process")
	}
	time.Sleep(time.Minute)
}

func startHung(t *testing.T, id string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestHelperHungBrowser")
	cmd.Env = append(os.Environ(), "CM_HUNG_BROWSER=1")
	if err := start(id, cmd, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
}

func shortTimeouts(t *testing.T) {
	a, b, c := exitTimeout, exitFallback, exitPollEvery
	exitTimeout, exitFallback, exitPollEvery = time.Second, 300*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { exitTimeout, exitFallback, exitPollEvery = a, b, c; closing = false })
}

func TestHungBrowsersAreKilledTogether(t *testing.T) {
	shortTimeouts(t)
	var ids []string
	for i := range 6 {
		id := fmt.Sprintf("hung%d", i)
		startHung(t, id)
		ids = append(ids, id)
	}
	began := time.Now()
	if n := StopMany(append(ids, "never-started")); n != 6 {
		t.Errorf("stopped %d, want 6", n)
	}
	if d := time.Since(began); d < exitTimeout || d > 3*exitTimeout {
		t.Errorf("took %s: want one timeout, not none and not six", d)
	}
	for _, id := range ids {
		if Running(id) {
			t.Errorf("%s still counts as running", id)
		}
	}
}

// Until the browser is gone its data is still being written.
func TestProfileCountsAsRunningWhileStopping(t *testing.T) {
	shortTimeouts(t)
	startHung(t, "p")
	done := make(chan error)
	go func() { done <- Stop("p") }()
	time.Sleep(exitTimeout / 2)
	if !Running("p") {
		t.Error("reported stopped while the process was still alive")
	}
	if err := start("p", exec.Command(os.Args[0]), nil); err == nil {
		t.Error("a second browser was started on the same data")
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestNothingStartsOnceTheAppIsClosing(t *testing.T) {
	shortTimeouts(t)
	startHung(t, "p")
	StopAll()
	if Running("p") {
		t.Error("survived StopAll")
	}
	if err := start("late", exec.Command(os.Args[0]), nil); err == nil {
		t.Error("a batch launch still in progress left a browser behind")
	}
}
