package alaya

// The relationship gate, the declaration resolver and the evidence
// mapping of the distillation batch (distill-relations D-R2a, D-R3,
// D-R4). Pure preparation: reads only, no write.

import (
	"context"
	"fmt"
	"sort"

	"zbot/shard/memory/textutil"
	"zbot/zh/domain"
)

// relVerdict is the gate's answer for a verb: the accepted relation type
// the edge is written under, and the pending relation type it asked for.
type relVerdict struct {
	effective domain.OntologyType
	requested string
}

// verbVerdict is the gate's answer for one verb (D-R2a).
type verbVerdict int

const (
	verbUndeclared verbVerdict = iota // the correction's list
	verbUsable                        // written under `effective`
	verbRetired                       // refused by name; the correction says the user can accept it again
)

// relationVerdictLocked is the gate's verdict for a verb: an accepted
// relation type; a PENDING one usable only through a VALID vote of this
// extraction on its matching proposal — a refused or conflicting proposal
// never authorizes an edge, whatever accepted fallback it carries (G2
// P1-2) — written under its accepted parent with the requested key
// recorded (the crossing batch, `overlay.accepted`, under the promoted key
// itself); a RETIRED key is refused by name and never falls back.
func (s *System) relationVerdictLocked(ctx context.Context, drv driver, verb string, report proposalReport, overlay registryOverlay) (relVerdict, verbVerdict, error) {
	var out relVerdict
	if !validRelType(verb) {
		return out, verbUndeclared, nil
	}
	if t, found, err := drv.ResolveOntologyType(ctx, domain.KindRelation, verb); err != nil {
		return out, verbUndeclared, err
	} else if found {
		out.effective = t
		return out, verbUsable, nil
	}
	if t, _, found, err := drv.GetOntologyType(ctx, string(domain.KindRelation)+":"+normalizeTypeName(verb)); err != nil {
		return out, verbUndeclared, err
	} else if found && t.Status == domain.TypeRetired {
		return out, verbRetired, nil
	}
	r, ok := report[normalizeTypeName(verb)+"|"+string(domain.KindRelation)]
	if !ok || r.Refusal != "" || r.Usable.Kind != domain.KindRelation {
		return out, verbUndeclared, nil // no matching valid vote in this extraction
	}
	if overlay.accepted[r.Usable.ID] { // the crossing batch: usable is the type it promotes
		out.effective = r.Usable
		return out, verbUsable, nil
	}
	// a valid vote on a pending type: usable is its accepted parent
	if r.Usable.Status == domain.TypeAccepted && r.Usable.Key != normalizeTypeName(verb) {
		out.effective, out.requested = r.Usable, normalizeTypeName(verb)
		return out, verbUsable, nil
	}
	return out, verbUndeclared, nil
}

// declarationIndex is the two-pass declaration resolver (D-R3): pass 1
// resolves every declared, non-omitted entity — existing by name, alias
// or id (every DISTINCT stored claimant of the spelling, so an ambiguity
// among stored rows refuses the batch even when one claimant is declared),
// new ones through the batch's own upserts — into spelling → id; pass 2
// is the lookup the relationship loop does against this index only.
func (s *System) declarationIndex(ctx context.Context, drv driver, declared []DistillationEntity, omitted map[string]bool, upserts []domain.EntityUpsert, pending map[string]string) (map[string]string, error) {
	// normalized spelling → the declared entity's id
	index := map[string]string{}
	// the batch's own upserts: the id each declared name resolves to (a new
	// entity's future id, or an existing row's id) is the declaration's own
	own := map[string]string{} // normalized declared name → id
	for _, u := range upserts {
		if id, ok := pending[textutil.NormalizeText(u.Name)]; ok {
			own[textutil.NormalizeText(u.Name)] = id
		}
	}
	// pass 1 — the declaration index over NORMALIZED spellings: a spelling
	// claimed by two declarations (a shared alias) is refused here, whatever
	// the store says (G2 P1-3)
	ownerOf := map[string]map[string]bool{} // normalized spelling → declaring entity names
	spellingsOf := map[string][]string{}    // normalized spelling → EVERY raw spelling seen (probed as written)
	probed := map[string]bool{}             // raw spelling → probed once
	var probes []string
	for _, e := range declared {
		if omitted[e.Name] {
			continue
		}
		for _, sp := range append([]string{e.Name}, e.Aliases...) {
			norm := textutil.NormalizeText(sp)
			if norm == "" {
				continue
			}
			if ownerOf[norm] == nil {
				ownerOf[norm] = map[string]bool{}
			}
			ownerOf[norm][e.Name] = true
			// the store keeps its own normalization (trim + lowercase); the
			// resolver collapses whitespace too — so EVERY raw spelling is
			// probed as written, and a stored claimant of `x y` is found even
			// when the declaration first wrote `x  y` (G2b P1-5)
			if !probed[sp] {
				probed[sp] = true
				probes = append(probes, sp)
				spellingsOf[norm] = append(spellingsOf[norm], sp)
			}
		}
	}
	// pass 1 verdict — a spelling claimed by two declarations (a shared
	// alias) is refused here, whatever the store says (G2 P1-3)
	for norm, owners := range ownerOf {
		if len(owners) > 1 {
			names := make([]string, 0, len(owners))
			for n := range owners {
				names = append(names, n)
			}
			sort.Strings(names)
			return nil, domain.NewAlayaError(domain.ErrInvalidInput, "relationship endpoint %q is ambiguous: declared by both %q and %q", norm, names[0], names[1])
		}
	}
	// pass 2 — every declared spelling must claim only its own stored row, by
	// canonical name or by alias (a declared name that is only another row's
	// alias, or that two rows claim, refuses the batch — G1b #3)
	claimants, err := drv.EntityClaimants(ctx, probes)
	if err != nil {
		return nil, err
	}
	for norm, owners := range ownerOf {
		var owner string
		for n := range owners {
			owner = n
		}
		id, known := own[textutil.NormalizeText(owner)] // the DECLARED NAME's id
		if !known {
			continue // the declaration's own id is unknown (skipped upstream)
		}
		for _, sp := range spellingsOf[norm] {
			c := claimants[sp]
			claiming := append(append([]string(nil), c.Canonical...), c.Aliases...)
			for _, cid := range claiming {
				if cid != id {
					return nil, domain.NewAlayaError(domain.ErrInvalidInput, "relationship endpoint %q is ambiguous: it names a stored entity other than the declared %q", sp, owner)
				}
			}
			if len(c.Canonical) > 1 {
				return nil, domain.NewAlayaError(domain.ErrInvalidInput, "relationship endpoint %q is ambiguous: %d stored entities claim it", sp, len(c.Canonical))
			}
		}
		index[norm] = id
	}
	return index, nil
}

// refuseAliasedDeclarations refuses the batch when a declared NAME is only
// another stored entity's alias: it would silently resolve to that entity —
// an ambiguity of the extraction (D-R3, G1b #3).
func (s *System) refuseAliasedDeclarations(ctx context.Context, drv driver, declared []DistillationEntity, omitted map[string]bool) error {
	names := make([]string, 0, len(declared))
	for _, e := range declared {
		if !omitted[e.Name] {
			names = append(names, e.Name)
		}
	}
	claims, err := drv.EntityClaimants(ctx, names)
	if err != nil {
		return err
	}
	for _, name := range names {
		if c := claims[name]; len(c.Canonical) == 0 && len(c.Aliases) > 0 {
			return domain.NewAlayaError(domain.ErrInvalidInput, "entity %q is ambiguous: its name is another entity's alias", name)
		}
	}
	return nil
}

func dropOmittedMentions(op *domain.ObservationOp, omittedIDs map[string]bool) int {
	if len(omittedIDs) == 0 {
		return 0
	}
	n := 0
	keep := func(ids []string) []string {
		out := ids[:0:0]
		for _, id := range ids {
			if omittedIDs[id] {
				n++
				continue
			}
			out = append(out, id)
		}
		return out
	}
	if op.Create != nil {
		op.Create.Entities = keep(op.Create.Entities)
	}
	op.AddEntities = keep(op.AddEntities)
	return n
}

func (s *System) namesOmitted(ctx context.Context, drv driver, omittedIDs map[string]bool, spelling string) bool {
	if len(omittedIDs) == 0 {
		return false
	}
	e, found, err := drv.ResolveEntity(ctx, spelling)
	return err == nil && found && omittedIDs[e.ID]
}

// evidenceRecords maps a relationship's ORIGINAL slots to the record ids
// this batch created, merged or matched as identical duplicates (D-R4);
// slots that are capped, invalid, omitted or superseded are not support.
// The second return explains the drop for the report.
func (s *System) evidenceRecords(slots []int, results []domain.RememberResult) ([]string, string) {
	var ids []string
	seen := map[string]bool{}
	dropped := 0
	for _, slot := range slots {
		if slot < 0 || slot >= len(results) {
			dropped++
			continue
		}
		res := results[slot]
		switch res.Disposition {
		case domain.DispositionCreated, domain.DispositionMerged: // merged covers the identical replay (a nil op, the record known)
			if res.Record != nil && !seen[res.Record.ID] {
				seen[res.Record.ID] = true
				ids = append(ids, res.Record.ID)
			}
		default:
			dropped++
		}
	}
	sort.Strings(ids)
	note := ""
	if dropped > 0 {
		note = fmt.Sprintf(" (%d cited observation(s) unusable)", dropped)
	}
	return ids, note
}
