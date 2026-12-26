package alaya

import (
	"context"
	"sort"
	"time"
	"zbot/shard/memory/typeref"

	"zbot/shard/memory/alaya/internal/ladybug"
	"zbot/zh/domain"
)

// The fake driver's ontology registry: the same rows the LadybugDB
// driver keeps, in memory, seeded like the real one — so the service
// layer's rules are tested on the fake exactly as they run on the engine.
type fakeOntology struct {
	types     map[string]*domain.OntologyType // by id
	proposals map[string]*domain.TypeProposal // by id (type|session)
}

func newFakeOntology() *fakeOntology {
	o := &fakeOntology{types: map[string]*domain.OntologyType{}, proposals: map[string]*domain.TypeProposal{}}
	now := time.Now().UTC()
	for _, t := range ladybug.SeedTypes() { // the one seed list
		cp := t
		cp.ID = string(t.Kind) + ":" + t.Key
		cp.Status, cp.Origin, cp.DecidedBy, cp.Revision = domain.TypeAccepted, domain.OriginSeed, "seed", 1
		cp.CreatedAt, cp.UpdatedAt = now, now
		o.types[cp.ID] = &cp
	}
	return o
}

func (f *fakeDriver) ListOntologyTypes(ctx context.Context, kind, status string, limit int, cursor string) (domain.OntologyTypePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	o := f.ontologyLocked()
	var list []domain.OntologyType
	for _, t := range o.types {
		if (kind == "" || string(t.Kind) == kind) && (status == "" || string(t.Status) == status) {
			cp := *t
			f.fillCountsLocked(&cp)
			list = append(list, cp)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	if cursor != "" {
		for i, t := range list {
			if t.ID > cursor {
				list = list[i:]
				goto cut
			}
		}
		list = nil
	}
cut:
	page := domain.OntologyTypePage{Items: []domain.OntologyType{}}
	for _, t := range list {
		if len(page.Items) == limit {
			page.NextCursor = page.Items[limit-1].ID
			break
		}
		page.Items = append(page.Items, t)
	}
	return page, nil
}

func (f *fakeDriver) GetOntologyType(ctx context.Context, id string) (domain.OntologyType, []domain.TypeProposal, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.ontologyLocked()
	t, ok := o.types[id]
	if !ok {
		return domain.OntologyType{}, nil, false, nil
	}
	cp := *t
	f.fillCountsLocked(&cp)
	var props []domain.TypeProposal
	for _, p := range o.proposals {
		if p.TypeID == id {
			props = append(props, *p)
		}
	}
	sort.Slice(props, func(i, j int) bool { return proposalLess(props[i], props[j]) }) // the real driver's ORDER BY created_at, session_id (the map's order is random — never relied upon)
	return cp, props, true, nil
}

// proposalLess is the proposal order: created_at, then session_id — a
// total order, the real driver's ORDER BY.
func proposalLess(a, b domain.TypeProposal) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	return a.SessionID < b.SessionID
}

func (f *fakeDriver) ResolveOntologyType(ctx context.Context, kind domain.OntologyKind, nameOrAlias string) (domain.OntologyType, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.resolveOntologyTypeLocked(kind, nameOrAlias)
}

// resolveOntologyTypeLocked is ResolveOntologyType for a transaction body.
func (f *fakeDriver) resolveOntologyTypeLocked(kind domain.OntologyKind, nameOrAlias string) (domain.OntologyType, bool, error) {
	n := typeref.Normalize(nameOrAlias)
	if n == "" {
		return domain.OntologyType{}, false, nil
	}
	for _, t := range f.ontologyLocked().types {
		if t.Kind == kind && t.Status == domain.TypeAccepted && typeref.Matches(n, t.Key, t.Name, t.Aliases) {
			return *t, true, nil
		}
	}
	return domain.OntologyType{}, false, nil
}

func (f *fakeDriver) OntologyAncestors(ctx context.Context, id string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ontologyAncestorsLocked(id)
}

func (f *fakeDriver) ontologyAncestorsLocked(id string) ([]string, error) {
	chain := []string{}
	cur := id
	seen := map[string]bool{}
	for i := 0; i <= domain.MaxTypeDepth+1 && cur != ""; i++ {
		t, ok := f.ontologyLocked().types[cur]
		if !ok {
			return nil, domain.NewAlayaError(domain.ErrInvalidInput, "ontology type %q does not exist", cur)
		}
		if seen[cur] {
			return nil, domain.NewAlayaError(domain.ErrInvalidInput, "ontology hierarchy has a cycle at %q", cur)
		}
		seen[cur] = true
		chain = append(chain, cur)
		cur = ""
		if t.ParentKey != "" { // parent_key is the parent's KEY: qualify it with the kind
			cur = string(t.Kind) + ":" + t.ParentKey
		}
	}
	if cur != "" {
		return nil, domain.NewAlayaError(domain.ErrInvalidInput, "ontology hierarchy under %q is deeper than %d", id, domain.MaxTypeDepth)
	}
	return chain, nil
}

func (f *fakeDriver) CountOntologyTypes(ctx context.Context, status domain.OntologyStatus) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.countOntologyTypesLocked(status), nil
}

func (f *fakeDriver) countOntologyTypesLocked(status domain.OntologyStatus) int {
	n := 0
	for _, t := range f.ontologyLocked().types {
		if t.Status == status {
			n++
		}
	}
	return n
}

// RecordProposalsLocked is RecordProposals for a transaction body (the
// caller holds f.mu).
func (f *fakeDriver) RecordProposalsLocked(ctx context.Context, proposals []domain.TypeProposal) error {
	for i := range proposals {
		f.recordProposalLocked(&proposals[i])
	}
	return nil
}

// InsertProposedTypeLocked is InsertProposedType for a transaction body.
func (f *fakeDriver) InsertProposedTypeLocked(ctx context.Context, t domain.OntologyType) error {
	f.insertProposedTypeLocked(t)
	return nil
}

// SetOntologyStatusLocked is SetOntologyStatus for a transaction body.
func (f *fakeDriver) SetOntologyStatusLocked(ctx context.Context, id string, status domain.OntologyStatus, origin domain.OntologyOrigin, decidedBy string) error {
	return f.setOntologyStatusLocked(id, status, origin, decidedBy)
}

func (f *fakeDriver) RecordProposals(ctx context.Context, proposals []domain.TypeProposal) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range proposals {
		f.recordProposalLocked(&proposals[i])
	}
	return nil
}

func (f *fakeDriver) recordProposalLocked(p *domain.TypeProposal) {
	o := f.ontologyLocked()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	id := p.TypeID + "|" + p.SessionID
	cp := *p // a session's latest proposal wins
	if old, exists := o.proposals[id]; exists {
		cp.CreatedAt = old.CreatedAt
	}
	o.proposals[id] = &cp
}

func (f *fakeDriver) InsertProposedType(ctx context.Context, t domain.OntologyType) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.insertProposedTypeLocked(t)
	return nil
}

func (f *fakeDriver) insertProposedTypeLocked(t domain.OntologyType) {
	o := f.ontologyLocked()
	if _, exists := o.types[t.ID]; exists {
		return
	}
	now := time.Now().UTC()
	cp := t
	cp.Name = t.Key
	cp.Aliases = nil
	cp.Status, cp.Origin, cp.Revision = domain.TypeProposed, domain.OriginProposal, 1
	cp.CreatedAt, cp.UpdatedAt = now, now
	o.types[cp.ID] = &cp
}

func (f *fakeDriver) SetOntologyStatus(ctx context.Context, id string, status domain.OntologyStatus, origin domain.OntologyOrigin, decidedBy string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.setOntologyStatusLocked(id, status, origin, decidedBy)
}

func (f *fakeDriver) setOntologyStatusLocked(id string, status domain.OntologyStatus, origin domain.OntologyOrigin, decidedBy string) error {
	o := f.ontologyLocked()
	t, ok := o.types[id]
	if !ok {
		return domain.NewAlayaError(domain.ErrUnavailable, "ontology type %q does not exist", id)
	}
	now := time.Now().UTC()
	cp := *t // copy-on-write: a snapshot's pointer keeps the pre-batch row (a failed crossing vote must not leak the promotion)
	cp.Status, cp.Origin, cp.DecidedBy, cp.DecidedAt, cp.Revision, cp.UpdatedAt = status, origin, decidedBy, &now, t.Revision+1, now
	o.types[id] = &cp
	return nil
}

// fillCountsLocked derives support and usage (the same queries as the
// real driver, in memory).
func (f *fakeDriver) fillCountsLocked(t *domain.OntologyType) {
	o := f.ontologyLocked()
	sessions := map[string]bool{}
	for _, p := range o.proposals {
		if p.TypeID == t.ID && p.Valid {
			sessions[p.SessionID] = true
		}
	}
	t.Support = len(sessions)
	n := 0
	if t.Kind == domain.KindEntity {
		for _, e := range f.entities {
			if e.OntologyType == domain.EntityType(t.Key) || (e.OntologyType == "" && e.Type == domain.EntityType(t.Key)) {
				n++
			}
		}
	} else {
		for _, r := range f.relationships {
			if r.Type == t.Key {
				n++
			}
		}
	}
	t.Usage = n
}

func (f *fakeDriver) ontologyLocked() *fakeOntology {
	if f.onto == nil {
		f.onto = newFakeOntology()
	}
	return f.onto
}

// MarkDistilledLocked is MarkDistilled for a transaction body (the
// caller holds f.mu — never re-lock here).
func (f *fakeDriver) MarkDistilledLocked(ctx context.Context, sessionID string, attempts int, deadLetter bool) error {
	f.markers[sessionID] = markerTuple{attempts: attempts, dead: deadLetter, at: time.Now().UTC()} // the success marker: no reason
	return nil
}

// DistilledLocked reports a session's marker for a transaction body
// (the caller holds f.mu).
func (f *fakeDriver) Distilled(ctx context.Context, sessionID string) (bool, int, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.DistilledLocked(ctx, sessionID)
}

func (f *fakeDriver) DistilledLocked(ctx context.Context, sessionID string) (bool, int, bool, error) {
	m, ok := f.markers[sessionID]
	if !ok {
		return false, 0, false, nil
	}
	return true, m.attempts, m.dead, nil
}
