package alaya

import (
	"context"

	"zbot/zh/domain"
)

// Operator forget on the fake driver (R4): the same removals and the same
// reference cleanup as the real one.

func removeString(xs []string, x string) []string {
	out := xs[:0:0]
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

func (f *fakeDriver) forgetRecordLocked(id string, counts *domain.ForgetCounts) {
	if _, ok := f.records[id]; !ok {
		return
	}
	delete(f.records, id)
	counts.Records++
	for cid, c := range f.contributions {
		if c.RecordID == id {
			delete(f.contributions, cid)
			counts.Contributions++
		}
	}
	for _, rc := range f.relContribs {
		if len(rc.RecordIDs) != len(removeString(rc.RecordIDs, id)) {
			rc.RecordIDs = removeString(rc.RecordIDs, id)
		}
	}
	for _, r := range f.records { // the supersede links of the neighbours
		if r.Supersedes == id {
			r.Supersedes = ""
		}
		if r.SupersededBy == id {
			r.SupersededBy = ""
		}
	}
}

func (f *fakeDriver) forgetRelationshipLocked(id string, counts *domain.ForgetCounts) {
	for k, rel := range f.relationships {
		if rel.ID != id {
			continue
		}
		delete(f.relationships, k)
		counts.Relationships++
	}
	for cid, rc := range f.relContribs {
		if rc.RelID == id {
			delete(f.relContribs, cid)
			counts.Contributions++
		}
	}
}

func (f *fakeDriver) forgetEntityLocked(id string, counts *domain.ForgetCounts) {
	if _, ok := f.entities[id]; !ok {
		return
	}
	for _, rel := range f.relationships { // its edges, both ways, with their ledger rows
		if rel.From == id || rel.To == id {
			f.forgetRelationshipLocked(rel.ID, counts)
		}
	}
	for _, r := range f.records { // every mention
		if len(r.Entities) != len(removeString(r.Entities, id)) {
			r.Entities = removeString(r.Entities, id)
			counts.Mentions++
		}
	}
	e := f.entities[id]
	delete(f.entities, id)
	if f.byNormalName[e.NormalizedName] == id {
		delete(f.byNormalName, e.NormalizedName)
	}
	for _, a := range e.Aliases {
		if f.byNormalName[a] == id {
			delete(f.byNormalName, a)
		}
	}
	counts.Entities++
}

func (f *fakeDriver) ForgetRecord(ctx context.Context, id string) (domain.ForgetCounts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.records[id]; !ok {
		return domain.ForgetCounts{}, domain.NewAlayaError(domain.ErrNotFound, "no record %s", id)
	}
	var c domain.ForgetCounts
	f.forgetRecordLocked(id, &c)
	return c, nil
}

func (f *fakeDriver) ForgetRelationship(ctx context.Context, id string) (domain.ForgetCounts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var c domain.ForgetCounts
	f.forgetRelationshipLocked(id, &c)
	if c.Relationships == 0 {
		return c, domain.NewAlayaError(domain.ErrNotFound, "no relationship %s", id)
	}
	return c, nil
}

func (f *fakeDriver) ForgetEntity(ctx context.Context, id string) (domain.ForgetCounts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.entities[id]; !ok {
		return domain.ForgetCounts{}, domain.NewAlayaError(domain.ErrNotFound, "no entity %s", id)
	}
	var c domain.ForgetCounts
	f.forgetEntityLocked(id, &c)
	return c, nil
}

func (f *fakeDriver) ForgetRealm(ctx context.Context, realm domain.MemoryRealm) (domain.ForgetCounts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var c domain.ForgetCounts
	for id, r := range f.records {
		if r.Realm == realm {
			f.forgetRecordLocked(id, &c)
		}
	}
	for id, rel := range f.relationships {
		if rel.Realm == realm {
			f.forgetRelationshipLocked(id, &c)
		}
	}
	for id, e := range f.entities { // an entity with no reference left goes too
		if e.Realm == realm && !f.referencedLocked(id) {
			f.forgetEntityLocked(id, &c)
		}
	}
	return c, nil
}

// referencedLocked reports an entity some record or edge still names.
func (f *fakeDriver) referencedLocked(id string) bool {
	for _, r := range f.records {
		if containsStr(r.Entities, id) {
			return true
		}
	}
	for _, rel := range f.relationships {
		if rel.From == id || rel.To == id {
			return true
		}
	}
	return false
}

func (f *fakeDriver) PruneSupersededResourceRows(ctx context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for id, r := range f.records {
		if r.Status == domain.MemoryStatusSuperseded && r.Kind.IsResourceKind() {
			delete(f.records, id)
			for cid, c := range f.contributions {
				if c.RecordID == id {
					delete(f.contributions, cid)
				}
			}
			n++
		}
	}
	return n, nil
}

func (f *fakeDriver) RecomputeEntityCounts(ctx context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	counts := map[string]int64{}
	for _, r := range f.records {
		if r.Status != domain.MemoryStatusActive {
			continue
		}
		for _, id := range r.Entities {
			counts[id]++
		}
	}
	n := 0
	for id, e := range f.entities {
		if e.MentionCount != counts[id] {
			e.MentionCount = counts[id]
			n++
		}
	}
	return n, nil
}
