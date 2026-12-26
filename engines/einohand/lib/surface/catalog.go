package surface

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"

	"zbot/engine/einohand/lib/noclobber"
)

const maxCatalogBytes = 8 << 20

var (
	layoutID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
	// ErrConflict means an edit used a stale catalog generation.
	ErrConflict = errors.New("layout changed in another editor")
	// ErrUnavailable means the persisted catalog could not be loaded.
	ErrUnavailable = errors.New("stored component catalog is invalid")
)

// Entry holds the draft and immutable revisions for one layout.
type Entry struct {
	ID         string   `json:"id"`
	Generation int      `json:"generation"`
	Retired    bool     `json:"retired"`
	BuiltIn    bool     `json:"-"`
	Draft      *Layout  `json:"draft,omitempty"`
	Revisions  []Layout `json:"revisions,omitempty"`
}

// Published returns the latest published revision, if present.
func (e Entry) Published() *Layout {
	if len(e.Revisions) == 0 {
		return nil
	}
	return &e.Revisions[len(e.Revisions)-1]
}

// Catalog stores local layout drafts and revisions.
type Catalog struct {
	mu        sync.Mutex
	path      string
	entries   map[string]Entry
	loadError error
}

// OpenCatalog loads the catalog from the daemon configuration directory.
func OpenCatalog(dir string) *Catalog {
	c := &Catalog{path: filepath.Join(dir, "catalog.json"), entries: map[string]Entry{}}
	file, err := os.Open(c.path)
	if os.IsNotExist(err) {
		return c
	}
	if err != nil {
		c.loadError = err
		return c
	}
	defer func() { _ = file.Close() }()
	raw, err := io.ReadAll(io.LimitReader(file, maxCatalogBytes+1))
	var entries map[string]Entry
	if err != nil || len(raw) > maxCatalogBytes || json.Unmarshal(raw, &entries) != nil || entries == nil || len(entries) > 48 {
		c.loadError = ErrUnavailable
		return c
	}
	for id, entry := range entries {
		if !layoutID.MatchString(id) || entry.ID != id || entry.Generation < 1 || len(entry.Revisions) > 64 || reservedID(id) {
			c.loadError = ErrUnavailable
			return c
		}
		for _, revision := range entry.Revisions {
			if revision.Validate() != nil {
				c.loadError = ErrUnavailable
				return c
			}
		}
	}
	c.entries = entries
	return c
}

// List returns the built-in and locally managed layouts.
func (c *Catalog) List() ([]Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries := builtIns()
	for _, entry := range c.entries {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries, c.loadError
}

// ForAgent returns active revisions available to the given registration.
func (c *Catalog) ForAgent(agentID string) []Revision {
	entries, err := c.List()
	if err != nil {
		entries = builtIns()
	}
	var result []Revision
	for _, e := range entries {
		if layout := e.Published(); !e.Retired && layout != nil && layout.allows(agentID) {
			result = append(result, Revision{ID: e.ID, Number: len(e.Revisions), Layout: *layout})
		}
	}
	return result
}

func reservedID(id string) bool {
	for _, e := range builtIns() {
		if e.ID == id {
			return true
		}
	}
	return false
}

// Mutate allows a draft to be saved incomplete, but validates every published revision.
func (c *Catalog) Mutate(op, id string, generation int, layout *Layout) (Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loadError != nil {
		return Entry{}, ErrUnavailable
	}
	if !layoutID.MatchString(id) || reservedID(id) {
		return Entry{}, errors.New("choose an unused layout ID")
	}
	entry, exists := c.entries[id]
	if entry.Generation != generation {
		return Entry{}, ErrConflict
	}
	if !exists && len(c.entries) >= 48 {
		return Entry{}, errors.New("component library is full")
	}
	entry.ID = id
	switch op {
	case "save":
		if layout == nil {
			return Entry{}, errors.New("supply a draft layout")
		}
		entry.Draft = layout
	case "publish":
		if layout == nil {
			return Entry{}, errors.New("supply a layout to publish")
		}
		if err := layout.Validate(); err != nil {
			return Entry{}, err
		}
		if len(entry.Revisions) >= 64 {
			return Entry{}, errors.New("layout revision limit reached")
		}
		entry.Revisions = append(append([]Layout(nil), entry.Revisions...), *layout)
		entry.Draft = nil
		entry.Retired = false
	case "retire":
		if !exists || entry.Published() == nil {
			return Entry{}, errors.New("only published layouts can be retired")
		}
		entry.Retired = true
	default:
		return Entry{}, errors.New("unknown catalog operation")
	}
	entry.Generation++
	next := make(map[string]Entry, len(c.entries)+1)
	for key, value := range c.entries {
		next[key] = value
	}
	next[id] = entry
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil || len(raw) > maxCatalogBytes {
		return Entry{}, errors.New("component catalog size limit reached")
	}
	if err = noclobber.ReplaceFile(c.path, raw); err != nil {
		return Entry{}, fmt.Errorf("%w: write catalog", ErrUnavailable)
	}
	c.entries = next
	return entry, nil
}
