package proxypool

import (
	"encoding/json"
	"errors"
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

// SetKey switches between plaintext and encrypted and rewrites the file now.
func (s *Store) SetKey(key []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.key = key
	return s.save()
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	if s.key != nil {
		if b, err = secretstore.Encrypt(b, s.key); err != nil {
			return err
		}
	}
	return fsutil.WriteFileAtomic(s.path, b, 0644)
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
