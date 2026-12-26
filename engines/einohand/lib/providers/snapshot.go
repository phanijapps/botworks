package providers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"zbot/engine/einohand/lib/modelsdev"
)

// The active model-metadata snapshot and the facts it lends a catalogued
// model. A snapshot answers "what is this model"; the provider's own
// listing answers "which models"; nothing here decides availability,
// locality or eligibility for routing.

// SnapshotFloor is the smallest context a cross-vendor match may lend:
// below it the input budget could not fit the reserve, and a model that
// runs today must never stop running because of a community row.
const SnapshotFloor = MinInputTokens + DefaultReserveTokens

// ErrCatalogDisabled — the operator set `model_catalog.url: ""`: there
// is no refresh operation to perform (the pin still answers).
var ErrCatalogDisabled = errors.New("providers: the model catalog refresh is disabled")

// CatalogStatus is what the listing and the refresh report about the
// active snapshot: its provenance, and — from a refresh — a note.
type CatalogStatus struct {
	Source         string `json:"source"`
	FetchedAt      string `json:"fetched_at"`
	LastCheckedAt  string `json:"last_checked_at,omitempty"`
	ETag           string `json:"etag,omitempty"`
	SHA256         string `json:"sha256"`
	Vendors        int    `json:"vendors"`
	Models         int    `json:"models"`
	Origin         string `json:"origin"` // bundled | refreshed
	RefreshEnabled bool   `json:"refresh_enabled"`
	Note           string `json:"note,omitempty"`
}

// The snapshot origins.
const (
	OriginBundled   = "bundled"
	OriginRefreshed = "refreshed"
	OriginNone      = "none" // no snapshot could be loaded (a broken pin)
)

// Metadata returns the active snapshot: the binary's pin, or a cache a
// refresh fetched later. Loaded once; a pin that fails its digest is a
// broken binary and reads as no snapshot (never as an empty one); a
// cache that fails its digest is ignored, named in LastError.
func (s *Store) Metadata() *modelsdev.Index {
	if s == nil {
		return nil
	}
	s.metaOnce.Do(func() {
		bundled, err := modelsdev.Bundled()
		if err != nil {
			s.setCatalogErr(fmt.Errorf("model catalog: %w", err))
			return
		}
		s.bundled = bundled
		if cached, err := modelsdev.LoadCache(s.dataDir); err != nil {
			s.setCatalogErr(fmt.Errorf("model catalog cache ignored: %w", err))
		} else if cached != nil {
			s.cached.Store(cached)
		}
		s.snapshot.Store(modelsdev.Newest(bundled, s.cached.Load()))
	})
	return s.snapshot.Load()
}

// activate makes a snapshot the active one. Callers own the rule that
// it must be the newest (a refresh never downgrades the pin). A change
// notifies the root's hook (daemon/boot re-reports the warnings that
// depend on the snapshot — catalog bindings, agent efforts).
func (s *Store) activate(ix *modelsdev.Index) {
	if ix == nil {
		return
	}
	before := s.snapshot.Load()
	s.snapshot.Store(ix)
	if fn := s.onSnapshotChange.Load(); fn != nil && before != ix {
		(*fn)()
	}
}

// SetOnSnapshotChange registers a callback run after the active snapshot
// changes (never under a lock). The root re-reports what the snapshot
// decides: a `catalog:` that names no vendor, an agent effort its pinned
// model does not list.
func (s *Store) SetOnSnapshotChange(fn func()) {
	s.onSnapshotChange.Store(&fn)
}

// CatalogError reports why no snapshot — or no cache — could be loaded
// (nil when healthy). The root logs it at mount: a broken pin must not
// be silent.
func (s *Store) CatalogError() error {
	if e := s.catalogErr.Load(); e != nil {
		return *e
	}
	return nil
}

func (s *Store) setCatalogErr(err error) {
	s.catalogErr.Store(&err)
}

// SetCatalogClient replaces the catalog's HTTP client — the boot test
// injects a counting one; it is never the provider client.
func (s *Store) SetCatalogClient(c *http.Client) {
	if c != nil {
		s.catalogClient.Store(c)
	}
}

// Binding resolves a configured provider's catalog binding against the
// active snapshot.
func (s *Store) Binding(p Provider) modelsdev.Binding {
	return s.Metadata().Bind(p.Catalog, p.BaseURL)
}

// Enrich returns the Catalog's read hook: every catalogued model gains
// the facts the active snapshot declares for it through its configured
// provider's binding. Only the Catalog* fields are written — never a
// provider-reported field, never a routing input.
func (s *Store) Enrich() func(provider string, m Model) Model {
	return func(provider string, m Model) Model {
		p, err := s.Lookup(provider)
		if err != nil {
			return m
		}
		return applySnapshot(m, s.Metadata().Lookup(s.Binding(p), m.ID, SnapshotFloor))
	}
}

// CatalogStatus reports the active snapshot. No snapshot reads as
// empty fields — the UI says so rather than guessing.
func (s *Store) CatalogStatus() CatalogStatus {
	ix := s.Metadata()
	if ix == nil {
		return CatalogStatus{Source: "none", Origin: OriginNone, RefreshEnabled: s.cfg.ModelCatalog.RefreshEnabled()}
	}
	meta := ix.Meta()
	st := CatalogStatus{Source: meta.Source, FetchedAt: meta.FetchedAt, LastCheckedAt: meta.LastCheckedAt, ETag: meta.ETag, SHA256: meta.SHA256, Vendors: meta.Vendors, Models: meta.Models, Origin: OriginBundled, RefreshEnabled: s.cfg.ModelCatalog.RefreshEnabled()}
	if meta.Source == "" {
		st.Source, st.Origin = "none", OriginNone
	}
	if c := s.cached.Load(); c != nil && c == ix {
		st.Origin = OriginRefreshed
	}
	if t := s.checked.Load(); t != nil {
		if last, ok := modelsdev.ParseTime(st.LastCheckedAt); !ok || t.After(last) {
			st.LastCheckedAt = t.UTC().Format(time.RFC3339)
		}
	}
	if st.Vendors == 0 || st.Models == 0 {
		st.Vendors, st.Models = ix.Len()
	}
	return st
}

// RefreshCatalog performs the one explicit request: GET the configured
// URL, and on success cache the trimmed snapshot under the home's data
// directory and make it active — unless the pin was fetched later, in
// which case the pin stays (never a downgrade). A 304 keeps everything
// and advances the last check. The cache's provenance records the check
// so it survives a restart. Failures are the catalog package's typed
// ones; the active snapshot never changes on a failure.
func (s *Store) RefreshCatalog(ctx context.Context) (CatalogStatus, error) {
	url := s.cfg.ModelCatalog.EffectiveURL()
	if url == "" {
		return s.CatalogStatus(), ErrCatalogDisabled
	}
	var etag string
	if active := s.Metadata(); active != nil {
		etag = active.Meta().ETag
	}
	now := time.Now()
	f, err := modelsdev.Fetch(ctx, s.catalogClient.Load(), url, etag, now)
	if err != nil {
		return s.CatalogStatus(), err
	}
	switch f.Status {
	case modelsdev.StatusNotModified:
		s.checked.Store(&f.CheckedAt)
		if cached := s.cached.Load(); cached != nil {
			meta := cached.Meta()
			meta.LastCheckedAt = f.CheckedAt.UTC().Format(time.RFC3339)
			if refreshed := modelsdev.NewIndex(cached.Document(), meta); refreshed != nil {
				if _, err := modelsdev.SaveCache(s.dataDir, modelsdev.Fetched{Status: modelsdev.StatusFetched, Index: refreshed}); err != nil {
					return s.CatalogStatus(), fmt.Errorf("model catalog cache: %w", err)
				}
				s.cached.Store(refreshed)
				if s.snapshot.Load() == cached {
					s.activate(refreshed)
				}
			}
		}
		st := s.CatalogStatus()
		st.Note = "not modified — the catalog still serves the fetched snapshot"
		return st, nil
	case modelsdev.StatusFetched:
		s.checked.Store(&f.CheckedAt)
		if _, err := modelsdev.SaveCache(s.dataDir, f); err != nil {
			return s.CatalogStatus(), fmt.Errorf("model catalog cache: %w", err)
		}
		s.cached.Store(f.Index)
		if s.bundled == nil || modelsdev.Newest(s.bundled, f.Index) == f.Index {
			s.activate(f.Index)
			return s.CatalogStatus(), nil
		}
		st := s.CatalogStatus()
		st.Note = "the fetched snapshot was fetched before the bundled one; the bundled one stays active"
		return st, nil
	}
	return s.CatalogStatus(), fmt.Errorf("model catalog: unknown refresh outcome %q", f.Status)
}

// applySnapshot copies a lookup's answer onto the model's Catalog*
// fields and nothing else.
func applySnapshot(m Model, r modelsdev.Result) Model {
	switch r.Scope {
	case modelsdev.ScopeBound:
		m.CatalogScope = modelsdev.ScopeBound
		m.CatalogContext = r.Context
		m.CatalogOutput = r.Output
		if r.Model != nil {
			m.CatalogChatCapability = snapshotChatCapability(r.Model)
			m.CatalogTools = r.Model.ToolCall
			m.CatalogReasoning = r.Model.Reasoning
			m.CatalogEffortLevels = r.Model.EffortLevels()
			for _, option := range r.Model.ReasoningOptions {
				if option.Type == "toggle" {
					m.CatalogThinkingToggle = true
					break
				}
			}
		}
	case modelsdev.ScopeCross:
		m.CatalogScope = modelsdev.ScopeCross
		m.CatalogContextMin = r.Context
		m.CatalogOutput = r.Output
	}
	return m
}

// NewCatalogClient builds a store's catalog client (the catalog's own:
// no redirect followed). A variable so a test can replace it BEFORE a
// store is built and count every request the store ever makes; the
// daemon's boot test relies on that.
var NewCatalogClient = modelsdev.NewClient

// catalogDefaults wires a new store's snapshot zero values: the
// catalog's own HTTP client.
func (s *Store) catalogDefaults() {
	s.catalogClient.Store(NewCatalogClient())
}
