package browser

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ghostmask/ghostmask/internal/model"
)

func writePrefs(t *testing.T, userDataDir, content string) {
	t.Helper()
	dir := filepath.Join(userDataDir, "Default")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Preferences"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestWindowModeArgs(t *testing.T) {
	pinned := &model.Profile{ScreenW: 1920, ScreenH: 1080, UserDataDir: t.TempDir()}
	if got := windowModeArgs(pinned, Caps{}); got != nil {
		t.Fatalf("pinned resolution must add nothing (window-size comes from fpflags), got %v", got)
	}

	// Custom mode, never launched visibly: primeProfile writes Preferences
	// without opening a window, so there is no window_placement yet — the
	// first real launch opens at 6/7 of the host screen, centered, falling
	// back to maximized when the screen size is unreadable.
	wantFirst := []string{"--start-maximized"}
	if w, h := hostScreenSize(); w > 0 && h > 0 {
		ww, wh := w*6/7, h*6/7
		wantFirst = []string{
			fmt.Sprintf("--window-size=%d,%d", ww, wh),
			fmt.Sprintf("--window-position=%d,%d", (w-ww)/2, (h-wh)/2),
		}
	}
	fresh := &model.Profile{UserDataDir: t.TempDir()}
	writePrefs(t, fresh.UserDataDir, `{"browser":{}}`)
	if got := windowModeArgs(fresh, Caps{}); !reflect.DeepEqual(got, wantFirst) {
		t.Fatalf("first visible launch in custom mode = %v, want %v", got, wantFirst)
	}

	// No Preferences at all (brand-new profile) behaves the same.
	blank := &model.Profile{UserDataDir: t.TempDir()}
	if got := windowModeArgs(blank, Caps{}); !reflect.DeepEqual(got, wantFirst) {
		t.Fatalf("brand-new profile in custom mode = %v, want %v", got, wantFirst)
	}

	// Once Chromium has recorded bounds, we must not override them — that
	// memory IS the "remember the dragged size" feature.
	used := &model.Profile{UserDataDir: t.TempDir()}
	writePrefs(t, used.UserDataDir, `{"browser":{"window_placement":{"bottom":900,"left":10}}}`)
	if got := windowModeArgs(used, Caps{}); got != nil {
		t.Fatalf("remembered bounds must be left alone, got %v", got)
	}
}

// With screen.* spoofed the window is no longer the claimed resolution: it has
// to sit inside it, or window.outerWidth == screen.width, which no real window
// on a real desktop reports.
func TestWindowFitsInsideTheClaimedScreen(t *testing.T) {
	caps := Caps{ScreenSpoofing: true}
	hostW, hostH := hostScreenSize()

	// A claimed screen smaller than the display: the window follows the claim.
	small := &model.Profile{ScreenW: 1024, ScreenH: 768, UserDataDir: t.TempDir()}
	got := windowModeArgs(small, caps)
	size, ok := flagValue(got, "--window-size")
	if !ok {
		t.Fatalf("expected a window size, got %v", got)
	}
	if hostW > 1024 && hostH > 768 && size != "877,658" { // 1024*6/7, 768*6/7
		t.Errorf("window = %q, want it derived from the claimed 1024x768", size)
	}
	var w, h int
	if _, err := fmt.Sscanf(size, "%d,%d", &w, &h); err != nil {
		t.Fatalf("unparseable window size %q", size)
	}
	if w >= 1024 || h >= 768 {
		t.Errorf("window %dx%d must be strictly inside the claimed 1024x768", w, h)
	}
	if hostW > 0 && (w > hostW || h > hostH) {
		t.Errorf("window %dx%d exceeds the physical display %dx%d and would be clamped",
			w, h, hostW, hostH)
	}
}
