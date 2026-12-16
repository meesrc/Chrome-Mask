// Package migrate moves profiles between machines with their logins intact.
//
// Copying chrome-mask-data by hand already carries history, bookmarks and
// extensions, but NOT cookies or saved passwords: Chromium encrypts those with
// an AES key that Local State keeps sealed by Windows DPAPI, bound to the
// account that created it. On another machine that seal cannot be opened, so
// every login is silently lost.
//
// A bundle therefore carries the raw key alongside the profile data, encrypted
// with a user passphrase, and re-seals it with the *local* DPAPI on import.
// Nothing else about the profile needs rewriting — the cookie rows stay exactly
// as they were, because the key that decrypts them is the same key.
package migrate

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ghostmask/ghostmask/internal/model"
)

const (
	bundleVersion  = 1
	manifestName   = "manifest.json"
	profilesPrefix = "profiles/"
)

// skipDirs are regenerable caches. Excluding them is what keeps a bundle in the
// tens of MB instead of hundreds; Chromium rebuilds all of it on next launch.
var skipDirs = map[string]bool{
	"Cache": true, "Code Cache": true, "GPUCache": true, "ShaderCache": true,
	"GrShaderCache": true, "GraphiteDawnCache": true, "DawnCache": true,
	"DawnGraphiteCache": true, "DawnWebGPUCache": true,
	"Service Worker": true, "CacheStorage": true, "Application Cache": true,
	"component_crx_cache": true, "extensions_crx_cache": true,
	"BrowserMetrics": true, "Crashpad": true, "Safe Browsing": true,
	"optimization_guide_model_store": true, "segmentation_platform": true,
}

// Manifest describes a bundle. Keys are per profile because each profile has
// its own Local State and therefore its own master key.
type Manifest struct {
	Version  int                     `json:"version"`
	Profiles []*model.Profile        `json:"profiles"`
	Keys     map[string]*sealed      `json:"keys"`
	Proxies  map[string]*model.Proxy `json:"proxies,omitempty"`
}

// ExportOptions controls what Export writes.
type ExportOptions struct {
	UserDataRoot string           // chrome-mask-data/user-data
	Profiles     []*model.Profile // profiles to include
	Proxies      map[string]*model.Proxy
	Passphrase   string
	Dest         string
}

// Export writes a bundle containing the given profiles, their browser state,
// and their (re-sealable) master keys.
//
// An empty Passphrase writes the keys unencrypted — see the note in seal.go.
// The caller decides whether that is allowed; this layer only does as told.
func Export(opt ExportOptions) error {
	if len(opt.Profiles) == 0 {
		return errors.New("no profiles selected")
	}

	f, err := os.Create(opt.Dest)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)

	man := Manifest{Version: bundleVersion, Keys: map[string]*sealed{}, Proxies: opt.Proxies}

	for _, p := range opt.Profiles {
		man.Profiles = append(man.Profiles, p)
		dir := profileDir(opt.UserDataRoot, p)

		// A profile that has never been launched has no browser state yet;
		// exporting just its settings is still useful.
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		if key, err := readMasterKey(dir); err != nil {
			// Don't abort the whole export: the rest of the profile is still
			// worth carrying, and the user can re-login on the target.
			man.Keys[p.ID] = nil
		} else if len(key) > 0 {
			s, err := sealWithPassphrase(key, opt.Passphrase)
			if err != nil {
				zw.Close()
				return fmt.Errorf("seal key for %s: %w", p.Name, err)
			}
			man.Keys[p.ID] = s
		}
		if err := addDir(zw, dir, profilesPrefix+p.ID); err != nil {
			zw.Close()
			return fmt.Errorf("archive %s: %w", p.Name, err)
		}
	}

	mb, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		zw.Close()
		return err
	}
	w, err := zw.Create(manifestName)
	if err != nil {
		zw.Close()
		return err
	}
	if _, err := w.Write(mb); err != nil {
		zw.Close()
		return err
	}
	return zw.Close()
}

// ImportResult reports what came in, so the UI can be honest about which
// profiles kept their logins.
type ImportResult struct {
	Profiles     []*model.Profile        `json:"profiles"`
	Proxies      map[string]*model.Proxy `json:"proxies"`
	KeysRestored int                     `json:"keysRestored"`
	KeysMissing  int                     `json:"keysMissing"`
}

// Import unpacks a bundle into userDataRoot and re-seals each profile's master
// key with this machine's DPAPI. Returns the profiles for the caller to add to
// the store.
func Import(bundlePath, userDataRoot, passphrase string) (*ImportResult, error) {
	zr, err := zip.OpenReader(bundlePath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	var man Manifest
	found := false
	for _, f := range zr.File {
		if f.Name == manifestName {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			b, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(b, &man); err != nil {
				return nil, fmt.Errorf("parse manifest: %w", err)
			}
			found = true
			break
		}
	}
	if !found {
		return nil, errors.New("not a Chrome-Mask migration bundle (no manifest)")
	}
	if man.Version > bundleVersion {
		return nil, fmt.Errorf("bundle version %d is newer than this build supports", man.Version)
	}

	// Verify the passphrase before writing anything, so a typo doesn't leave a
	// half-imported profile behind. An unencrypted bundle needs no passphrase
	// and opens straight through, which is what makes the no-password flow work.
	for _, s := range man.Keys {
		if s == nil {
			continue
		}
		if _, err := openWithPassphrase(s, passphrase); err != nil {
			return nil, err
		}
		break
	}

	res := &ImportResult{Proxies: man.Proxies}
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, profilesPrefix) {
			continue
		}
		if err := extractOne(f, userDataRoot); err != nil {
			return nil, err
		}
	}

	for _, p := range man.Profiles {
		dir := filepath.Join(userDataRoot, p.ID)
		// Point the profile at this machine's layout; the exporting machine's
		// absolute path is meaningless here.
		p.UserDataDir = mustAbs(dir)
		res.Profiles = append(res.Profiles, p)

		s := man.Keys[p.ID]
		if s == nil {
			res.KeysMissing++
			continue
		}
		raw, err := openWithPassphrase(s, passphrase)
		if err != nil {
			return nil, err
		}
		if err := writeMasterKey(dir, raw); err != nil {
			return nil, fmt.Errorf("reseal key for %s: %w", p.Name, err)
		}
		res.KeysRestored++
	}
	return res, nil
}

func profileDir(root string, p *model.Profile) string {
	if p.UserDataDir != "" {
		return p.UserDataDir
	}
	return filepath.Join(root, p.ID)
}

func mustAbs(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

// addDir walks src into the archive under prefix, skipping cache directories
// and anything unreadable (a locked file must not fail the whole export).
func addDir(zw *zip.Writer, src, prefix string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entry: skip rather than abort
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return nil
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		f, oerr := os.Open(p)
		if oerr != nil {
			return nil // in use by a running browser: skip it
		}
		defer f.Close()
		w, cerr := zw.Create(prefix + "/" + filepath.ToSlash(rel))
		if cerr != nil {
			return cerr
		}
		_, werr := io.Copy(w, f)
		return werr
	})
}

// extractOne writes a single archive entry, refusing paths that would escape
// the destination (zip-slip).
func extractOne(f *zip.File, userDataRoot string) error {
	rel := strings.TrimPrefix(f.Name, profilesPrefix)
	if rel == "" || strings.HasSuffix(f.Name, "/") {
		return nil
	}
	clean := path.Clean(rel)
	if strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || clean == ".." {
		return fmt.Errorf("refusing entry outside destination: %s", f.Name)
	}
	dest := filepath.Join(userDataRoot, filepath.FromSlash(clean))
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, rc)
	return err
}
