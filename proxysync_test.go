package main

import (
	"os"
	"strings"
	"testing"

	"github.com/ghostmask/ghostmask/internal/logging"
	"github.com/ghostmask/ghostmask/internal/model"
)

// The bug this guards: profiles store the proxy URL, not the pool entry's ID,
// so editing a proxy used to leave every window pointing at the old address —
// the manage list showed it and the next launch used it.
func TestUpdateProxyPartsRepointsProfiles(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()

	px, err := app.AddProxyParts("old one", "http", "1.2.3.4:8080", "bob", "pw")
	if err != nil {
		t.Fatal(err)
	}
	used := &model.Profile{ID: "p1", Name: "uses it", Proxy: px.URL}
	other := &model.Profile{ID: "p2", Name: "elsewhere", Proxy: "socks5://9.9.9.9:1080"}
	for _, p := range []*model.Profile{used, other} {
		if err := app.store.Put(p); err != nil {
			t.Fatal(err)
		}
	}

	res, err := app.UpdateProxyParts(px.ID, "new one", "socks5", "5.6.7.8:9090", "alice", "pw2")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if res.Synced != 1 {
		t.Fatalf("synced = %d, want 1", res.Synced)
	}
	if res.Proxy.ID != px.ID {
		t.Errorf("proxy ID changed: %q -> %q", px.ID, res.Proxy.ID)
	}
	if p, _ := app.store.Get("p1"); p.Proxy != res.Proxy.URL {
		t.Errorf("profile proxy = %q, want the edited %q", p.Proxy, res.Proxy.URL)
	}
	if p, _ := app.store.Get("p2"); p.Proxy != "socks5://9.9.9.9:1080" {
		t.Errorf("unrelated profile was rewritten: %q", p.Proxy)
	}
}

// Editing only the remark must not report a sync that did not happen.
func TestUpdateProxyPartsRemarkOnlyTouchesNoProfiles(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()

	px, err := app.AddProxyParts("before", "http", "1.2.3.4:8080", "bob", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.store.Put(&model.Profile{ID: "p1", Proxy: px.URL}); err != nil {
		t.Fatal(err)
	}

	res, err := app.UpdateProxyParts(px.ID, "after", "http", "1.2.3.4:8080", "bob", "pw")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if res.Synced != 0 {
		t.Fatalf("synced = %d, want 0 for a rename", res.Synced)
	}
	if p, _ := app.store.Get("p1"); p.Proxy != px.URL {
		t.Errorf("profile proxy = %q, want unchanged %q", p.Proxy, px.URL)
	}
}

// Editing a proxy used to write the full new URL, password included, to
// chrome-mask.log. Driven through the real App with logging on.
func TestProxyPasswordNeverReachesTheLog(t *testing.T) {
	inTempWorkdir(t)
	app := NewApp()
	if err := app.SetLogEnabled(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logging.SetEnabled(false) })

	const oldPw, newPw = "OldPw-111", "NewPw-222"
	px, err := app.AddProxyParts("p", "http", "1.2.3.4:8080", "bob", oldPw)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.store.Put(&model.Profile{ID: "p1", Proxy: px.URL}); err != nil {
		t.Fatal(err)
	}
	res, err := app.UpdateProxyParts(px.ID, "p", "http", "5.6.7.8:9090", "bob", newPw)
	if err != nil || res.Synced != 1 {
		t.Fatalf("update: res=%+v err=%v", res, err)
	}
	app.JSLog("[unhandledrejection] failed for " + res.Proxy.URL)
	if _, err := app.AddProxy("", "http://bob:"+newPw+" x@h:1", ""); err == nil {
		t.Fatal("malformed URL was accepted")
	} else if strings.Contains(err.Error(), newPw) {
		t.Errorf("error text carries the password: %v", err)
	}
	if err := app.SetLogEnabled(false); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(logging.FileName)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "repointed 1 profile(s)") {
		t.Fatalf("the edit was not logged; the test proves nothing:\n%s", b)
	}
	for _, pw := range []string{oldPw, newPw} {
		if strings.Contains(string(b), pw) {
			t.Errorf("%q is in the log:\n%s", pw, b)
		}
	}
}
