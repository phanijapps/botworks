package modelsdev

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// CacheFileName is the refreshed snapshot's file: a derived cache under
// the daemon home's data directory, never configuration.
const CacheFileName = "model_catalog.json"

// CachePath is where a refresh caches its snapshot: <dataDir>/cache/.
func CachePath(dataDir string) string {
	return filepath.Join(dataDir, "cache", CacheFileName)
}

// cacheFile is the cache's envelope: the provenance beside the trimmed
// document it describes.
type cacheFile struct {
	Meta     Meta      `json:"meta"`
	Document *Document `json:"document"`
}

// SaveCache writes a fetched snapshot and its provenance atomically
// (a temporary file in the same directory, then rename), readable by
// its owner only — nothing in it is secret, but nothing needs it either.
func SaveCache(dataDir string, f Fetched) (string, error) {
	if f.Status != StatusFetched || f.Index == nil {
		return "", errors.New("modelsdev: nothing fetched to cache")
	}
	dir := filepath.Dir(CachePath(dataDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	raw, err := json.Marshal(cacheFile{Meta: f.Index.Meta(), Document: f.Index.Document()})
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "."+CacheFileName+".*.tmp")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after a successful rename
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), CachePath(dataDir)); err != nil {
		return "", err
	}
	return CachePath(dataDir), nil
}

// LoadCache reads the cached snapshot. An absent file is no cache
// (nil, nil). A file that does not match its own digest, or is not a
// document, is an error — the caller keeps the bundled snapshot.
func LoadCache(dataDir string) (*Index, error) {
	raw, err := os.ReadFile(CachePath(dataDir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var f cacheFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("%w: cache is not a snapshot file: %w", ErrInvalid, err)
	}
	if f.Document == nil {
		return nil, fmt.Errorf("%w: cache has no document", ErrInvalid)
	}
	canonical, err := Canonical(f.Document)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(canonical)
	if hex.EncodeToString(sum[:]) != f.Meta.SHA256 {
		return nil, fmt.Errorf("%w: cache document does not match its recorded digest", ErrDigest)
	}
	// The same validation as any other document: a hand-edited cache with
	// a null vendor or model must be refused, not panic at the first read.
	validated, err := ReadCanonical(canonical)
	if err != nil {
		return nil, err
	}
	vendors, models := validated.Count()
	if f.Meta.Vendors == 0 {
		f.Meta.Vendors, f.Meta.Models = vendors, models
	}
	return NewIndex(validated, f.Meta), nil
}

// Newest returns whichever of two snapshots was fetched later; nil is
// "none". Equal times keep a — the bundled pin is never displaced by a
// cache fetched at the very same moment.
func Newest(a, b *Index) *Index {
	if a == nil || a.Nil() {
		return b
	}
	if b == nil || b.Nil() {
		return a
	}
	ta, _ := ParseTime(a.Meta().FetchedAt)
	tb, _ := ParseTime(b.Meta().FetchedAt)
	if tb.After(ta) {
		return b
	}
	return a
}
