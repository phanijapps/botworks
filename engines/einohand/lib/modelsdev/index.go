package modelsdev

import (
	"sort"
	"strings"
)

// Index is an immutable snapshot of one catalog document, arranged for
// the two questions the daemon asks: which vendors publish this exact
// model id, and which publish it under a vendor prefix. Built once per
// document; read concurrently without locks.
type Index struct {
	meta    Meta
	doc     *Document
	vendors map[string]*Vendor
	exact   map[string][]Match           // lowercased model id → every vendor publishing that key
	bare    map[string][]Match           // lowercased bare name → matches whose key carries a vendor prefix
	lower   map[string]map[string]*Model // vendor → lowercased key → entry (bound lookups)
}

// Match is one catalog entry that answered a lookup.
type Match struct {
	Vendor string
	Model  *Model
}

// NewIndex arranges a document. The document is kept by reference and
// must not be modified afterwards.
func NewIndex(doc *Document, meta Meta) *Index {
	if meta.Vendors == 0 || meta.Models == 0 {
		meta.Vendors, meta.Models = doc.Count()
	}
	ix := &Index{meta: meta, doc: doc, vendors: make(map[string]*Vendor, len(doc.Vendors)), exact: map[string][]Match{}, bare: map[string][]Match{}, lower: map[string]map[string]*Model{}}
	ids := make([]string, 0, len(doc.Vendors))
	for id := range doc.Vendors {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		v := doc.Vendors[id]
		ix.vendors[id] = v
		byKey := make(map[string]*Model, len(v.Models))
		ix.lower[id] = byKey
		keys := make([]string, 0, len(v.Models))
		for k := range v.Models {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			m := Match{Vendor: id, Model: v.Models[k]}
			lk := strings.ToLower(k)
			byKey[lk] = m.Model
			ix.exact[lk] = append(ix.exact[lk], m)
			if i := strings.LastIndexByte(k, '/'); i >= 0 && i+1 < len(k) {
				ix.bare[strings.ToLower(k[i+1:])] = append(ix.bare[strings.ToLower(k[i+1:])], m)
			}
		}
	}
	return ix
}

// Meta returns the snapshot's provenance (zero for no snapshot).
func (ix *Index) Meta() Meta {
	if ix == nil {
		return Meta{}
	}
	return ix.meta
}

// Document returns the underlying document (nil for no snapshot) — the
// cache file serializes it beside its provenance.
func (ix *Index) Document() *Document {
	if ix == nil {
		return nil
	}
	return ix.doc
}

// Vendors lists every vendor id, sorted (empty for no snapshot).
func (ix *Index) Vendors() []string {
	out := []string{}
	if ix.Nil() {
		return out
	}
	for id := range ix.vendors {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Vendor returns one vendor's entry.
func (ix *Index) Vendor(id string) (*Vendor, bool) {
	if ix.Nil() {
		return nil, false
	}
	v, ok := ix.vendors[id]
	return v, ok
}

// Len returns the vendor and model counts.
func (ix *Index) Len() (vendors, models int) {
	if ix.Nil() {
		return 0, 0
	}
	vendors = len(ix.vendors)
	for _, v := range ix.vendors {
		models += len(v.Models)
	}
	return vendors, models
}

// Nil reports whether the index is absent (no snapshot could be
// loaded). Every method is safe on a nil Index and answers "unknown".
func (ix *Index) Nil() bool { return ix == nil || ix.doc == nil }

// Model finds a vendor's model by its exact key.
func (ix *Index) Model(vendor, id string) (*Model, bool) {
	if ix.Nil() {
		return nil, false
	}
	v, ok := ix.vendors[vendor]
	if !ok {
		return nil, false
	}
	m, ok := v.Models[id]
	return m, ok && m != nil
}

// stripTag removes one trailing ":tag" from an id, returning the id
// unchanged when it has none.
func stripTag(id string) string {
	if i := strings.LastIndexByte(id, ':'); i > 0 {
		return id[:i]
	}
	return id
}
