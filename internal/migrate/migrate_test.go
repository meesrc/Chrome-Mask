package migrate

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ghostmask/ghostmask/internal/model"
)

func TestSealRoundTrip(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef") // 32-byte AES key
	s, err := sealWithPassphrase(key, "correct horse")
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if string(s.Ciphertext) == string(key) {
		t.Fatal("key appears in the bundle unencrypted")
	}
	got, err := openWithPassphrase(s, "correct horse")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if string(got) != string(key) {
		t.Fatalf("round trip mismatch: %q", got)
	}
}

func TestSealWrongPassphrase(t *testing.T) {
	s, err := sealWithPassphrase([]byte("secret-key-material-32-bytes!!!!"), "right")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openWithPassphrase(s, "wrong"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("expected ErrWrongPassphrase, got %v", err)
	}
}

// An empty passphrase is the "no password wanted" case: the key is stored
// as-is and opens without one. The round trip has to be lossless, because that
// key is what keeps the logins working on the far machine.
func TestEmptyPassphraseStoresThePlainKey(t *testing.T) {
	key := []byte("32-byte-master-key-material-xxxx")

	s, err := sealWithPassphrase(key, "")
	if err != nil {
		t.Fatalf("empty passphrase should be allowed: %v", err)
	}
	if s.encrypted() {
		t.Fatal("no passphrase should mean no ciphertext")
	}
	if len(s.Ciphertext) != 0 || len(s.Salt) != 0 {
		t.Fatalf("encrypted fields should be empty: %+v", s)
	}

	got, err := openWithPassphrase(s, "")
	if err != nil {
		t.Fatalf("open without passphrase: %v", err)
	}
	if string(got) != string(key) {
		t.Fatalf("key did not survive: got %q want %q", got, key)
	}
	// A passphrase supplied against an unencrypted entry is simply ignored;
	// there was never anything to check it against.
	if got, err := openWithPassphrase(s, "irrelevant"); err != nil || string(got) != string(key) {
		t.Fatalf("a passphrase must not break an unencrypted entry: %v / %q", err, got)
	}
}

// Opening an encrypted entry with no passphrase must say "give me one", not
// "your password is wrong" — the UI shows different things for each.
func TestEncryptedEntryWithoutPassphraseAsksForOne(t *testing.T) {
	s, err := sealWithPassphrase([]byte("secret"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	if !s.encrypted() {
		t.Fatal("a passphrase should produce ciphertext")
	}
	if _, err := openWithPassphrase(s, ""); !errors.Is(err, ErrPassphraseRequired) {
		t.Fatalf("err = %v, want ErrPassphraseRequired", err)
	}
	if _, err := openWithPassphrase(s, "wrong"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("err = %v, want ErrWrongPassphrase", err)
	}
}

// writeLocalStateWithKey builds a Local State like Chromium's, sealing rawKey
// with this machine's DPAPI.
func writeLocalStateWithKey(t *testing.T, dir string, rawKey []byte, extra map[string]any) {
	t.Helper()
	sealedKey, err := dpapiProtect(rawKey)
	if err != nil {
		t.Skipf("DPAPI unavailable: %v", err)
	}
	blob := append([]byte(dpapiPrefix), sealedKey...)
	ls := map[string]any{
		"os_crypt": map[string]any{
			"encrypted_key": base64.StdEncoding.EncodeToString(blob),
		},
	}
	for k, v := range extra {
		ls[k] = v
	}
	b, _ := json.Marshal(ls)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Local State"), b, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestReadWriteMasterKeyPreservesOtherSettings(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI is Windows-only")
	}
	dir := t.TempDir()
	key := []byte("aaaaaaaaaaaaaaaabbbbbbbbbbbbbbbb")
	writeLocalStateWithKey(t, dir, key, map[string]any{
		"browser": map[string]any{"window_placement": "keep me"},
	})

	got, err := readMasterKey(dir)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != string(key) {
		t.Fatalf("key mismatch: %q", got)
	}

	newKey := []byte("ccccccccccccccccdddddddddddddddd")
	if err := writeMasterKey(dir, newKey); err != nil {
		t.Fatalf("write: %v", err)
	}
	back, err := readMasterKey(dir)
	if err != nil || string(back) != string(newKey) {
		t.Fatalf("rewritten key = %q, %v", back, err)
	}
	// Unrelated Local State content must survive the rewrite.
	b, _ := os.ReadFile(filepath.Join(dir, "Local State"))
	var ls map[string]any
	if err := json.Unmarshal(b, &ls); err != nil {
		t.Fatal(err)
	}
	br, ok := ls["browser"].(map[string]any)
	if !ok || br["window_placement"] != "keep me" {
		t.Fatalf("unrelated settings were dropped: %s", b)
	}
}

func TestReadMasterKeyNoKeyYet(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Local State"), []byte(`{"os_crypt":{}}`), 0644); err != nil {
		t.Fatal(err)
	}
	key, err := readMasterKey(dir)
	if err != nil {
		t.Fatalf("a profile with no key yet is not an error: %v", err)
	}
	if key != nil {
		t.Fatalf("expected nil key, got %q", key)
	}
}

// TestExportImportSurvivesDeviceChange is the point of the package: after a
// bundle round-trip into a *different* user-data root — with the original
// profile directory gone, as on a new machine — the profile's cookie master key
// is byte-identical, which is what keeps every logged-in session working.
func TestExportImportSurvivesDeviceChange(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI is Windows-only")
	}
	srcRoot := t.TempDir()
	prof := &model.Profile{ID: "p1", Name: "账号A"}
	srcDir := filepath.Join(srcRoot, prof.ID)
	prof.UserDataDir = srcDir

	origKey := []byte("11112222333344445555666677778888")
	writeLocalStateWithKey(t, srcDir, origKey, nil)
	// Stand in for the encrypted browser state that must ride along.
	defDir := filepath.Join(srcDir, "Default")
	if err := os.MkdirAll(defDir, 0755); err != nil {
		t.Fatal(err)
	}
	cookieBytes := []byte("v10-encrypted-cookie-rows")
	if err := os.WriteFile(filepath.Join(defDir, "Cookies"), cookieBytes, 0644); err != nil {
		t.Fatal(err)
	}
	// A cache directory that must NOT bloat the bundle.
	if err := os.MkdirAll(filepath.Join(defDir, "Cache"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defDir, "Cache", "big.bin"), make([]byte, 4096), 0644); err != nil {
		t.Fatal(err)
	}

	bundle := filepath.Join(t.TempDir(), "bundle.cmbundle")
	if err := Export(ExportOptions{
		UserDataRoot: srcRoot,
		Profiles:     []*model.Profile{prof},
		Passphrase:   "pass phrase",
		Dest:         bundle,
	}); err != nil {
		t.Fatalf("export: %v", err)
	}

	// Simulate the new machine: a fresh root, nothing from the old one.
	dstRoot := t.TempDir()
	res, err := Import(bundle, dstRoot, "pass phrase")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.KeysRestored != 1 || res.KeysMissing != 0 {
		t.Fatalf("keys restored=%d missing=%d, want 1/0", res.KeysRestored, res.KeysMissing)
	}
	if len(res.Profiles) != 1 || res.Profiles[0].Name != "账号A" {
		t.Fatalf("profile did not come through: %+v", res.Profiles)
	}

	dstDir := filepath.Join(dstRoot, prof.ID)
	if res.Profiles[0].UserDataDir != mustAbs(dstDir) {
		t.Fatalf("UserDataDir not repointed at this machine: %s", res.Profiles[0].UserDataDir)
	}
	// The whole point: same key, so the copied cookie rows stay decryptable.
	gotKey, err := readMasterKey(dstDir)
	if err != nil {
		t.Fatalf("read migrated key: %v", err)
	}
	if string(gotKey) != string(origKey) {
		t.Fatalf("master key changed across migration: %q vs %q", gotKey, origKey)
	}
	got, err := os.ReadFile(filepath.Join(dstDir, "Default", "Cookies"))
	if err != nil || string(got) != string(cookieBytes) {
		t.Fatalf("cookie DB did not survive: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "Default", "Cache", "big.bin")); err == nil {
		t.Fatal("cache was included in the bundle; it should be skipped")
	}
}

// The no-password flow end to end: export with no passphrase, import with no
// passphrase, and the master key still has to arrive intact — otherwise the
// migrated profile loses exactly the logins the bundle exists to carry.
func TestExportImportWithoutAPassphrase(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI is Windows-only")
	}
	srcRoot := t.TempDir()
	prof := &model.Profile{ID: "p1", Name: "无密码"}
	srcDir := filepath.Join(srcRoot, prof.ID)
	prof.UserDataDir = srcDir

	origKey := []byte("11112222333344445555666677778888")
	writeLocalStateWithKey(t, srcDir, origKey, nil)

	bundle := filepath.Join(t.TempDir(), "plain.cmbundle")
	if err := Export(ExportOptions{
		UserDataRoot: srcRoot,
		Profiles:     []*model.Profile{prof},
		Passphrase:   "",
		Dest:         bundle,
	}); err != nil {
		t.Fatalf("export without a passphrase should work: %v", err)
	}

	dstRoot := t.TempDir()
	res, err := Import(bundle, dstRoot, "")
	if err != nil {
		t.Fatalf("import without a passphrase should work: %v", err)
	}
	if res.KeysRestored != 1 {
		t.Fatalf("keys restored = %d, want 1", res.KeysRestored)
	}
	gotKey, err := readMasterKey(filepath.Join(dstRoot, prof.ID))
	if err != nil {
		t.Fatalf("read migrated key: %v", err)
	}
	if string(gotKey) != string(origKey) {
		t.Fatalf("master key changed: %q vs %q", gotKey, origKey)
	}

	// Such a bundle opens for anyone; a passphrase offered against it is
	// ignored rather than treated as wrong.
	if _, err := Import(bundle, t.TempDir(), "unnecessary"); err != nil {
		t.Fatalf("a passphrase must not break an unencrypted bundle: %v", err)
	}
}

// Importing an encrypted bundle with nothing typed must ask for the password
// rather than report a wrong one — the UI shows a different message for each.
func TestImportEncryptedBundleWithoutPassphraseAsksForOne(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI is Windows-only")
	}
	srcRoot := t.TempDir()
	prof := &model.Profile{ID: "p1", Name: "A"}
	srcDir := filepath.Join(srcRoot, prof.ID)
	prof.UserDataDir = srcDir
	writeLocalStateWithKey(t, srcDir, []byte("11112222333344445555666677778888"), nil)

	bundle := filepath.Join(t.TempDir(), "sealed.cmbundle")
	if err := Export(ExportOptions{UserDataRoot: srcRoot, Profiles: []*model.Profile{prof}, Passphrase: "pw", Dest: bundle}); err != nil {
		t.Fatal(err)
	}

	dstRoot := t.TempDir()
	if _, err := Import(bundle, dstRoot, ""); !errors.Is(err, ErrPassphraseRequired) {
		t.Fatalf("err = %v, want ErrPassphraseRequired", err)
	}
	entries, err := os.ReadDir(dstRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("nothing should be written before the passphrase is known, found %d", len(entries))
	}
}

func TestImportWrongPassphraseWritesNothing(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI is Windows-only")
	}
	srcRoot := t.TempDir()
	prof := &model.Profile{ID: "p1", Name: "A"}
	srcDir := filepath.Join(srcRoot, prof.ID)
	prof.UserDataDir = srcDir
	writeLocalStateWithKey(t, srcDir, []byte("11112222333344445555666677778888"), nil)

	bundle := filepath.Join(t.TempDir(), "b.cmbundle")
	if err := Export(ExportOptions{UserDataRoot: srcRoot, Profiles: []*model.Profile{prof}, Passphrase: "right", Dest: bundle}); err != nil {
		t.Fatal(err)
	}

	dstRoot := t.TempDir()
	if _, err := Import(bundle, dstRoot, "wrong"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("expected ErrWrongPassphrase, got %v", err)
	}
	entries, err := os.ReadDir(dstRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("a failed import must not leave files behind, found %d", len(entries))
	}
}

// TestRealProfileRoundTrip runs the migration against a profile that the actual
// kernel produced, rather than a synthesized one — the DPAPI blob, the SQLite
// state and the file layout are all real. Point CM_E2E_PROFILE at a
// chrome-mask-data/user-data/<id> directory (browser closed) to enable it:
//
//	CM_E2E_PROFILE=...\user-data\mig-test-001 go test ./internal/migrate/ -run RealProfile -v
func TestRealProfileRoundTrip(t *testing.T) {
	src := os.Getenv("CM_E2E_PROFILE")
	if src == "" {
		t.Skip("set CM_E2E_PROFILE to a real profile dir to run this")
	}
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI is Windows-only")
	}
	root := filepath.Dir(src)
	id := filepath.Base(src)

	keyBefore, err := readMasterKey(src)
	if err != nil {
		t.Fatalf("read real profile key: %v", err)
	}
	if len(keyBefore) == 0 {
		t.Fatal("real profile has no master key; launch the browser on it first")
	}
	t.Logf("real master key length: %d bytes", len(keyBefore))

	digest := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			return "MISSING"
		}
		s := sha256.Sum256(b)
		return hex.EncodeToString(s[:])
	}
	loginBefore := digest(filepath.Join(src, "Default", "Login Data"))
	histBefore := digest(filepath.Join(src, "Default", "History"))

	bundle := filepath.Join(t.TempDir(), "real.cmbundle")
	prof := &model.Profile{ID: id, Name: "real", UserDataDir: src}
	if err := Export(ExportOptions{
		UserDataRoot: root, Profiles: []*model.Profile{prof},
		Passphrase: "e2e-pass", Dest: bundle,
	}); err != nil {
		t.Fatalf("export: %v", err)
	}
	if st, err := os.Stat(bundle); err == nil {
		t.Logf("bundle size: %.2f MB", float64(st.Size())/1048576)
	}

	// A brand-new root stands in for the target machine.
	dst := t.TempDir()
	res, err := Import(bundle, dst, "e2e-pass")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.KeysRestored != 1 {
		t.Fatalf("keys restored = %d, want 1", res.KeysRestored)
	}

	newDir := filepath.Join(dst, id)
	keyAfter, err := readMasterKey(newDir)
	if err != nil {
		t.Fatalf("read migrated key: %v", err)
	}
	if string(keyAfter) != string(keyBefore) {
		t.Fatal("master key changed across migration — cookies would be unreadable")
	}
	if got := digest(filepath.Join(newDir, "Default", "Login Data")); got != loginBefore {
		t.Fatalf("Login Data changed: %s vs %s", got, loginBefore)
	}
	if got := digest(filepath.Join(newDir, "Default", "History")); got != histBefore {
		t.Fatalf("History changed: %s vs %s", got, histBefore)
	}
	t.Log("real profile: key identical, encrypted state byte-for-byte intact")
}

func TestImportRejectsNonBundle(t *testing.T) {
	p := filepath.Join(t.TempDir(), "notabundle.zip")
	// A valid zip with no manifest.
	if err := os.WriteFile(p, []byte("PK\x03\x04 not really"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(p, t.TempDir(), "x"); err == nil {
		t.Fatal("expected an error for a non-bundle file")
	}
}
