package modelsdev

import (
	"fmt"
	"strings"
)

// The scope of a lookup result.
const (
	ScopeBound   = "bound"   // inside the configured provider's binding
	ScopeCross   = "cross"   // any vendor — conservative, no tool support
	ScopeUnknown = "unknown" // nobody publishes the id
)

// Result is what the catalog says about one catalogued model.
type Result struct {
	Scope   string
	Vendor  string // the vendor that answered a bound match
	Model   *Model // that vendor's entry (bound only; nil otherwise)
	Context int    // bound: the declared context; cross: the smallest published
	Output  int    // bound: the declared output; cross: the smallest published
	Matches int    // cross: how many (vendor, id) entries answered
	Tag     bool   // the match needed one trailing ":tag" removed
	Note    string // why a cross match was refused as unknown
}

// Tools reports the tool support the catalog declares — known only for
// a bound match.
func (r Result) Tools() (known, supported bool) {
	if r.Scope == ScopeBound && r.Model != nil && r.Model.ToolCall != nil {
		return true, *r.Model.ToolCall
	}
	return false, false
}

// EffortLevels returns the effort levels the catalog declares — bound
// matches only.
func (r Result) EffortLevels() []string {
	if r.Scope == ScopeBound && r.Model != nil {
		return r.Model.EffortLevels()
	}
	return nil
}

// Lookup qualifies a catalogued model id against a configured provider's
// binding. Inside the binding: by exact key, then with one trailing
// ":tag" removed — scope bound, the vendor's whole entry. Across every
// vendor: the exact key, the key with a vendor prefix added or removed
// in either direction, each with one ":tag" removed — scope cross, the
// smallest limits anyone published and no tool support. A cross match
// whose smallest context is below minContext is refused as unknown: a
// community row must never turn a model that runs today into one that
// cannot fit its reserve.
func (ix *Index) Lookup(b Binding, id string, minContext int) Result {
	if ix.Nil() {
		return Result{Scope: ScopeUnknown}
	}
	key := strings.ToLower(strings.TrimSpace(id))
	if key == "" {
		return Result{Scope: ScopeUnknown}
	}
	stripped := strings.ToLower(stripTag(key))
	if r := ix.lookupBound(b, key); r.Scope == ScopeBound {
		return r
	}
	if stripped != key {
		if r := ix.lookupBound(b, stripped); r.Scope == ScopeBound {
			r.Tag = true
			return r
		}
	}
	return ix.lookupCross(key, stripped, minContext)
}

func (ix *Index) lookupBound(b Binding, key string) Result {
	for _, vendor := range b.Vendors {
		if m, ok := ix.lower[vendor][key]; ok {
			return Result{Scope: ScopeBound, Vendor: vendor, Model: m, Context: m.Limit.Context, Output: m.Limit.Output}
		}
	}
	return Result{Scope: ScopeUnknown}
}

// lookupCross gathers every entry that answers for the key or its
// stripped form — the exact key, any vendor-prefixed form of it, and,
// when the key itself is vendor-prefixed, the bare name — and keeps the
// smallest published limit of each kind.
func (ix *Index) lookupCross(key, stripped string, minContext int) Result {
	found := map[string]*Model{} // "vendor/id" → the entry
	add := func(k string) {
		if k == "" {
			return
		}
		for _, m := range append(append([]Match{}, ix.exact[k]...), ix.bare[k]...) {
			found[m.Vendor+"/"+m.Model.ID] = m.Model
		}
		if i := strings.LastIndexByte(k, '/'); i >= 0 && i+1 < len(k) {
			// The bare name answers for a vendor-prefixed key — by itself and in
			// its own vendor-prefixed forms — so some-vendor/glm-5.3 and
			// glm-5.3 see the same set.
			for _, group := range [][]Match{ix.exact[k[i+1:]], ix.bare[k[i+1:]]} {
				for _, m := range group {
					found[m.Vendor+"/"+m.Model.ID] = m.Model
				}
			}
		}
	}
	add(key)
	add(stripped)
	if len(found) == 0 {
		return Result{Scope: ScopeUnknown}
	}
	r := Result{Scope: ScopeCross, Matches: len(found), Tag: stripped != key}
	for _, m := range found {
		if c := m.Limit.Context; c > 0 && (r.Context == 0 || c < r.Context) {
			r.Context = c
		}
		if o := m.Limit.Output; o > 0 && (r.Output == 0 || o < r.Output) {
			r.Output = o
		}
	}
	if minContext > 0 && r.Context > 0 && r.Context < minContext {
		return Result{Scope: ScopeUnknown, Matches: r.Matches, Tag: r.Tag, Note: fmt.Sprintf("the smallest context %d published for %s across %d vendors is below the run floor %d", r.Context, key, r.Matches, minContext)}
	}
	return r
}
