package proxypool

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ghostmask/ghostmask/internal/model"
)

func TestPutGetDeleteRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxies.json")
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(&model.Proxy{ID: "px1", URL: "http://user:pass@host:8080"}); err != nil {
		t.Fatalf("Put: %v", err)
	}

	s2, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := s2.Get("px1")
	if !ok || p.URL != "http://user:pass@host:8080" {
		t.Fatalf("proxy lost or mangled across reload: %+v ok=%v", p, ok)
	}

	if err := s2.Delete("px1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	s3, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s3.Get("px1"); ok {
		t.Fatal("deleted proxy came back after reload")
	}
}

func TestNewStoreCorruptJSONFailsInsteadOfWiping(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxies.json")
	if err := os.WriteFile(path, []byte(`[not json`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path); err == nil {
		t.Fatal("corrupt JSON must surface an error, not silently reset the store")
	}
}
