package alaya

// The fake's reconcile-phase operations (schema v9's recall clock, the tags,
// the merge and the correction the operator's decision applies) — the same
// guards as the engine, so a plant is falsifiable on either driver.

import (
	"context"
	"sort"
	"time"

	"zbot/zh/domain"
)

// TouchRecalled stamps the records a recall returned and lifts a stale flag
// they wore — the engine's behaviour, on the fake.
func (f *fakeDriver) TouchRecalled(ctx context.Context, ids []string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		r := f.records[id]
		if r == nil {
			continue
		}
		t := now
		r.LastRecalledAt = &t
		// A recall lifts both flags a record earns by being left alone.
		kept := r.Tags[:0:0]
		for _, t := range r.Tags {
			if t != "stale" && t != "consolidated" {
				kept = append(kept, t)
			}
		}
		r.Tags = kept
	}
	return nil
}

func (f *fakeDriver) NeverRecalled(ctx context.Context, realm domain.MemoryRealm, before time.Time, limit int) ([]domain.MemoryRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.MemoryRecord
	for _, r := range f.records {
		if r.Status != domain.MemoryStatusActive || r.Realm != realm || r.LastRecalledAt != nil || !r.CreatedAt.Before(before) || r.Provenance.Source == domain.SourceDream || containsStr(r.Tags, "stale") {
			continue
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeDriver) AddTags(ctx context.Context, ids []string, tags ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		r := f.records[id]
		if r == nil {
			continue
		}
		for _, tag := range tags {
			if !containsStr(r.Tags, tag) {
				r.Tags = append(r.Tags, tag)
			}
		}
	}
	return nil
}

// MergeRecords folds `from` into `into` with the write path's merge semantics.
func (f *fakeDriver) MergeRecords(ctx context.Context, from, into string, now time.Time) error {
	if from == into {
		return domain.NewAlayaError(domain.ErrInvalidInput, "merge records: a record cannot merge into itself")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.requireActiveLocked("merge records", from, into); err != nil {
		return err
	}
	a, b := f.records[from], f.records[into]
	b.MentionCount++
	b.LastConfirmedAt = &now
	b.Confidence = domain.ConvergeConfidence(b.Confidence, domain.DefaultConfidenceAlpha)
	b.Entities = unionStrings(b.Entities, a.Entities)
	b.UpdatedAt = now
	a.Status = domain.MemoryStatusSuperseded
	a.SupersededBy = into
	a.UpdatedAt = now
	for _, c := range f.contributions { // the evidence moves with the statement
		if c.RecordID == from {
			c.RecordID = into
		}
	}
	return nil
}

func (f *fakeDriver) RemoveTags(ctx context.Context, ids []string, tags ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		r := f.records[id]
		if r == nil {
			continue
		}
		kept := r.Tags[:0:0]
		for _, t := range r.Tags {
			if !containsStr(tags, t) {
				kept = append(kept, t)
			}
		}
		r.Tags = kept
	}
	return nil
}

// ApplyCorrection makes `candidate` the correction of `older`.
func (f *fakeDriver) ApplyCorrection(ctx context.Context, candidate, older string, confidence float64, drop, add []string, now time.Time) error {
	if candidate == older {
		return domain.NewAlayaError(domain.ErrInvalidInput, "apply correction: a record cannot correct itself")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.requireActiveLocked("apply correction", candidate, older); err != nil {
		return err
	}
	c, o := f.records[candidate], f.records[older]
	o.Status, o.SupersededBy, o.ValidTo, o.UpdatedAt = domain.MemoryStatusSuperseded, candidate, &now, now
	kept := c.Tags[:0:0]
	for _, t := range c.Tags {
		if !containsStr(drop, t) {
			kept = append(kept, t)
		}
	}
	c.Tags = append(kept, add...)
	c.Supersedes, c.Confidence, c.UpdatedAt = older, confidence, now
	return nil
}

// requireActiveLocked is the engine's guard on the fake, under the held
// lock: an unknown row is not found, a non-active one a conflict.
func (f *fakeDriver) requireActiveLocked(what string, ids ...string) error {
	for _, id := range ids {
		r := f.records[id]
		if r == nil {
			return domain.NewAlayaError(domain.ErrNotFound, "%s: %s not found", what, id)
		}
		if r.Status != domain.MemoryStatusActive {
			return domain.NewAlayaError(domain.ErrConflict, "%s: %s is not active", what, id)
		}
	}
	return nil
}

// RedundantEvidence: the ledger on the fake — a record backs a relationship
// when a contribution's record_ids names it; it is redundant when another
// record backs that relationship too.
func (f *fakeDriver) RedundantEvidence(ctx context.Context, ids []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cited := map[string]map[string]bool{}
	for _, c := range f.relContribs {
		if cited[c.RelID] == nil {
			cited[c.RelID] = map[string]bool{}
		}
		for _, id := range c.RecordIDs {
			cited[c.RelID][id] = true
		}
	}
	var out []string
	for _, id := range ids {
		for _, c := range f.relContribs {
			if !containsStr(c.RecordIDs, id) {
				continue
			}
			others := false
			for other := range cited[c.RelID] {
				if other != id {
					others = true
					break
				}
			}
			if others {
				out = append(out, id)
				break
			}
		}
	}
	sort.Strings(out)
	return out, nil
}
