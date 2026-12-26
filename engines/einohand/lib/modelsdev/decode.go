// Package modelsdev is the daemon's copy of what a model IS — its limits
// and capabilities — as declared by the public models.dev catalog.
//
// One package, three jobs: read a catalog document (the upstream
// api.json, or the canonical trimmed form the binary bundles and the
// daemon caches), answer questions about a catalogued model, and fetch a
// fresh copy when the operator asks. It imports nothing of the tree and
// nothing outside the Go standard library — TestSnapshotBoundary is the
// only enforcement of that, and it runs `go list -deps` on this package.
//
// Vocabulary, used the same way everywhere in this package:
//   - vendor: one entry of the catalog — a service's whole offering. A
//     dictionary, never a menu: nothing here lists or offers models.
//   - configured provider: the daemon's provider record. This package
//     never sees one; callers pass what they know (a base URL, an
//     explicit vendor id).
//   - scope: how a model's metadata was found — bound (inside the
//     configured provider's binding), cross (any vendor, conservative),
//     or unknown.
package modelsdev

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrInvalid marks a document that must be refused whole: the active
// snapshot stays, the caller reports a typed failure.
var ErrInvalid = errors.New("modelsdev: invalid document")

// MaxLimit is the largest limit a document may declare; anything above
// (or negative) marks the document invalid rather than trusted.
const MaxLimit = 100_000_000

// Limit is a model's declared context and output limits. Zero means the
// vendor did not declare one.
type Limit struct {
	Context int `json:"context,omitempty"`
	Output  int `json:"output,omitempty"`
}

// Option is one reasoning control a model accepts: an effort scale
// (with its levels) or a plain toggle.
type Option struct {
	Type   string   `json:"type"`
	Values []string `json:"values,omitempty"`
}

// Cost is the vendor's published per-million-token price in USD.
type Cost struct {
	Input      float64 `json:"input,omitempty"`
	Output     float64 `json:"output,omitempty"`
	CacheRead  float64 `json:"cache_read,omitempty"`
	CacheWrite float64 `json:"cache_write,omitempty"`
}

// Modalities is what a model takes in and gives out.
type Modalities struct {
	Input  []string `json:"input"`
	Output []string `json:"output,omitempty"`
}

// Model is one catalog entry. ToolCall and Reasoning are pointers so a
// declared false survives the trim (an absent field is different from a
// denied one).
type Model struct {
	ID               string      `json:"id"`
	Name             string      `json:"name,omitempty"`
	Family           string      `json:"family,omitempty"`
	Limit            Limit       `json:"limit"`
	ToolCall         *bool       `json:"tool_call,omitempty"`
	Reasoning        *bool       `json:"reasoning,omitempty"`
	ReasoningOptions []Option    `json:"reasoning_options,omitempty"`
	Modalities       *Modalities `json:"modalities,omitempty"`
	Cost             *Cost       `json:"cost,omitempty"`
	ReleaseDate      string      `json:"release_date,omitempty"`
	Status           string      `json:"status,omitempty"`
}

// EffortLevels returns the levels of the model's effort scale, or nil
// when it takes a toggle only or declares nothing.
func (m *Model) EffortLevels() []string {
	for _, o := range m.ReasoningOptions {
		if o.Type == "effort" && len(o.Values) > 0 {
			return o.Values
		}
	}
	return nil
}

// AcceptsEffort reports whether the model lists the level.
func (m *Model) AcceptsEffort(level string) bool {
	for _, v := range m.EffortLevels() {
		if v == level {
			return true
		}
	}
	return false
}

// Vendor is one catalog entry: a service and every model it publishes.
type Vendor struct {
	ID     string            `json:"id"`
	Name   string            `json:"name,omitempty"`
	API    string            `json:"api,omitempty"`
	Models map[string]*Model `json:"models"`
}

// Document is the canonical trimmed form — what the binary bundles, what
// the daemon caches, and the only shape the index reads.
type Document struct {
	Vendors map[string]*Vendor `json:"vendors"`
}

// Meta is a snapshot's provenance: where it came from and when.
type Meta struct {
	Source        string `json:"source"`
	FetchedAt     string `json:"fetched_at"` // RFC 3339, UTC
	LastCheckedAt string `json:"last_checked_at,omitempty"`
	SHA256        string `json:"sha256"`               // of the canonical document bytes
	RawSHA256     string `json:"raw_sha256,omitempty"` // of the upstream document, at the pin
	ETag          string `json:"etag,omitempty"`
	Vendors       int    `json:"vendors"`
	Models        int    `json:"models"`
	Generator     string `json:"generator,omitempty"`
}

// upstream is the shape models.dev serves: a map of vendor id → record.
type upstream struct {
	ID     string                     `json:"id"`
	Name   string                     `json:"name"`
	API    string                     `json:"api"`
	Models map[string]json.RawMessage `json:"models"`
}

// upstreamModel carries only the fields the trim keeps; everything else
// in the upstream entry is ignored by construction.
type upstreamModel struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Family           string            `json:"family"`
	Limit            *upstreamLimit    `json:"limit"`
	ToolCall         *bool             `json:"tool_call"`
	Reasoning        *bool             `json:"reasoning"`
	ReasoningOptions []Option          `json:"reasoning_options"`
	Modalities       *upstreamModality `json:"modalities"`
	Cost             *Cost             `json:"cost"`
	ReleaseDate      string            `json:"release_date"`
	Status           string            `json:"status"`
}

type upstreamLimit struct {
	Context *int `json:"context"`
	Output  *int `json:"output"`
}

type upstreamModality struct {
	Input  []string `json:"input"`
	Output []string `json:"output,omitempty"`
}

// Decode reads the upstream document (what models.dev serves) and
// returns its trimmed canonical form. A document is refused whole —
// ErrInvalid — when it is not a vendor map, a vendor has no models map,
// a model has no id, or a declared limit is negative or above MaxLimit.
func Decode(raw []byte) (*Document, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, fmt.Errorf("%w: not a vendor map: %w", ErrInvalid, jsonErr(err))
	}
	if top == nil {
		return nil, fmt.Errorf("%w: not a vendor map", ErrInvalid)
	}
	doc := &Document{Vendors: make(map[string]*Vendor, len(top))}
	for key, rawVendor := range top {
		if key == "" {
			return nil, fmt.Errorf("%w: a vendor has an empty id", ErrInvalid)
		}
		var u upstream
		if err := json.Unmarshal(rawVendor, &u); err != nil {
			return nil, fmt.Errorf("%w: vendor %q: %w", ErrInvalid, key, jsonErr(err))
		}
		if u.Models == nil {
			return nil, fmt.Errorf("%w: vendor %q has no models map", ErrInvalid, key)
		}
		v := &Vendor{ID: key, Name: u.Name, API: strings.TrimRight(u.API, "/"), Models: make(map[string]*Model, len(u.Models))}
		if v.ID != u.ID && u.ID != "" {
			return nil, fmt.Errorf("%w: vendor %q declares id %q", ErrInvalid, key, u.ID)
		}
		for mkey, rawModel := range u.Models {
			m, err := decodeModel(mkey, rawModel)
			if err != nil {
				return nil, fmt.Errorf("%w: vendor %q: %w", ErrInvalid, key, err)
			}
			v.Models[mkey] = m
		}
		doc.Vendors[key] = v
	}
	return doc, nil
}

func decodeModel(key string, raw json.RawMessage) (*Model, error) {
	if key == "" {
		return nil, errors.New("a model has an empty id")
	}
	var u upstreamModel
	if err := json.Unmarshal(raw, &u); err != nil {
		return nil, fmt.Errorf("model %q: %w", key, jsonErr(err))
	}
	if u.ID != "" && u.ID != key {
		return nil, fmt.Errorf("model %q declares id %q", key, u.ID)
	}
	m := &Model{ID: key, Name: u.Name, Family: u.Family, ReasoningOptions: sanitizeOptions(u.ReasoningOptions), ToolCall: u.ToolCall, Reasoning: u.Reasoning, ReleaseDate: u.ReleaseDate, Status: u.Status}
	if u.Cost != nil {
		m.Cost = &Cost{Input: u.Cost.Input, Output: u.Cost.Output, CacheRead: u.Cost.CacheRead, CacheWrite: u.Cost.CacheWrite}
	}
	if u.Modalities != nil {
		in := u.Modalities.Input
		m.Modalities = &Modalities{Input: append([]string(nil), in...), Output: append([]string(nil), u.Modalities.Output...)}
	}
	if u.Limit != nil {
		for _, pair := range []struct {
			name string
			v    *int
			dst  *int
		}{{"context", u.Limit.Context, &m.Limit.Context}, {"output", u.Limit.Output, &m.Limit.Output}} {
			if pair.v == nil {
				continue
			}
			if *pair.v < 0 || *pair.v > MaxLimit {
				return nil, fmt.Errorf("model %q declares %s limit %d outside 0…%d", key, pair.name, *pair.v, MaxLimit)
			}
			*pair.dst = *pair.v
		}
	}
	return m, nil
}

// jsonErr keeps the body out of error strings: a syntax error names a
// character of the document, so it becomes a fixed sentence; every other
// decode error (type mismatches) speaks of Go types and keys, and rides
// along wrapped.
func jsonErr(err error) error {
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		return errors.New("malformed JSON")
	}
	return err
}

// sanitizeOptions keeps the effort levels the contract can carry: 1–32
// characters, none empty, at most 16 — community data is not trusted to
// respect the listing's bounds.
func sanitizeOptions(in []Option) []Option {
	if in == nil {
		return nil
	}
	out := make([]Option, 0, len(in))
	for _, o := range in {
		if len(o.Values) == 0 {
			out = append(out, Option{Type: o.Type})
			continue
		}
		values := make([]string, 0, len(o.Values))
		for _, v := range o.Values {
			if v == "" || len([]rune(v)) > 32 {
				continue
			}
			values = append(values, v)
		}
		if len(values) > 16 {
			values = values[:16]
		}
		out = append(out, Option{Type: o.Type, Values: values})
	}
	return out
}

// Canonical returns the document's canonical bytes: the same document
// always yields the same bytes (map keys sorted, no whitespace), which
// is what makes the bundle reproducible and lets a digest identify it.
func Canonical(doc *Document) ([]byte, error) {
	if doc == nil {
		return nil, fmt.Errorf("%w: nil document", ErrInvalid)
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return b, nil
}

// ReadCanonical parses the canonical form and applies the same
// validation as Decode, so a tampered or truncated bundle is refused.
func ReadCanonical(b []byte) (*Document, error) {
	var doc Document
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%w: not a canonical document: %w", ErrInvalid, jsonErr(err))
	}
	if doc.Vendors == nil {
		return nil, fmt.Errorf("%w: not a canonical document", ErrInvalid)
	}
	for vid, v := range doc.Vendors {
		if vid == "" || v == nil || v.Models == nil {
			return nil, fmt.Errorf("%w: vendor %q has no models map", ErrInvalid, vid)
		}
		for mid, m := range v.Models {
			if mid == "" || m == nil {
				return nil, fmt.Errorf("%w: vendor %q has a model without an id", ErrInvalid, vid)
			}
			if m.Limit.Context < 0 || m.Limit.Context > MaxLimit || m.Limit.Output < 0 || m.Limit.Output > MaxLimit {
				return nil, fmt.Errorf("%w: vendor %q model %q declares a limit outside 0…%d", ErrInvalid, vid, mid, MaxLimit)
			}
		}
	}
	return &doc, nil
}

// Count returns the document's vendor and model counts.
func (d *Document) Count() (vendors, models int) {
	if d == nil {
		return 0, 0
	}
	for _, v := range d.Vendors {
		vendors++
		models += len(v.Models)
	}
	return vendors, models
}
