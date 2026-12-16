package profile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghostmask/ghostmask/internal/fingerprint"
	"github.com/ghostmask/ghostmask/internal/model"
)

// withKernelVersion sets the package-global kernel version for one test and
// restores the previous value afterwards, so tests can't leak state into each
// other regardless of execution order.
func withKernelVersion(t *testing.T, full string) {
	t.Helper()
	_, prev := fingerprint.KernelVersion()
	fingerprint.SetKernelVersion(full)
	t.Cleanup(func() { fingerprint.SetKernelVersion(prev) })
}

func writeProfilesFile(t *testing.T, path string, profiles map[string]*model.Profile) {
	t.Helper()
	b, err := json.MarshalIndent(profiles, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestNewStoreMissingFileStartsEmpty(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(filepath.Join(dir, "profiles.json"), filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatalf("NewStore on missing file: %v", err)
	}
	if got := len(s.List()); got != 0 {
		t.Fatalf("expected empty store, got %d profiles", got)
	}
}

func TestNewStoreCorruptJSONFailsInsteadOfWiping(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	if err := os.WriteFile(path, []byte(`{"truncated`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path, dir); err == nil {
		t.Fatal("corrupt JSON must surface an error, not silently reset the store")
	}
	// The corrupt file must still be on disk untouched for manual recovery.
	b, err := os.ReadFile(path)
	if err != nil || string(b) != `{"truncated` {
		t.Fatalf("corrupt file was modified: %q, %v", b, err)
	}
}

func TestPutGetDeleteRoundTrip(t *testing.T) {
	withKernelVersion(t, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")

	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	p := &model.Profile{ID: "p1", Name: "alpha", UserAgent: "Mozilla/5.0 Chrome/122.0.6261.128", BrowserFullVersion: "122.0.6261.128"}
	if err := s.Put(p); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if p.UserDataDir == "" {
		t.Fatal("Put must fill in UserDataDir when empty")
	}

	// Reload from disk: the write must have persisted everything.
	s2, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s2.Get("p1")
	if !ok {
		t.Fatal("profile lost across reload")
	}
	if got.Name != "alpha" {
		t.Fatalf("Name = %q, want %q", got.Name, "alpha")
	}

	if err := s2.Delete("p1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	s3, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s3.Get("p1"); ok {
		t.Fatal("deleted profile came back after reload")
	}
}

func TestLoadHealsMissingAndStaleUserDataDir(t *testing.T) {
	withKernelVersion(t, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	base := filepath.Join(dir, "user-data")

	// customDir exists on disk, so it must be preserved as-is.
	customDir := filepath.Join(dir, "my-custom-location")
	if err := os.MkdirAll(customDir, 0755); err != nil {
		t.Fatal(err)
	}
	writeProfilesFile(t, path, map[string]*model.Profile{
		"empty":  {ID: "empty"},
		"stale":  {ID: "stale", UserDataDir: filepath.Join(dir, "renamed-away", "stale")},
		"custom": {ID: "custom", UserDataDir: customDir},
	})

	s, err := NewStore(path, base)
	if err != nil {
		t.Fatal(err)
	}
	wantDerived := func(id string) string {
		abs, _ := filepath.Abs(filepath.Join(base, id))
		return abs
	}
	for _, id := range []string{"empty", "stale"} {
		p, _ := s.Get(id)
		if p.UserDataDir != wantDerived(id) {
			t.Errorf("%s: UserDataDir = %q, want healed %q", id, p.UserDataDir, wantDerived(id))
		}
	}
	p, _ := s.Get("custom")
	if p.UserDataDir != customDir {
		t.Errorf("custom: existing user-specified dir was overwritten: %q", p.UserDataDir)
	}
}

// A profile can be on the right version and still carry a wrong-shaped UA:
// everything written before we knew about Chrome's UA reduction quotes the full
// four-part version. Because the version matches, the drift check above never
// fires, so the UA heal has to stand on its own.
// profiles.json is the file a user is most likely to open in an editor to check
// something. Saving it from Notepad adds a UTF-8 BOM, which encoding/json
// rejects — and before this was handled that meant the app would not start.
func TestLoadToleratesBOM(t *testing.T) {
	withKernelVersion(t, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	writeProfilesFile(t, path, map[string]*model.Profile{
		"p1": {ID: "p1", Name: "kept"},
	})
	plain, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte{0xEF, 0xBB, 0xBF}, plain...), 0644); err != nil {
		t.Fatal(err)
	}

	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatalf("a BOM should be tolerated, got: %v", err)
	}
	if p, ok := s.Get("p1"); !ok || p.Name != "kept" {
		t.Fatalf("profile behind the BOM was not read: %+v", p)
	}
}

func TestLoadHealsFullVersionLeakedIntoUA(t *testing.T) {
	withKernelVersion(t, "150.0.7000.99")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	writeProfilesFile(t, path, map[string]*model.Profile{
		"current": {
			ID:                 "current",
			UserAgent:          "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.0.7000.99 Safari/537.36",
			BrowserVersion:     "150",
			BrowserFullVersion: "150.0.7000.99",
		},
	})

	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.Get("current")
	if !strings.Contains(p.UserAgent, "Chrome/150.0.0.0") {
		t.Fatalf("UA not reduced: %q", p.UserAgent)
	}
	if strings.Contains(p.UserAgent, "150.0.7000.99") {
		t.Fatalf("UA still leaks the four-part version: %q", p.UserAgent)
	}
	// The client hints must keep the full version — only the UA is reduced.
	if p.BrowserFullVersion != "150.0.7000.99" {
		t.Fatalf("BrowserFullVersion damaged: %q", p.BrowserFullVersion)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "Chrome/150.0.0.0") {
		t.Fatal("healed UA was not written back to disk")
	}
}

func TestLoadHealsVersionDriftAfterKernelUpgrade(t *testing.T) {
	withKernelVersion(t, "150.0.7000.99")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	writeProfilesFile(t, path, map[string]*model.Profile{
		"old": {
			ID:                 "old",
			UserAgent:          "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.6261.128 Safari/537.36",
			BrowserVersion:     "122",
			BrowserFullVersion: "122.0.6261.128",
		},
	})

	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.Get("old")
	if p.BrowserFullVersion != "150.0.7000.99" || p.BrowserVersion != "150" {
		t.Fatalf("version not healed: major=%q full=%q", p.BrowserVersion, p.BrowserFullVersion)
	}
	// The UA gets the reduced version; the full one lives in the client hints.
	if !strings.Contains(p.UserAgent, "Chrome/150.0.0.0") || strings.Contains(p.UserAgent, "122") {
		t.Fatalf("UA not rewritten: %q", p.UserAgent)
	}

	// The heal must be persisted, not just in-memory.
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "150.0.7000.99") {
		t.Fatal("healed version was not written back to disk")
	}
}

func TestLoadHealsRestoreTabsAndLegacyStartURL(t *testing.T) {
	withKernelVersion(t, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	// Hand-written JSON: "old" predates the restoreTabs field entirely, while
	// "optedOut" has it explicitly false and must stay that way.
	raw := `{
      "old":      {"id":"old","startUrl":"https://abrahamjuliot.github.io/creepjs/"},
      "optedOut": {"id":"optedOut","restoreTabs":false,"startUrl":"https://example.com"}
    }`
	if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}

	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	old, _ := s.Get("old")
	if !old.RestoreTabs {
		t.Error("a profile without the field should adopt the new default (true)")
	}
	if old.StartURL != "" {
		t.Errorf("legacy default start page not cleared: %q", old.StartURL)
	}

	opted, _ := s.Get("optedOut")
	if opted.RestoreTabs {
		t.Error("an explicit false must not be overwritten by the default")
	}
	if opted.StartURL != "https://example.com" {
		t.Errorf("a user-chosen start URL was modified: %q", opted.StartURL)
	}

	// The heal must be persisted, not just applied in memory.
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "creepjs") {
		t.Error("legacy start URL still on disk after heal")
	}
}

// The list order used to be Go map iteration order — reshuffled on every
// read, which the UI showed as rows jumping around after each launch/refresh.
func TestListOrderIsStableAndAppendsNewProfiles(t *testing.T) {
	withKernelVersion(t, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"c", "a", "b"} {
		if err := s.Put(&model.Profile{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"c", "a", "b"} // insertion order, not alphabetical
	for round := 0; round < 5; round++ {
		got := s.List()
		for i, p := range got {
			if p.ID != want[i] {
				t.Fatalf("round %d: order = %v, want %v", round, ids(got), want)
			}
		}
	}
	// Order must survive a reload too.
	s2, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range s2.List() {
		if p.ID != want[i] {
			t.Fatalf("after reload: order = %v, want %v", ids(s2.List()), want)
		}
	}
}

func TestReorderPersistsAcrossReload(t *testing.T) {
	withKernelVersion(t, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c"} {
		if err := s.Put(&model.Profile{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Reorder([]string{"b", "c", "a"}); err != nil {
		t.Fatalf("Reorder: %v", err)
	}
	s2, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"b", "c", "a"}
	for i, p := range s2.List() {
		if p.ID != want[i] {
			t.Fatalf("after reload: order = %v, want %v", ids(s2.List()), want)
		}
	}
	// Unknown IDs are ignored, not an error.
	if err := s2.Reorder([]string{"nope", "b", "a", "c"}); err != nil {
		t.Fatalf("Reorder with unknown id: %v", err)
	}
}

// Profiles written before sortOrder existed carry no such key. They must get
// deterministic positions (by Name, then ID) rather than all tying at 0.
func TestLoadAssignsSortOrderToLegacyProfiles(t *testing.T) {
	withKernelVersion(t, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	raw := `{
	  "z1": {"id":"z1","name":"zeta"},
	  "a1": {"id":"a1","name":"alpha"},
	  "m1": {"id":"m1","name":"mid","sortOrder":1}
	}`
	if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	// m1 keeps its explicit order; the legacy pair sorts alphabetically after it.
	want := []string{"m1", "a1", "z1"}
	for i, p := range s.List() {
		if p.ID != want[i] {
			t.Fatalf("order = %v, want %v", ids(s.List()), want)
		}
	}
	// The migration must be persisted, so it runs once, not on every start.
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"sortOrder": 2`) || !strings.Contains(string(b), `"sortOrder": 3`) {
		t.Fatalf("assigned sortOrder not written back: %s", b)
	}
}

func ids(ps []*model.Profile) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.ID
	}
	return out
}

func TestLoadSkipsVersionHealWhenKernelUnknown(t *testing.T) {
	withKernelVersion(t, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	writeProfilesFile(t, path, map[string]*model.Profile{
		"p": {ID: "p", UserAgent: "Chrome/122.0.6261.128", BrowserVersion: "122", BrowserFullVersion: "122.0.6261.128"},
	})
	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.Get("p")
	if p.BrowserFullVersion != "122.0.6261.128" {
		t.Fatalf("version must stay untouched when kernel version is unknown, got %q", p.BrowserFullVersion)
	}
}

// An empty WebRTC mode meant "use Chromium's default", which gathers UDP
// candidates and exposes the host IP past any proxy. The UI no longer offers
// that choice, so stored blanks must be healed rather than left on the leaky
// setting — a profile that silently leaks is worse than one that fails loudly.
func TestLoadHealsLeakyWebRTCMode(t *testing.T) {
	withKernelVersion(t, "151.0.7922.71")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	// Empty means Chromium's default, which leaks past the profile's proxy;
	// an unknown value could be anything. Both must land on the safe side.
	if err := os.WriteFile(path, []byte(`{"a":{"id":"a","name":"A","webrtcMode":""},`+
		`"b":{"id":"b","name":"B","webrtcMode":"nonsense"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := s.Get("a")
	if !ok {
		t.Fatal("profile a missing")
	}
	if p.WebRTCMode != "disable" {
		t.Errorf("WebRTCMode = %q, want it healed to disable", p.WebRTCMode)
	}
	b, _ := s.Get("b")
	if b.WebRTCMode != "disable" {
		t.Errorf("unknown mode = %q, want healed to disable", b.WebRTCMode)
	}

	// And the repair must survive a reload, i.e. it was written back.
	s2, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	p2, _ := s2.Get("a")
	if p2.WebRTCMode != "disable" {
		t.Errorf("after reload WebRTCMode = %q, want disable persisted", p2.WebRTCMode)
	}
}

// An explicit choice must not be overwritten by the healing.
func TestLoadKeepsExplicitWebRTCMode(t *testing.T) {
	withKernelVersion(t, "151.0.7922.71")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	if err := os.WriteFile(path, []byte(`{"a":{"id":"a","name":"A","webrtcMode":"direct"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.Get("a")
	if p.WebRTCMode != "direct" {
		t.Errorf("WebRTCMode = %q, want the explicit direct kept", p.WebRTCMode)
	}
}

// Editing a proxy in the pool changes its URL, and profiles store that URL
// rather than the pool entry's ID — so without this rewrite they keep pointing
// at (and launching through) the address the user just replaced.
func TestRewriteProxyURLRepointsOnlyMatchingProfiles(t *testing.T) {
	withKernelVersion(t, "151.0.7922.71")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	const old = "http://bob:pw@1.2.3.4:8080"
	writeProfilesFile(t, path, map[string]*model.Profile{
		"a": {ID: "a", Name: "A", Proxy: old},
		"b": {ID: "b", Name: "B", Proxy: old},
		"c": {ID: "c", Name: "C", Proxy: "socks5://9.9.9.9:1080"},
		"d": {ID: "d", Name: "D"},
	})
	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}

	const next = "http://bob:pw@5.6.7.8:9090"
	changed, err := s.RewriteProxyURL(old, next)
	if err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if len(changed) != 2 || changed[0] != "a" || changed[1] != "b" {
		t.Fatalf("changed = %v, want [a b]", changed)
	}
	if p, _ := s.Get("c"); p.Proxy != "socks5://9.9.9.9:1080" {
		t.Errorf("unrelated profile was rewritten: %q", p.Proxy)
	}
	if p, _ := s.Get("d"); p.Proxy != "" {
		t.Errorf("proxy-less profile was given one: %q", p.Proxy)
	}

	// The point of the exercise is what the next launch reads off disk.
	s2, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if p, _ := s2.Get(id); p.Proxy != next {
			t.Errorf("after reload profile %s proxy = %q, want %q", id, p.Proxy, next)
		}
	}
}

// Renaming a proxy leaves its URL alone; nothing should be touched, and in
// particular an empty old URL must not sweep up every proxy-less profile.
func TestRewriteProxyURLNoopCases(t *testing.T) {
	withKernelVersion(t, "151.0.7922.71")
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	writeProfilesFile(t, path, map[string]*model.Profile{
		"a": {ID: "a", Name: "A", Proxy: "http://1.2.3.4:8080"},
		"b": {ID: "b", Name: "B"},
	})
	s, err := NewStore(path, filepath.Join(dir, "user-data"))
	if err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct{ old, next string }{
		"url unchanged": {"http://1.2.3.4:8080", "http://1.2.3.4:8080"},
		"empty old url": {"", "http://5.6.7.8:9090"},
	} {
		changed, err := s.RewriteProxyURL(c.old, c.next)
		if err != nil || len(changed) != 0 {
			t.Errorf("%s: changed = %v, err = %v, want no changes", name, changed, err)
		}
	}
	if p, _ := s.Get("a"); p.Proxy != "http://1.2.3.4:8080" {
		t.Errorf("proxy = %q, want unchanged", p.Proxy)
	}
	if p, _ := s.Get("b"); p.Proxy != "" {
		t.Errorf("proxy-less profile picked up a URL: %q", p.Proxy)
	}
}
