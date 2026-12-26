// Package typeref is the ontology registry's ONE rule for resolving a
// type reference (a name or an alias) against a type — shared by the
// service's collision check and both storage drivers' resolvers, so the
// three can never drift. It lives outside zh/domain (stdlib-pure)
// and outside shards/memory/textutil (one normalization function).
package typeref

import (
	"strings"

	"zbot/shard/memory/textutil"
)

// Normalize is the reference form Matches compares: NFC,
// whitespace-collapsed, lower-cased (the ontology registry's one rule for
// resolving a name or alias — knowledge-ontology).
func Normalize(s string) string { return strings.ToLower(textutil.NormalizeText(s)) }

// Matches is THE rule for resolving a type reference against a
// type — shared by the service's collision check and both storage
// drivers' resolvers: a blank reference matches nothing; the stored key
// compares verbatim (keys are already normalized); the canonical name and
// the aliases compare normalized and case-folded. `ref` arrives from
// Normalize.
func Matches(ref, key, name string, aliases []string) bool {
	if ref == "" {
		return false
	}
	if key == ref {
		return true
	}
	if strings.EqualFold(textutil.NormalizeText(name), ref) {
		return true
	}
	for _, a := range aliases {
		if strings.EqualFold(textutil.NormalizeText(a), ref) {
			return true
		}
	}
	return false
}
