package providers

import (
	"sort"
	"sync"
	"time"
)

// Catalog is the daemon's in-memory model catalog: per-provider model
// lists with their last successful refresh time, restored from the store
// at startup and persisted through OnSet — manual-refresh semantics by
// design: nothing here dials a provider on its own. Reads are instant
// snapshot reads; all warming goes through Set (the refresh endpoint and
// successful discovery share that one path).
type Catalog struct {
	mu      sync.Mutex
	entries map[string]catalogEntry
	onSet   func(provider string, models []Model, refreshedAt time.Time) // optional persistence hook
	enrich  func(provider string, m Model) Model                         // optional: snapshot facts, derived at read
}

type catalogEntry struct {
	models      []Model
	refreshedAt time.Time
}

// NewCatalog returns an empty catalog.
func NewCatalog() *Catalog {
	return &Catalog{entries: map[string]catalogEntry{}}
}

// OnSet registers a persistence callback fired after every successful Set.
func (c *Catalog) OnSet(fn func(provider string, models []Model, refreshedAt time.Time)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onSet = fn
}

// SetEnrich registers the hook that derives a model's snapshot facts at
// every read. It is invoked with the catalog's lock held: it may take
// atomic snapshots (Store.Lookup) and nothing that locks the catalog,
// the store or the registry. Get, OnSet and LoadEntry stay raw — only
// the read paths (Snapshot, WithSnapshot, Lookup, ModelOrID) enrich.
func (c *Catalog) SetEnrich(fn func(provider string, m Model) Model) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.enrich = fn
}

// LoadEntry restores one provider's entry (called at startup from the store).
func (c *Catalog) LoadEntry(provider string, models []Model, refreshedAt time.Time) {
	list := make([]Model, len(models))
	copy(list, models)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[provider] = catalogEntry{models: list, refreshedAt: refreshedAt}
}

// Set replaces one provider's catalog entry and stamps the refresh time.
func (c *Catalog) Set(provider string, models []Model) {
	list := make([]Model, len(models))
	copy(list, models)
	c.mu.Lock()
	entry := catalogEntry{models: list, refreshedAt: time.Now().UTC()}
	c.entries[provider] = entry
	onSet := c.onSet
	refreshedAt := entry.refreshedAt
	c.mu.Unlock()
	// Persist outside the lock (the hook writes to SQLite).
	if onSet != nil {
		onSet(provider, list, refreshedAt)
	}
}

// Get returns one provider's entry (ok=false when never refreshed).
func (c *Catalog) Get(provider string) ([]Model, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[provider]
	if !ok {
		return nil, time.Time{}, false
	}
	list := make([]Model, len(e.models))
	copy(list, e.models)
	return list, e.refreshedAt, true
}

// Lookup finds one catalog entry (provider + model id) — the window
// resolution's read (ok=false when the model is not catalogued).
func (c *Catalog) Lookup(provider, id string) (Model, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[provider]
	if !ok {
		return Model{}, false
	}
	if fn := c.enrich; fn != nil {
		for _, m := range e.models {
			if m.ID == id {
				return fn(provider, m), true
			}
		}
		return Model{}, false
	}
	for _, m := range e.models {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

// CatalogSnapshot is an immutable read of the whole catalog: flat
// provider+id entries in stable order (provider name, then list order)
// plus each provider's refresh timestamp.
type CatalogSnapshot struct {
	Models      []CatalogModel
	RefreshedAt map[string]time.Time
}

// CatalogModel is one flat catalog entry: what the provider reported,
// then what the active snapshot declares (scope, limits, tool support,
// reasoning, effort levels — set only when a match answered).
type CatalogModel struct {
	Provider                  string
	ID                        string
	DisplayName               string
	ContextWindow             int // 0 = unknown
	ToolsKnown                bool
	SupportsTools             bool
	Tier                      string
	ProviderFingerprint       string
	ChatCapability            string
	ChatCapabilityFingerprint string
	ThinkingKnown             bool
	ThinkingEfforts           []string
	CatalogChatCapability     string

	CatalogScope          string
	CatalogContext        int
	CatalogOutput         int
	CatalogContextMin     int
	CatalogTools          *bool
	CatalogReasoning      *bool
	CatalogEffortLevels   []string
	CatalogThinkingToggle bool
}

// flatCatalogModel projects one entry into the flat shape.
func flatCatalogModel(provider string, m Model) CatalogModel {
	return CatalogModel{Provider: provider, ID: m.ID, DisplayName: m.DisplayName, ContextWindow: m.ContextWindow, ToolsKnown: m.ToolsKnown, SupportsTools: m.SupportsTools, Tier: m.Tier, ProviderFingerprint: m.ProviderFingerprint, ChatCapability: m.ChatCapability, ChatCapabilityFingerprint: m.ChatCapabilityFingerprint, ThinkingKnown: m.ThinkingKnown, ThinkingEfforts: m.ThinkingEfforts, CatalogChatCapability: m.CatalogChatCapability,
		CatalogScope: m.CatalogScope, CatalogContext: m.CatalogContext, CatalogOutput: m.CatalogOutput, CatalogContextMin: m.CatalogContextMin, CatalogTools: m.CatalogTools, CatalogReasoning: m.CatalogReasoning, CatalogEffortLevels: m.CatalogEffortLevels, CatalogThinkingToggle: m.CatalogThinkingToggle}
}

// ModelOrID returns the catalogued entry, or a bare Model carrying
// just the id when the model is not catalogued — the limits
// resolution's read (the table keys on the id, and the snapshot
// qualifies it through the provider's binding, so an uncatalogued model
// — one named before its provider was ever refreshed — must still reach
// both).
func (c *Catalog) ModelOrID(provider, id string) Model {
	if m, ok := c.Lookup(provider, id); ok {
		return m
	}
	m := Model{ID: id}
	c.mu.Lock()
	fn := c.enrich
	c.mu.Unlock()
	if fn != nil {
		m = fn(provider, m)
	}
	return m
}

// Snapshot reads the whole catalog without dialing anything.
func (c *Catalog) Snapshot() CatalogSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

// WithSnapshot keeps catalog metadata stable through a bounded operation.
// The callback must not call back into Catalog.
func (c *Catalog) WithSnapshot(fn func(CatalogSnapshot) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return fn(c.snapshotLocked())
}

func (c *Catalog) snapshotLocked() CatalogSnapshot {
	snap := CatalogSnapshot{Models: []CatalogModel{}, RefreshedAt: map[string]time.Time{}}
	names := make([]string, 0, len(c.entries))
	for name := range c.entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		e := c.entries[name]
		snap.RefreshedAt[name] = e.refreshedAt
		for _, m := range e.models {
			if fn := c.enrich; fn != nil {
				m = fn(name, m)
			}
			snap.Models = append(snap.Models, flatCatalogModel(name, m))
		}
	}
	return snap
}
