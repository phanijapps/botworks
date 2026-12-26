// The fake driver's distillation transaction: a snapshot of every map,
// restored on any failure, with step-targeted fault injection — the
// same contract as the real driver's withTx (knowledge-ontology D-O9).
package alaya

import (
	"context"
	"strings"
	"time"

	"zbot/shard/memory/textutil"
	"zbot/zh/domain"
)

// ApplyDistillation commits a session's batch in one transaction: the
// maps are snapshotted and restored on any failure, so a mid-batch
// failure leaves nothing behind — the same contract as the real driver.
// failAt names the step whose write fails ("" = none), for the rollback
// tests.
func (f *fakeDriver) ApplyDistillation(ctx context.Context, b domain.DistillationBatch) (domain.DistillationOutcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	snap := f.snapshotLocked()
	restore := func() { f.restoreLocked(snap) }
	marked, attempts, dead, merr := f.DistilledLocked(ctx, b.Session)
	if merr != nil {
		return domain.DistillationOutcome{}, merr
	}
	if marked && (attempts == 0 || dead) { // a failed-attempt marker is retryable
		return domain.DistillationOutcome{}, domain.NewAlayaError(domain.ErrConflict, "session %s is already distilled", b.Session)
	}
	fail := func(step string) error {
		if f.failAt == step {
			f.failAt = ""
			restore()
			return domain.NewAlayaError(domain.ErrUnavailable, "injected failure at %s", step)
		}
		return nil
	}
	var out domain.DistillationOutcome
	for i := range b.Votes {
		f.recordProposalLocked(&b.Votes[i])
	}
	if err := fail("votes"); err != nil {
		return domain.DistillationOutcome{}, err
	}
	for _, t := range b.NewTypes {
		f.insertProposedTypeLocked(t)
	}
	for _, id := range b.Accepts { // the registry transitions first (the real driver's order)
		if err := f.setOntologyStatusLocked(id, domain.TypeAccepted, domain.OriginProposal, "votes"); err != nil {
			restore()
			return domain.DistillationOutcome{}, err
		}
	}
	now := time.Now().UTC()
	for _, e := range b.Entities {
		got, err := f.upsertEntityLocked(ctx, e, now)
		if err != nil {
			restore()
			return domain.DistillationOutcome{}, err
		}
		out.Entities = append(out.Entities, got)
	}
	if err := fail("entities"); err != nil {
		return domain.DistillationOutcome{}, err
	}
	for _, op := range b.Observations {
		if err := f.applyObservationLocked(ctx, &op); err != nil {
			restore()
			return domain.DistillationOutcome{}, err
		}
	}
	if err := fail("observations"); err != nil {
		return domain.DistillationOutcome{}, err
	}
	for i := range b.Relationships {
		for _, end := range []string{b.Relationships[i].From, b.Relationships[i].To} { // the real driver's rule: a dangling endpoint fails the batch
			if _, ok := f.entities[end]; !ok {
				restore()
				return domain.DistillationOutcome{}, domain.NewAlayaError(domain.ErrInvalidInput, "relationship endpoint %s does not exist", end)
			}
		}
		// the live registry wins: the effective verb must be accepted NOW (after this batch's promotions)
		if _, found, err := f.resolveOntologyTypeLocked(domain.KindRelation, b.Relationships[i].Type); err != nil {
			restore()
			return domain.DistillationOutcome{}, err
		} else if !found {
			restore()
			return domain.DistillationOutcome{}, domain.NewAlayaError(domain.ErrInvalidInput, "relation type %q is no longer accepted", b.Relationships[i].Type)
		}
		var unit *domain.RelationshipContribution
		if i < len(b.Contributions) {
			unit = &b.Contributions[i]
		}
		rel, err := f.connectRelationshipLocked(ctx, &b.Relationships[i], unit, now)
		if err != nil {
			restore()
			return domain.DistillationOutcome{}, err
		}
		out.Relationships = append(out.Relationships, rel)
	}
	if err := fail("relationships"); err != nil {
		return domain.DistillationOutcome{}, err
	}
	if err := f.MarkDistilledLocked(ctx, b.Session, 0, false); err != nil {
		restore()
		return domain.DistillationOutcome{}, err
	}
	if err := fail("marker"); err != nil { // the marker's own failure: the marker must not survive
		_ = f.MarkDistilledLocked(ctx, b.Session, 0, false)
		restore()
		return domain.DistillationOutcome{}, domain.NewAlayaError(domain.ErrUnavailable, "injected failure at marker")
	}
	out.Votes = len(b.Votes)
	out.Accepted = append([]string(nil), b.Accepts...)
	return out, nil
}

type fakeSnapshot struct {
	records, contributions, entities, relationships, embeddings, proposals, types, byName, markers, relContribs map[string]any
}

func (f *fakeDriver) snapshotLocked() fakeSnapshot {
	toAny := func(m map[string]*domain.TypeProposal) map[string]any {
		out := map[string]any{}
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	return fakeSnapshot{
		records: copyRec(f.records), contributions: copyContrib(f.contributions), entities: copyEnt(f.entities),
		relationships: copyRel(f.relationships), embeddings: copyEmb(f.embeddings), markers: copyMarkers(f.markers),
		byName: copyStr(f.byNormalName), proposals: toAny(f.ontologyLocked().proposals), types: copyTypes(f.ontologyLocked().types),
		relContribs: copyRelContrib(f.relContribs),
	}
}

func copyRec(m map[string]*domain.MemoryRecord) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyContrib(m map[string]*domain.MemoryContribution) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyEnt(m map[string]*domain.Entity) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyRel(m map[string]*domain.Relationship) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyEmb(m map[string][]float64) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyMarkers(m map[string]markerTuple) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyStr(m map[string]string) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyTypes(m map[string]*domain.OntologyType) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (f *fakeDriver) restoreLocked(s fakeSnapshot) {
	f.records = map[string]*domain.MemoryRecord{}
	for k, v := range s.records {
		f.records[k] = v.(*domain.MemoryRecord)
	}
	f.contributions = map[string]*domain.MemoryContribution{}
	for k, v := range s.contributions {
		f.contributions[k] = v.(*domain.MemoryContribution)
	}
	f.entities = map[string]*domain.Entity{}
	for k, v := range s.entities {
		f.entities[k] = v.(*domain.Entity)
	}
	f.relationships = map[string]*domain.Relationship{}
	for k, v := range s.relationships {
		f.relationships[k] = v.(*domain.Relationship)
	}
	f.relContribs = map[string]*domain.RelationshipContribution{}
	for k, v := range s.relContribs {
		f.relContribs[k] = v.(*domain.RelationshipContribution)
	}
	f.embeddings = map[string][]float64{}
	for k, v := range s.embeddings {
		f.embeddings[k] = v.([]float64)
	}
	f.markers = map[string]markerTuple{}
	for k, v := range s.markers {
		f.markers[k] = v.(markerTuple)
	}
	f.byNormalName = map[string]string{}
	for k, v := range s.byName {
		f.byNormalName[k] = v.(string)
	}
	f.ontologyLocked().proposals = map[string]*domain.TypeProposal{}
	for k, v := range s.proposals {
		f.ontologyLocked().proposals[k] = v.(*domain.TypeProposal)
	}
	f.ontologyLocked().types = map[string]*domain.OntologyType{}
	for k, v := range s.types {
		f.ontologyLocked().types[k] = v.(*domain.OntologyType)
	}
}

// upsertEntityLocked is UpsertEntityByName for a transaction body.
func (f *fakeDriver) upsertEntityLocked(ctx context.Context, e domain.EntityUpsert, now time.Time) (domain.Entity, error) {
	root := e.Type
	if root == "" {
		root = domain.EntityOther
	}
	precise := e.OntologyType
	if precise == "" {
		precise = root
	}
	norm := textutil.NormalizeText(e.Name)
	if e.ID != "" { // the resolved reference first (G2c P1-5)
		if ex, ok := f.entities[e.ID]; ok {
			return f.bumpEntityLocked(e, ex, precise, norm, now)
		}
	}
	if id, ok := f.byNormalName[norm]; ok {
		return f.bumpEntityLocked(e, f.entities[id], precise, norm, now)
	}
	// a NEW row's type must be accepted NOW (after this batch's promotions — G2b)
	if _, found, err := f.resolveOntologyTypeLocked(domain.KindEntity, string(precise)); err != nil {
		return domain.Entity{}, err
	} else if !found {
		return domain.Entity{}, domain.NewAlayaError(domain.ErrInvalidInput, "type %q is no longer accepted", precise)
	}
	id := EntityIDForName(norm) // deterministic, like the real driver
	conf := 0.5
	if e.Confidence != nil {
		conf = domain.Clamp01(*e.Confidence)
	}
	realm := normalizeRealm(e.Realm)
	mentions := int64(1)
	if e.Mentions > 0 { // B4: born with the observations of this batch that list it
		mentions = int64(e.Mentions)
	}
	ex := &domain.Entity{ID: id, Type: root, OntologyType: precise, Name: strings.TrimSpace(e.Name), NormalizedName: norm,
		Realm: realm, VisibleIn: []domain.MemoryRealm{realm}, // born in the asserting realm, visible there (R1)
		Confidence: conf, MentionCount: mentions, LastMentionedAt: &now}
	for _, a := range e.Aliases {
		if an := textutil.NormalizeText(a); an != "" && an != norm {
			f.byNormalName[an] = id
			ex.Aliases = appendUnique(ex.Aliases, an)
		}
	}
	f.entities[id] = ex
	f.byNormalName[norm] = id
	return *ex, nil
}

// applyObservationLocked applies one prepared op (the fake's
// ApplyObservations body, unlocked).
func (f *fakeDriver) applyObservationLocked(ctx context.Context, op *domain.ObservationOp) error {
	if op.Create != nil {
		rec := *op.Create
		f.records[rec.ID] = &rec
		if op.Supersedes != "" { // X2: the correction replaces its target, inside the batch's transaction
			if old, ok := f.records[op.Supersedes]; ok && old.Status == domain.MemoryStatusActive {
				old.Status = domain.MemoryStatusSuperseded
				old.SupersededBy = rec.ID
				if !op.SupersedesAt.IsZero() {
					t := op.SupersedesAt // X3: the target was true until now
					old.ValidTo = &t
				}
			}
		}
	} else if op.MergeID != "" {
		rec, ok := f.records[op.MergeID]
		if !ok {
			return domain.NewAlayaError(domain.ErrNotFound, "record %s not found", op.MergeID)
		}
		cp := *rec // copy-on-write
		rec = &cp
		f.records[op.MergeID] = rec
		rec.Confidence = op.NewConfidence
		rec.MentionCount++
		rec.LastConfirmedAt = &op.LastConfirmed
		rec.UpdatedAt = op.Updated
		for _, e := range op.AddEntities {
			rec.Entities = appendUnique(rec.Entities, e)
		}
	}
	if op.Contribution != nil {
		f.putContributionLocked(op.Contribution)
	}
	return nil
}

// connectRelationshipLocked is the service's Connect for a transaction body.
// connectRelationshipLocked writes the batch's edge with its unit through
// the shared observe (identity checked before convergence).
func (f *fakeDriver) connectRelationshipLocked(ctx context.Context, rel *domain.Relationship, unit *domain.RelationshipContribution, now time.Time) (domain.Relationship, error) {
	got, _, err := f.observeLocked(rel, unit, now)
	return got, err
}

func newRelID(from, to, typ string) string { return newID("rel") }

// bumpEntityLocked is the existing-row branch of the typed upsert (the
// real driver's rule: a new assignment must be accepted NOW).
func (f *fakeDriver) bumpEntityLocked(e domain.EntityUpsert, ex *domain.Entity, precise domain.EntityType, norm string, now time.Time) (domain.Entity, error) {
	if precise != ex.OntologyType {
		if _, found, err := f.resolveOntologyTypeLocked(domain.KindEntity, string(precise)); err != nil {
			return domain.Entity{}, err
		} else if !found {
			return domain.Entity{}, domain.NewAlayaError(domain.ErrInvalidInput, "type %q is no longer accepted", precise)
		}
	}
	cp := *ex           // copy-on-write: the snapshot's pointer keeps the pre-batch value
	if cp.Realm == "" { // a row from before realms: the first realm that asserts it claims it
		cp.Realm = normalizeRealm(e.Realm)
	}
	visibleNow(&cp, e.Realm) // the asserting realm sees it from now on (R1)
	for _, a := range e.Aliases {
		if an := textutil.NormalizeText(a); an != "" && an != norm && an != ex.NormalizedName {
			f.byNormalName[an] = ex.ID
			cp.Aliases = appendUnique(cp.Aliases, an)
		}
	}
	mentions := e.Mentions
	if mentions <= 0 {
		mentions = 1
	}
	cp.MentionCount += int64(mentions) // B4: the observations of the batch that list it, not one per upsert
	cp.LastMentionedAt = &now
	if precise != cp.OntologyType {
		cp.OntologyType = precise
	}
	f.entities[ex.ID] = &cp
	return cp, nil
}
