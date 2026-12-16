package proxypool

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"sync"

	"github.com/ghostmask/ghostmask/internal/fsutil"
	"github.com/ghostmask/ghostmask/internal/model"
	"github.com/ghostmask/ghostmask/internal/secretstore"
)

type Store struct {
	mu   sync.Mutex
	path string
	data map[string]*model.Proxy
	// key encrypts the file at rest; nil means plaintext. Proxy URLs embed
	// user:pass credentials, so this file is worth covering too.
	key []byte
}

func NewStore(path string) (*Store, error) { return NewStoreWithKey(path, nil) }

// NewStoreWithKey opens the store, decrypting with key when the file is
// encrypted. A nil key reads plaintext only.
func NewStoreWithKey(path string, key []byte) (*Store, error) {
	s := &Store{path: path, data: map[string]*model.Proxy{}, key: key}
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
			return nil, errors.New("proxies.json is encrypted; unlock with the access password first")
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
	return s, nil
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

func (s *Store) save() error {
	b, err := s.encode(s.key)
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(s.path, b, 0644); err != nil {
		return err
	}
	// A copy left by an unfinished Rekey is now older than the file.
	return fsutil.DiscardStaged(s.path)
}

func (s *Store) List() []*model.Proxy {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*model.Proxy, 0, len(s.data))
	for _, p := range s.data {
		out = append(out, p)
	}
	return out
}

func (s *Store) Get(id string) (*model.Proxy, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.data[id]
	return p, ok
}

func (s *Store) Put(p *model.Proxy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[p.ID] = p
	return s.save()
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, id)
	return s.save()
}
