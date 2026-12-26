package alaya

import (
	"context"

	"zbot/zh/domain"
)

// MergeEntities mirrors the real driver's merge in the fake's maps (B1 v3):
// records cite the survivor, edges through the folded row are re-pointed with
// their units or dropped as self-loops, counts and free aliases fold, and the
// folded row goes. A merge moves evidence and adds none: the higher confidence
// stands, nothing converges.
func (f *fakeDriver) MergeEntities(ctx context.Context, from, to string) (domain.MergeOutcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	folded, okF := f.entities[from]
	survivor, okT := f.entities[to]
	if !okF {
		return domain.MergeOutcome{}, domain.NewAlayaError(domain.ErrNotFound, "no entity %s", from)
	}
	if !okT {
		return domain.MergeOutcome{}, domain.NewAlayaError(domain.ErrNotFound, "no entity %s", to)
	}
	if from == to {
		return domain.MergeOutcome{}, domain.NewAlayaError(domain.ErrInvalidInput, "an entity cannot be merged into itself")
	}
	var out domain.MergeOutcome
	for _, r := range f.records {
		if !containsStr(r.Entities, from) {
			continue
		}
		r.Entities = removeString(r.Entities, from)
		if !containsStr(r.Entities, to) {
			r.Entities = append(r.Entities, to)
		}
		out.Records++
	}
	for _, rel := range f.relationships {
		if rel.From != from && rel.To != from {
			continue
		}
		newFrom, newTo := rel.From, rel.To
		if rel.From == from {
			newFrom = to
		}
		if rel.To == from {
			newTo = to
		}
		if newFrom == newTo {
			var c domain.ForgetCounts
			f.forgetRelationshipLocked(rel.ID, &c)
			out.Dropped++
			continue
		}
		var target *domain.Relationship
		for _, cand := range f.relationships {
			if cand.From == newFrom && cand.To == newTo && cand.Type == rel.Type {
				t := cand
				target = t
				break
			}
		}
		if target == nil {
			target = &domain.Relationship{ID: newID("rel"), From: newFrom, To: newTo, Type: rel.Type, Realm: rel.Realm, Confidence: rel.Confidence, Provenance: rel.Provenance}
			f.relationships[target.ID] = target
		} else if rel.Confidence > target.Confidence {
			target.Confidence = rel.Confidence
		}
		for cid, rc := range f.relContribs {
			if rc.RelID != rel.ID {
				continue
			}
			unit := *rc
			unit.ID, unit.RelID = newID("rc"), target.ID
			f.relContribs[unit.ID] = &unit
			delete(f.relContribs, cid)
		}
		var c domain.ForgetCounts
		f.forgetRelationshipLocked(rel.ID, &c)
		out.Edges++
	}
	before := len(survivor.Aliases)
	for _, a := range append([]string{folded.NormalizedName}, folded.Aliases...) {
		if a == "" || a == survivor.NormalizedName || containsStr(survivor.Aliases, a) {
			continue
		}
		if owner, taken := f.byNormalName[a]; taken && owner != to && owner != from {
			continue // another row's spelling: not this merge's to take (the folded row's own may move)
		}
		survivor.Aliases = append(survivor.Aliases, a)
		f.byNormalName[a] = to
	}
	out.Aliases = len(survivor.Aliases) - before
	survivor.MentionCount += folded.MentionCount
	for _, r := range folded.VisibleIn {
		domain.VisibleNow(survivor, r)
	}
	if folded.LastMentionedAt != nil && (survivor.LastMentionedAt == nil || folded.LastMentionedAt.After(*survivor.LastMentionedAt)) {
		survivor.LastMentionedAt = folded.LastMentionedAt
	}
	delete(f.entities, from)
	if f.byNormalName[folded.NormalizedName] == from {
		delete(f.byNormalName, folded.NormalizedName)
	}
	for _, a := range folded.Aliases {
		if f.byNormalName[a] == from {
			delete(f.byNormalName, a)
		}
	}
	out.Into, out.Folded = to, from
	return out, nil
}
