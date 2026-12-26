package alaya

import (
	"context"
	"fmt"
	"strings"

	"zbot/shard/memory/alaya/internal/ladybug"
	"zbot/shard/memory/textutil"
	"zbot/zh/domain"
)

// Relation signatures (knowledge-graph B6): a relation declares which
// coarse entity roots its endpoints may take (`from_types`, `to_types`;
// absent = unrestricted). The distiller's gate used to accept a flipped
// edge — "NVIDIA member_of Modi" — at 0.9 as long as its citation was
// valid. Now each endpoint's root is checked against the verb's
// signature: a violation is REPORTED and the edge recorded at the IMPLIED
// basis — never silently 0.9, never a refusal in this first version
// (mistyped endpoints make it fire spuriously until the operator's
// retypes land). Seeds carry the signatures (`ontologyRoots`, the one
// list both drivers seed from); proposed and legacy verbs are unrestricted.

// signatureOf is a verb's declared signature — the seed's, when the
// effective verb is a seed root; a proposed or legacy verb is unrestricted.
func signatureOf(t domain.OntologyType) (from, to []string) {
	for _, s := range ladybug.SeedTypes() {
		if s.Kind == domain.KindRelation && s.Key == t.Key {
			return s.FromTypes, s.ToTypes
		}
	}
	return nil, nil
}

// checkSignature reports whether an edge's endpoints fit the verb's
// signature; the string says what did not ("" = fits or unrestricted).
func checkSignature(verb domain.OntologyType, fromRoot, toRoot domain.EntityType) string {
	from, to := signatureOf(verb)
	var bad []string
	if !rootAllowed(from, fromRoot) {
		bad = append(bad, fmt.Sprintf("from is a %s, not one of %s", fromRoot, strings.Join(from, "|")))
	}
	if !rootAllowed(to, toRoot) {
		bad = append(bad, fmt.Sprintf("to is a %s, not one of %s", toRoot, strings.Join(to, "|")))
	}
	if len(bad) == 0 {
		return ""
	}
	return fmt.Sprintf("signature of %s: %s — recorded at the implied basis", verb.Key, strings.Join(bad, "; "))
}

func rootAllowed(allowed []string, root domain.EntityType) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, a := range allowed {
		if a == string(root) {
			return true
		}
	}
	return false
}

// batchRoots resolves the two endpoints' coarse roots for the check: as
// THIS batch declares them (the upsert's Type — inside the batch the
// entity may not be written yet, so the store cannot answer), else from
// the store's row; a known-nothing endpoint is `other`.
func (s *System) batchRoots(ctx context.Context, drv driver, upserts []domain.EntityUpsert, fromID, toID string) (domain.EntityType, domain.EntityType) {
	resolve := func(id string) domain.EntityType {
		for _, u := range upserts {
			uid := u.ID
			if uid == "" {
				uid = EntityIDForName(textutil.NormalizeText(u.Name))
			}
			if uid == id {
				if u.Type != "" {
					return u.Type
				}
				return domain.EntityOther
			}
		}
		if e, ok, err := drv.ResolveEntity(ctx, id, []string{domain.ScopeOperator}); err == nil && ok {
			return e.Type
		}
		return domain.EntityOther
	}
	return resolve(fromID), resolve(toID)
}
