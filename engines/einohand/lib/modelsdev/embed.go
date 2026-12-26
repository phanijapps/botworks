package modelsdev

import (
	"embed"
	"encoding/json"
	"fmt"
	"sync"
)

// The pin: the snapshot this binary was built with. It answers every
// question about a bundled model with no network, and is the snapshot a
// refreshed cache must be newer than to replace. Re-pinned only through
// `task catalog:bundle` — a reviewed commit that updates the constants
// the tests in pin_test.go assert.
//
//go:embed bundle/models.dev.json.gz bundle/meta.json
var bundleFS embed.FS

var (
	bundleOnce sync.Once
	bundleIdx  *Index
	bundleErr  error
)

// Bundled returns the pinned snapshot, decoded once on first use and
// verified against the digest recorded beside it. An error here means
// the binary itself is wrong: it is returned, never papered over with an
// empty snapshot.
func Bundled() (*Index, error) {
	bundleOnce.Do(func() {
		bundleIdx, bundleErr = readBundled(bundleFS)
	})
	return bundleIdx, bundleErr
}

func readBundled(fsys interface{ ReadFile(string) ([]byte, error) }) (*Index, error) {
	gz, err := fsys.ReadFile("bundle/models.dev.json.gz")
	if err != nil {
		return nil, fmt.Errorf("modelsdev: bundled snapshot: %w", err)
	}
	rawMeta, err := fsys.ReadFile("bundle/meta.json")
	if err != nil {
		return nil, fmt.Errorf("modelsdev: bundled provenance: %w", err)
	}
	var meta Meta
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		return nil, fmt.Errorf("modelsdev: bundled provenance: %w", err)
	}
	ix, err := ReadBundle(gz, meta)
	if err != nil {
		return nil, fmt.Errorf("modelsdev: bundled snapshot: %w", err)
	}
	return ix, nil
}
