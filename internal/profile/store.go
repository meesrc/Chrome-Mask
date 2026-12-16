package profile

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"

	"github.com/ghostmask/ghostmask/internal/fingerprint"
	"github.com/ghostmask/ghostmask/internal/fsutil"
	"github.com/ghostmask/ghostmask/internal/model"
	"github.com/ghostmask/ghostmask/internal/secretstore"
)

var uaChromeVersionRe = regexp.MustCompile(`Chrome/[\d.]+`)

// legacyDefaultStartURL was the generator's built-in start page. It opened on
// every launch, which is noise for normal browsing and advertises what the
// profile is for, so it is cleared on load.
const legacyDefaultStartURL = "https://abrahamjuliot.github.io/creepjs/"

type Store struct {
	mu          sync.Mutex
	path        string
	userDataDir string
	data        map[string]*model.Profile
	// key encrypts the file at rest. nil means plaintext (no access password).
	// Profiles carry account/password/2FA fields, so this is the file that most
	// warrants it.
	key []byte
}

// Rekey switches the file between plaintext (nil key) and encrypted, together
// with whatever commit does. The re-encrypted copy is staged first and only
// replaces the file once commit has succeeded, so an interruption leaves the
// file readable with whichever password is in force — see fsutil's staged
// files, and App.rekey for the recovery side.
//
// The lock is held throughout: a concurrent Put landing between staging and
// promotion would otherwise be overwritten by the older staged copy.
func (s *Store) Rekey(key []byte, commit func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.encode(key)
	if err != nil {
		return err
	}
	if err := fsutil.WriteStaged(s.path, b, 0644); err != nil {
		return err
	}
	if err := commit(); err != nil {
		_ = fsutil.DiscardStaged(s.path)
		return err
	}
	// Committed: the new key is the right one from here on, even if the move
	// below fails. In that case the staged copy stays for the next start, and
	// any save before then writes the file itself and drops the copy.
	s.key = key
	if err := fsutil.PromoteStaged(s.path); err != nil {
		log.Printf("rekey %s: staged copy not moved into place yet: %v", s.path, err)
	}
	return nil
}

func (s *Store) encode(key []byte) ([]byte, error) {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil || key == nil {
		return b, err
	}
	return secretstore.Encrypt(b, key)
}

// NewStore opens the profiles JSON at `path` and uses `userDataDir` as the
// base directory under which each profile's Chrome user-data folder lives
// by default. On load, UserDataDir is healed only when empty or pointing at
// a non-existent directory — this preserves user-specified custom paths
// while auto-repairing stale absolute paths (e.g. from a renamed project).
func NewStore(path, userDataDir string) (*Store, error) {
	return NewStoreWithKey(path, userDataDir, nil)
}

// NewStoreWithKey opens the store, decrypting with key when the file is
// encrypted. A nil key reads plaintext only.
func NewStoreWithKey(path, userDataDir string, key []byte) (*Store, error) {
	s := &Store{path: path, userDataDir: userDataDir, data: map[string]*model.Profile{}, key: key}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, err
	}
	// Before the encryption sniff: a BOM would also stop IsEncrypted from
	// recognising an envelope, sending an encrypted file down the plaintext path.
	raw = fsutil.TrimBOM(raw)
	b := raw
	if secretstore.IsEncrypted(raw) {
		if key == nil {
			return nil, errors.New("profiles.json is encrypted; unlock with the access password first")
		}
		if b, err = secretstore.Decrypt(raw, key); err != nil {
			return nil, err
		}
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &s.data); err != nil {
			return nil, err
		}
	}
	// Second pass over the decoded JSON: a plain bool can't distinguish "absent"
	// from "explicitly false", and profiles written before RestoreTabs existed
	// must pick up the new default rather than silently opting out of it.
	fieldsByID := map[string]map[string]json.RawMessage{}
	_ = json.Unmarshal(b, &fieldsByID)

	dirty := false
	// Profiles written before SortOrder existed all decode to 0, which List()
	// would otherwise tie-break arbitrarily against genuinely-first profiles.
	// Assign them stable positions after the highest explicit order, in
	// (Name, ID) order so the migration itself is deterministic.
	var unordered []*model.Profile
	maxOrder := 0
	for _, p := range s.data {
		if fields, ok := fieldsByID[p.ID]; ok {
			if _, present := fields["sortOrder"]; !present {
				unordered = append(unordered, p)
				continue
			}
		}
		if p.SortOrder > maxOrder {
			maxOrder = p.SortOrder
		}
	}
	sort.Slice(unordered, func(i, j int) bool {
		a, b := unordered[i], unordered[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	for _, p := range unordered {
		maxOrder++
		p.SortOrder = maxOrder
		dirty = true
	}
	for _, p := range s.data {
		if p.UserDataDir == "" || !pathExists(p.UserDataDir) {
			p.UserDataDir = s.userDataPathFor(p.ID)
		}
		if fields, ok := fieldsByID[p.ID]; ok {
			if _, present := fields["restoreTabs"]; !present {
				p.RestoreTabs = true
				dirty = true
			}
		}
		// Drop the fingerprint-test page we used to inject as the default start
		// URL. Matched exactly, so a URL the user actually chose is left alone
		// even if it happens to be the same site.
		if p.StartURL == legacyDefaultStartURL {
			p.StartURL = ""
			dirty = true
		}
		if healVersion(p) {
			dirty = true
		}
		// An empty WebRTC mode used to mean "leave Chromium's default alone",
		// which gathers UDP candidates and leaks the host IP past any proxy.
		// There is no longer a way to choose that in the UI, so heal the stored
		// blanks rather than leaving profiles silently on the leaky setting.
		if p.WebRTCMode != "disable" && p.WebRTCMode != "proxy" && p.WebRTCMode != "direct" {
			// Empty meant "Chromium's default", which leaks past any proxy.
			// Heal it rather than leave a stored value the UI cannot represent
			// — and heal it to the safe side, never to "direct".
			p.WebRTCMode = "disable"
			dirty = true
		}
	}
	if dirty {
		_ = s.save()
	}
	return s, nil
}

// healVersion brings the version a profile claims in line with the kernel in
// use, and reports whether it changed anything.
func healVersion(p *model.Profile) bool {
	changed := false
	// Version drift after a kernel change: detection sites flag "claimed vs
	// detected" mismatches (says 122, engine is 148). The version comes from the
	// kernel we launch, never from whatever Chrome the host has installed.
	if major, full := fingerprint.KernelVersion(); full != "" && p.BrowserFullVersion != full {
		p.BrowserVersion = major
		p.BrowserFullVersion = full
		changed = true
	}
	// The UA string is healed separately, because it can be wrong even when the
	// version is right: profiles written before we knew about Chrome's UA
	// reduction carry the full four-part version ("Chrome/148.0.7778.215"),
	// which no real Chrome sends and which the kernel would never produce.
	if want := fingerprint.UAVersion(p.BrowserFullVersion); want != "" && p.UserAgent != "" {
		if healed := uaChromeVersionRe.ReplaceAllString(p.UserAgent, "Chrome/"+want); healed != p.UserAgent {
			p.UserAgent = healed
			changed = true
		}
	}
	return changed
}

// SyncKernelVersion applies the current kernel version to every loaded profile.
// Loading does this too, but the kernel can also change while the app runs.
func (s *Store) SyncKernelVersion() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dirty := false
	for _, p := range s.data {
		if healVersion(p) {
			dirty = true
		}
	}
	if !dirty {
		return nil
	}
	return s.save()
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (s *Store) userDataPathFor(id string) string {
	abs, _ := filepath.Abs(filepath.Join(s.userDataDir, id))
	return abs
}

func (s *Store) save() error {
	b, err := s.encode(s.key)
	if err != nil {
		return err
	}
	// Atomic: profiles.json is the user's entire asset set — a kill mid-write
	// must not be able to corrupt it.
	if err := fsutil.WriteFileAtomic(s.path, b, 0644); err != nil {
		return err
	}
	// A copy left by an unfinished Rekey is now older than the file.
	return fsutil.DiscardStaged(s.path)
}

// List returns profiles in a stable order: SortOrder, then (Name, ID) as a
// tie-break. The underlying map iterates in random order per call — returned
// unsorted it reshuffles the UI list on every refresh (e.g. after a launch).
func (s *Store) List() []*model.Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*model.Profile, 0, len(s.data))
	for _, p := range s.data {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.SortOrder != b.SortOrder {
			return a.SortOrder < b.SortOrder
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return out
}

func (s *Store) Get(id string) (*model.Profile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.data[id]
	return p, ok
}

func (s *Store) Put(p *model.Profile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.UserDataDir == "" {
		p.UserDataDir = s.userDataPathFor(p.ID)
	}
	// New profiles append to the end of the list; updates keep their position.
	if _, exists := s.data[p.ID]; !exists && p.SortOrder == 0 {
		max := 0
		for _, q := range s.data {
			if q.SortOrder > max {
				max = q.SortOrder
			}
		}
		p.SortOrder = max + 1
	}
	s.data[p.ID] = p
	return s.save()
}

// RewriteProxyURL repoints every profile bound to oldURL at newURL and returns
// the IDs it changed, sorted.
//
// Profiles store the proxy URL itself, not the pool entry's ID (Profile.Proxy),
// so editing a pool entry is invisible to them without this: the window list
// would keep showing — and launching through — the address just replaced.
//
// Matching by URL is what the rest of the app already does (the edit modal's
// <select> and proxyLabel both key off it), so two pool entries sharing one URL
// are indistinguishable here and editing either repoints profiles bound to
// both. That is the accepted cost of URL-as-identity.
//
// One pass, one save — a per-profile Put would rewrite the whole JSON file once
// per match.
func (s *Store) RewriteProxyURL(oldURL, newURL string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if oldURL == "" || oldURL == newURL {
		return nil, nil
	}
	var changed []string
	for _, p := range s.data {
		if p.Proxy == oldURL {
			p.Proxy = newURL
			changed = append(changed, p.ID)
		}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	sort.Strings(changed)
	return changed, s.save()
}

// Reorder persists a new list order: each profile's SortOrder becomes its
// index in ids. IDs not in the store are ignored; profiles not mentioned keep
// their old SortOrder (the UI always sends the full list).
func (s *Store) Reorder(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i, id := range ids {
		if p, ok := s.data[id]; ok && p.SortOrder != i+1 {
			p.SortOrder = i + 1
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.save()
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, id)
	return s.save()
}
