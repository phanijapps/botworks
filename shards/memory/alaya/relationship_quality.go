package alaya

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"zbot/shard/memory/textutil"
	"zbot/zh/domain"
)

// Relationship quality (knowledge-graph B1 v1, B8, B9): the gate trusts
// the model's BOOKKEEPING too much and its CONTENT too little. Three
// corrections, all in the service:
//
//   - an alias that already names another entity is refused and reported
//     (never a silent split — the NVIDIA / NVIDIA Corporation case);
//   - a relationship endpoint that is not declared in this extraction but
//     resolves by exact name or alias to an existing, accepted, non-omitted
//     entity binds to it (door 4 used to leave entities isolated);
//   - evidence is verified by CONTENT: a citation whose observation names
//     neither endpoint is not evidence; with no usable citation, the one
//     observation naming both endpoints is bound and the basis is
//     downgraded to implied (door 8 dropped true edges on a miscounted slot).

// safeAliases drops every alias that already names ANOTHER entity; each
// refusal is a report line.
func (s *System) safeAliases(ctx context.Context, drv driver, name string, aliases []string, scopes []string) ([]string, []string) {
	self := textutil.NormalizeText(name)
	// the declaration's own row — by its name, or by the alias it resolves to (B1 v2): an
	// alias naming IT is redundant, not a collision (a variant tag resolved to
	// its base name, and the model's alias — the base name — read as "already names another entity")
	own, ownFound, ownErr := drv.ResolveEntity(ctx, name, scopes) // an unreadable store reads as "no row", like the alias probe below
	ownFound = ownFound && ownErr == nil
	var kept, refused []string
	for _, a := range aliases {
		norm := textutil.NormalizeText(a)
		if norm == "" || norm == self {
			continue
		}
		// EVERY claimant, not the one ResolveEntity happens to return: an alias another row
		// also claims is a collision even when the first row found is the declaration's own.
		claims, err := drv.EntityClaimants(ctx, []string{a})
		if err != nil {
			kept = append(kept, a)
			continue
		}
		c := claims[a]
		collides := ""
		for _, cid := range append(append([]string(nil), c.Canonical...), c.Aliases...) {
			e, visible, err := drv.ResolveEntity(ctx, cid, scopes) // a private row outside the scopes is not this write's collision (R1)
			if err != nil || !visible || (ownFound && e.ID == own.ID) {
				continue
			}
			collides = e.Name
			break
		}
		if collides != "" {
			refused = append(refused, fmt.Sprintf("alias %q already names another entity (%s); not added", a, collides))
			continue
		}
		kept = append(kept, a)
	}
	return kept, refused
}

// storeEndpoint resolves a relationship endpoint the batch did not declare
// against the store: by exact normalized name or alias, within the write's
// scopes, never an entity this batch omitted — and only when the spelling has
// exactly ONE claimant. ResolveEntity returns the first of several; a spelling
// two rows claim is not bound at all (the report says so), never bound to an
// arbitrary one of them. The resolved row's name comes back for the report.
func (s *System) storeEndpoint(ctx context.Context, drv driver, spelling string, omittedIDs map[string]bool, host domain.AlayaHostContext) (id string, name string, ok bool) {
	if strings.TrimSpace(spelling) == "" {
		return "", "", false
	}
	scopes := scopesForWrite(realmOf(host))
	if e, found, err := drv.ResolveEntity(ctx, spelling, scopes); err == nil && found && e.ID == spelling {
		// By ID: one row by construction — EntityClaimants reads names and aliases, not ids.
		if len(omittedIDs) > 0 && omittedIDs[e.ID] {
			return "", "", false
		}
		return e.ID, e.Name, true
	}
	claims, err := drv.EntityClaimants(ctx, []string{spelling})
	if err != nil {
		return "", "", false
	}
	c := claims[spelling]
	claimants := append(append([]string(nil), c.Canonical...), c.Aliases...)
	var found *domain.Entity
	for _, cid := range claimants {
		e, visible, err := drv.ResolveEntity(ctx, cid, scopes) // a private row outside the scopes does not exist to this write (R1)
		if err != nil || !visible {
			continue
		}
		if found != nil && found.ID != e.ID {
			return "", "", false // two rows the write can see claim the spelling
		}
		row := e
		found = &row
	}
	if found == nil || (len(omittedIDs) > 0 && omittedIDs[found.ID]) {
		return "", "", false
	}
	return found.ID, found.Name, true
}

// evidenceRecords maps a relationship's ORIGINAL slots to the record ids
// this batch created, merged or matched as identical duplicates (D-R4);
// slots that are capped, invalid, omitted or superseded are not support.
// A STRONG citation names an endpoint (B9); a citation naming neither is
// the model's lazy claim — kept in the ledger for the audit trail, but the
// edge is recorded at the IMPLIED basis and the report says why (the live
// fixture cites "Uses npm as the package manager" for "Acme uses pnpm").
// When the model cited REAL slots (integers) and none landed, the
// observations naming BOTH endpoints are the fallback, implied too. No
// citation at all, or a garbage one (null, a non-integer), is never
// rescued: the model offered no evidence, and the frozen guards say so.
func (s *System) evidenceRecords(slots []int, results []domain.RememberResult, endpoints ...string) ([]string, string) {
	names := endpointTokens(endpoints...)
	usable := func(res domain.RememberResult) bool {
		return res.Record != nil && mentionsAny(res.Record.Content, names)
	}
	var strong, weak []string
	seen := map[string]bool{}
	dropped, cited := 0, 0
	for _, slot := range slots {
		if slot >= len(results) {
			dropped++
			cited++ // a real integer past the end: the model's count was off
			continue
		}
		if slot < 0 {
			dropped++ // null or a non-integer: garbage, never rescued
			continue
		}
		res := results[slot]
		switch res.Disposition {
		case domain.DispositionCreated, domain.DispositionMerged: // merged covers the identical replay (a nil op, the record known)
			if seen[res.Record.ID] {
				continue
			}
			seen[res.Record.ID] = true
			if usable(res) {
				strong = append(strong, res.Record.ID)
			} else {
				weak = append(weak, res.Record.ID) // names no endpoint: the model's claim, not stated evidence
			}
		default:
			dropped++
		}
	}
	sort.Strings(strong)
	sort.Strings(weak)
	note := ""
	if dropped > 0 {
		note = fmt.Sprintf(" (%d cited observation(s) unusable)", dropped)
	}
	switch {
	case len(strong) > 0:
		return strong, note
	case len(weak) > 0:
		return weak, note + "; the cited observation names no endpoint — basis implied"
	case len(names) < 2 || cited == 0:
		return nil, note
	}
	// The fallback: the observations naming both endpoints.
	for _, res := range results {
		if (res.Disposition == domain.DispositionCreated || res.Disposition == domain.DispositionMerged) && res.Record != nil && mentionsAll(res.Record.Content, names) {
			return []string{res.Record.ID}, note + "; no usable citation — bound to the observation naming both endpoints, basis implied"
		}
	}
	return nil, note
}

// endpointTokens is the lowercase words (3+ letters) of the endpoint names;
// a name with no such word ("A", "B") is its own token.
func endpointTokens(names ...string) [][]string {
	var out [][]string
	for _, n := range names {
		norm := textutil.NormalizeText(n)
		var toks []string
		for _, w := range strings.Fields(norm) {
			if len(w) >= 3 {
				toks = append(toks, w)
			}
		}
		if len(toks) == 0 && norm != "" {
			toks = []string{norm}
		}
		if len(toks) > 0 {
			out = append(out, toks)
		}
	}
	return out
}

func mentionsAny(content string, names [][]string) bool {
	c := " " + textutil.NormalizeText(content) + " "
	for _, toks := range names {
		for _, w := range toks {
			if strings.Contains(c, " "+w+" ") {
				return true
			}
		}
	}
	return false
}

// mentionsAll: at least one word of EVERY endpoint name.
func mentionsAll(content string, names [][]string) bool {
	c := " " + textutil.NormalizeText(content) + " "
	for _, toks := range names {
		ok := false
		for _, w := range toks {
			if strings.Contains(c, " "+w+" ") {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}
