package alaya

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"zbot/shard/memory/textutil"
	"zbot/zh/domain"
)

// The distiller's single transaction at the service layer
// (knowledge-ontology D-O5, D-O9): validate the extraction against the
// registry with READS, prepare every write, then hand ONE batch to the
// driver, which commits it whole — and emit ONE outcome event.

// DistillationExtraction is the distiller's validated JSON, as the
// model produced it: observations, entities (names + the type the model
// used), relationships (names + type) and proposed types.
type DistillationExtraction struct {
	Observations  []domain.Observation
	Entities      []DistillationEntity
	Relationships []DistillationRelationship
	ProposedTypes []ProposedType
}

// DistillationEntity is one extracted entity: the type NAME the model
// used (an accepted key, name or alias, or one of the extraction's own
// proposals).
type DistillationEntity struct {
	Name       string
	Type       string
	Aliases    []string
	Confidence *float64
}

// DistillationRelationship is one extracted relationship by entity names.
type DistillationRelationship struct {
	From string
	To   string
	Type string
	// EvidenceSlots are ORIGINAL zero-based slots into the extraction's
	// observations (distill-relations D-R4); Basis is stated | implied |
	// inferred.
	EvidenceSlots []int
	Basis         string
}

// ApplyDistillation validates and commits one session's extraction in one
// transaction. Before any write it returns *domain.UndeclaredTypes when
// the extraction uses a type that is neither accepted nor proposed in it
// (the distiller runs its correction completion and calls again). A
// session already distilled is an ErrConflict (re-runs cannot double-
// apply). Exactly one AlayaToolInvoked is emitted, after commit or
// rollback.
func (s *System) ApplyDistillation(ctx context.Context, session string, x DistillationExtraction, host domain.AlayaHostContext) (domain.DistillationOutcome, error) {
	if session == "" {
		return domain.DistillationOutcome{}, domain.NewAlayaError(domain.ErrInvalidInput, "session is required")
	}
	host.SessionID = session
	// s.mu is held through preparation AND the driver's commit: the registry
	// cannot move between them (a retirement in the gap would let the batch
	// write a type the operator just retired — G2 P1-2). The event is
	// published after the release.
	s.mu.Lock()
	batch, results, report, err := s.prepareDistillationLocked(ctx, session, x, host)
	var out domain.DistillationOutcome
	if err == nil {
		out, err = s.store.ApplyDistillation(ctx, batch)
	}
	committed := err == nil
	s.mu.Unlock()
	if committed {
		out.Results = results
		out.Proposals = s.proposalAccount(x, report)
		out.Affected = affectedIDs(batch, out)
	}
	s.emitOutcome(ctx, host, batch, out.Affected, err)
	return out, err
}

// affectedIDs is the event's payload from the COMMITTED outcome: the
// entity ids, the record ids (created and merged), the relationship ids,
// the registry ids the batch touched.
func affectedIDs(b domain.DistillationBatch, out domain.DistillationOutcome) []string {
	ids := []string{}
	for _, e := range out.Entities {
		ids = append(ids, e.ID)
	}
	for _, r := range out.Relationships {
		ids = append(ids, r.ID)
	}
	for _, op := range b.Observations {
		if op.Create != nil {
			ids = append(ids, op.Create.ID)
		} else if op.MergeID != "" {
			ids = append(ids, op.MergeID)
		}
	}
	ids = append(ids, b.Accepts...)
	return ids
}

// prepareDistillation does everything with reads: the proposals (votes,
// promotion, usable types), the entity types (accepted, proposed, or
// undeclared → refusal), the entities (with refinement), the observation
// ops (with an overlay of the entities about to exist), the relationship
// endpoints. It holds s.mu throughout so the registry cannot move under
// it; the driver revalidates inside the transaction anyway.
// prepareDistillation is prepareDistillationLocked under the lock (tests).
func (s *System) prepareDistillation(ctx context.Context, session string, x DistillationExtraction, host domain.AlayaHostContext) (domain.DistillationBatch, []domain.RememberResult, proposalReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prepareDistillationLocked(ctx, session, x, host)
}

// prepareDistillationLocked: the caller holds s.mu. Terminal markers
// (a committed success, a dead-letter) refuse the batch; a FAILED-ATTEMPT
// marker is retryable (G2 P1-1) — the commit replaces it with success.
func (s *System) prepareDistillationLocked(ctx context.Context, session string, x DistillationExtraction, host domain.AlayaHostContext) (domain.DistillationBatch, []domain.RememberResult, proposalReport, error) {
	drv := s.store
	if s.closed || drv == nil {
		return domain.DistillationBatch{}, nil, nil, closedErr
	}
	batch := domain.DistillationBatch{Session: session}
	if marked, attempts, dead, err := drv.Distilled(ctx, session); err != nil { // the driver lock, before the transaction
		return batch, nil, nil, err
	} else if marked && (attempts == 0 || dead) {
		return batch, nil, nil, domain.NewAlayaError(domain.ErrConflict, "session %s is already distilled", session)
	}
	// 1. the proposals — evaluated with reads only: their votes, new
	//    pending rows and promotions accumulate into the batch, and the
	//    report (kept — it carries every proposal's verdict) says what each
	//    proposed name's dependents carry (distill-relations D-R2a)
	report := proposalReport{}
	registryWrites, overlay, err := s.applyProposalsLocked(ctx, drv, session, host, x.ProposedTypes, report)
	if err != nil {
		return batch, nil, nil, err
	}
	batch.Votes, batch.NewTypes, batch.Accepts = registryWrites.Votes, registryWrites.NewTypes, registryWrites.Accepts
	// 2. the entity types: accepted, or a proposal's usable type, or
	//    undeclared — an entity whose only type is a REFUSED proposal with
	//    no verified ancestor is omitted and reported (never typed other)
	usable := map[string]domain.OntologyType{} // by the entity's name
	accepted := s.acceptedKeysLocked(ctx, drv, domain.KindEntity)
	var undeclared []string
	omitted := map[string]bool{} // entity name → omitted
	for i := range x.Entities {
		name := x.Entities[i].Type
		if name == "" {
			name = "other"
		}
		if t, found, err := drv.ResolveOntologyType(ctx, domain.KindEntity, name); err != nil {
			return batch, nil, nil, err
		} else if found {
			usable[x.Entities[i].Name] = t
			continue
		}
		if out, ok := report[normalizeTypeName(name)+"|"+string(domain.KindEntity)]; ok && out.Usable.ID != "" {
			usable[x.Entities[i].Name] = out.Usable
			continue
		}
		if out, ok := report[normalizeTypeName(name)+"|"+string(domain.KindEntity)]; ok && out.Omit {
			omitted[x.Entities[i].Name] = true
			continue
		}
		undeclared = append(undeclared, name)
	}
	// 2b. the verbs — the KINDED preflight collects both label sets before
	//     anything returns (distill-relations D-R2a): an accepted relation
	//     type, or a pending one with its matching proposal in THIS
	//     extraction (used under its accepted parent), is usable; a retired
	//     key never falls back; undeclared and retired go to the correction
	//     together with the entity labels.
	verdicts := map[string]relVerdict{} // by the raw verb
	var badVerbs, retiredVerbs []string
	for _, r := range x.Relationships {
		if _, done := verdicts[r.Type]; done {
			continue
		}
		if !validRelType(r.Type) {
			continue // malformed: skipped and reported in the loop below, never a correction label
		}
		v, verdict, err := s.relationVerdictLocked(ctx, drv, r.Type, report, overlay)
		if err != nil {
			return batch, nil, nil, err
		}
		switch verdict {
		case verbUsable:
			verdicts[r.Type] = v
		case verbRetired:
			retiredVerbs = append(retiredVerbs, r.Type)
		default:
			badVerbs = append(badVerbs, r.Type)
		}
	}
	if len(undeclared) > 0 || len(badVerbs) > 0 || len(retiredVerbs) > 0 {
		return batch, nil, nil, &domain.UndeclaredTypes{Names: undeclared, Accepted: accepted, Relations: badVerbs, Retired: retiredVerbs, AcceptedRelations: s.acceptedKeysLocked(ctx, drv, domain.KindRelation)}
	}
	// an omitted entity that already exists keeps its row — but nothing in
	// this batch may link TO it: its id is known here, dropped from every
	// mention and relationship below (G2b)
	omittedIDs := map[string]bool{}
	for name := range omitted {
		if e, found, err := drv.ResolveEntity(ctx, name); err != nil {
			return batch, nil, nil, err
		} else if found {
			omittedIDs[e.ID] = true
		}
	}
	// 3. the entities, with refinement against what exists (the declaration
	//    check first — distill-relations D-R3)
	if err := s.refuseAliasedDeclarations(ctx, drv, x.Entities, omitted); err != nil {
		return batch, nil, nil, err
	}
	pending := map[string]string{} // normalized name → the id a new entity will have
	now := time.Now().UTC()
	seen := map[string]bool{}
	for i := range x.Entities {
		e := x.Entities[i]
		norm := textutil.NormalizeText(e.Name)
		if norm == "" || seen[norm] || omitted[e.Name] {
			continue
		}
		seen[norm] = true
		// the omitted entity under ANOTHER spelling (an alias, an id): the
		// row is neither bumped nor re-typed by this batch (G2c P1-3)
		if ex, found, err := drv.ResolveEntity(ctx, e.Name); err != nil {
			return batch, nil, nil, err
		} else if found && omittedIDs[ex.ID] {
			omitted[e.Name] = true // an omitted entity under another spelling: its relationships are "omitted" too
			report["entity "+e.Name] = proposalOutcome{Refusal: "skipped: it names an entity omitted from this batch"}
			continue
		}
		t := usable[e.Name]
		upsert := domain.EntityUpsert{Name: e.Name, Type: s.rootOfLocked(ctx, drv, t), OntologyType: domain.EntityType(t.Key), Aliases: e.Aliases, Confidence: e.Confidence}
		if existing, found, err := drv.ResolveEntity(ctx, norm); err != nil {
			return batch, nil, nil, err
		} else if found {
			if existing.OntologyType != "" {
				cur, ok, err := drv.ResolveOntologyType(ctx, domain.KindEntity, string(existing.OntologyType))
				if err != nil {
					return batch, nil, nil, err
				}
				if !ok { // the stored precise type no longer resolves (retired): keep it as is — a mention never re-types an entity (G2 P1-3)
					upsert.Type, upsert.OntologyType = existing.Type, existing.OntologyType
					upsert.ID = existing.ID
					batch.Entities = append(batch.Entities, upsert)
					pending[norm] = existing.ID
					continue
				}
				t = s.refine(ctx, drv, cur, t)
				upsert.Type, upsert.OntologyType = s.rootOfLocked(ctx, drv, t), domain.EntityType(t.Key)
			}
			pending[norm] = existing.ID // the declaration's own id (the relationship index resolves against it)
			upsert.ID = existing.ID     // the driver bumps THAT row by id — a declaration by id is never re-resolved as a new name (G2 P1-3)
		} else {
			pending[norm] = EntityIDForName(norm)
		}
		batch.Entities = append(batch.Entities, upsert)
	}
	// 4. the observations, prepared against the store plus the overlay
	var results []domain.RememberResult
	for _, o := range x.Observations {
		p, err := s.validateObservation(o, host)
		if err != nil {
			return batch, nil, nil, err
		}
		res, op, err := s.prepareObservationWith(ctx, drv, p, host, now, pending)
		if err != nil {
			return batch, nil, nil, err
		}
		results = append(results, res)
		if op != nil {
			if n := dropOmittedMentions(op, omittedIDs); n > 0 {
				report["observation "+obsID(op)] = proposalOutcome{Refusal: fmt.Sprintf("skipped: %d mention(s) of an entity omitted from this batch", n)}
			}
			batch.Observations = append(batch.Observations, *op)
		}
	}
	// 5. the relationships (distill-relations D-R3, D-R4, D-R5): endpoints
	//    against a batch-local DECLARATION index — never the store; evidence
	//    by original slot; one contribution unit per edge per session.
	index, err := s.declarationIndex(ctx, drv, x.Entities, omitted, batch.Entities, pending)
	if err != nil {
		return batch, nil, nil, err
	}
	folded := map[string]int{} // edge key → its index in the batch
	for _, r := range x.Relationships {
		key := "relationship " + r.From + "->" + r.To + " (" + r.Type + ")"
		switch {
		case omitted[r.From] || omitted[r.To]:
			report[key] = proposalOutcome{Refusal: "skipped: an endpoint is omitted from this batch (its proposed type was refused with no accepted ancestor)"}
			continue
		case !validRelType(r.Type):
			report[key] = proposalOutcome{Refusal: "skipped: " + r.Type + " is not a snake_case verb"}
			continue
		}
		from, okF := index[textutil.NormalizeText(r.From)]
		to, okT := index[textutil.NormalizeText(r.To)]
		switch {
		case s.namesOmitted(ctx, drv, omittedIDs, r.From) || s.namesOmitted(ctx, drv, omittedIDs, r.To):
			report[key] = proposalOutcome{Refusal: "skipped: an endpoint is omitted from this batch (its proposed type was refused with no accepted ancestor)"}
			continue
		case !okF || !okT:
			report[key] = proposalOutcome{Refusal: "skipped: an endpoint is not a declared entity of this extraction"}
			continue
		case from == to:
			report[key] = proposalOutcome{Refusal: "skipped: both endpoints are the same entity"}
			continue
		}
		if r.Basis == domain.BasisInferred {
			report[key] = proposalOutcome{Notes: []string{"candidate: inferred, not written"}}
			continue
		}
		if r.Basis != domain.BasisStated && r.Basis != domain.BasisImplied {
			report[key] = proposalOutcome{Refusal: "skipped: basis " + strconv.Quote(r.Basis) + " is not stated or implied"}
			continue
		}
		recordIDs, dropped := s.evidenceRecords(r.EvidenceSlots, results)
		if len(recordIDs) == 0 {
			report[key] = proposalOutcome{Refusal: "skipped: unsupported — no evidence observation of this extraction cites the predicate" + dropped}
			continue
		}
		v := verdicts[r.Type]
		// same-batch citations of ONE edge fold into one unit (D-R5): the
		// strongest basis, the union of the record ids
		foldKey := from + "\x00" + to + "\x00" + v.effective.Key
		if j, ok := folded[foldKey]; ok {
			batch.Contributions[j].Basis = domain.StrongerBasis(batch.Contributions[j].Basis, r.Basis)
			batch.Contributions[j].RecordIDs = unionStrings(batch.Contributions[j].RecordIDs, recordIDs)
			batch.Relationships[j].Confidence = domain.BasisConfidence(batch.Contributions[j].Basis)
			if batch.Contributions[j].RequestedType == "" { // a direct assertion folded before a pending one keeps the pending attribution (G2 P1-4)
				batch.Contributions[j].RequestedType = v.requested
			}
		} else {
			folded[foldKey] = len(batch.Relationships)
			batch.Relationships = append(batch.Relationships, domain.Relationship{From: from, To: to, Type: v.effective.Key,
				Confidence: domain.BasisConfidence(r.Basis), Provenance: host.Provenance(), CreatedAt: now})
			batch.Contributions = append(batch.Contributions, domain.RelationshipContribution{Provenance: host.Provenance(),
				RecordIDs: recordIDs, Basis: r.Basis, RequestedType: v.requested, AssertedFrom: from, AssertedTo: to, CreatedAt: now})
		}
		if v.requested != "" {
			report[key] = proposalOutcome{Notes: []string{"recorded under " + v.effective.Key + " (requested " + v.requested + ")"}}
		}
	}
	for name := range omitted {
		if _, exists := report["entity "+name]; !exists { // an alias spelling keeps its "skipped" line
			report["entity "+name] = proposalOutcome{Refusal: "omitted: its proposed type was refused with no accepted ancestor"}
		}
	}
	return batch, results, report, nil
}

// proposalAccount renders the report as "name: refusal-or-note" lines —
// the proposals first, then every skipped or omitted item; nothing the
// batch decided is silent.
func (s *System) proposalAccount(x DistillationExtraction, report proposalReport) []string {
	var lines, rest []string
	for key, out := range report {
		line := ""
		switch {
		case out.Refusal != "":
			line = key + ": " + out.Refusal
		case len(out.Notes) > 0:
			line = key + ": " + strings.Join(out.Notes, ", ")
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(key, "relationship ") || strings.HasPrefix(key, "entity ") {
			rest = append(rest, line)
		} else {
			lines = append(lines, line)
		}
	}
	sort.Strings(lines)
	sort.Strings(rest)
	if n := s.cappedProposals(report); n > 0 { // distinct entries actually refused (duplicates never counted)
		rest = append(rest, fmt.Sprintf("proposed_types: %d dropped (the cap is %d per session)", n, domain.MaxProposalsPerSession))
	}
	return append(lines, rest...)
}

// emitOutcome publishes the batch's ONE event (best-effort): the logical
// operation `apply_distillation`, its outcome, the affected ids.
func (s *System) emitOutcome(ctx context.Context, host domain.AlayaHostContext, batch domain.DistillationBatch, committed []string, err error) {
	// on failure the affected ids are the batch's INTENT (what would have
	// been written); on success the committed outcome's ids
	ids := committed
	if err != nil {
		ids = ids[:0]
		for _, e := range batch.Entities {
			ids = append(ids, e.Name)
		}
		for _, op := range batch.Observations {
			if op.Create != nil {
				ids = append(ids, op.Create.ID)
			} else if op.MergeID != "" {
				ids = append(ids, op.MergeID)
			}
		}
		for _, r := range batch.Relationships {
			ids = append(ids, r.From+"-"+r.Type+"->"+r.To)
		}
	}
	outcome, code := "success", ""
	if err != nil {
		outcome = "error"
		var ce *domain.AlayaError
		if errors.As(err, &ce) {
			code = string(ce.Code)
		}
	}
	s.emit(ctx, "apply_distillation", outcome, code, ids, host)
}

// EntityIDForName is the deterministic id an entity with this normalized
// name gets (the driver's formula; the batch's overlay uses it).
func EntityIDForName(norm string) string {
	sum := sha256.Sum256([]byte(norm))
	return "ent_" + hex.EncodeToString(sum[:])[:20]
}

// dropOmittedMentions removes the omitted entities' ids from a prepared
// observation op (a new record's entity list, a merge's additions) and
// returns how many it dropped.
// obsID names the record a prepared op touches (for its report line).
func obsID(op *domain.ObservationOp) string {
	if op.Create != nil {
		return op.Create.ID
	}
	return op.MergeID
}

// cappedProposals counts the distinct proposals the cap refused (a
// structured verdict — a refusal that merely mentions the cap never counts).
func (s *System) cappedProposals(report proposalReport) int {
	n := 0
	for _, out := range report {
		if out.Capped {
			n++
		}
	}
	return n
}

// validateObservation is Remember's validation (one observation).
func (s *System) validateObservation(o domain.Observation, host domain.AlayaHostContext) (preparedObservation, error) {
	if !o.Kind.Valid() {
		return preparedObservation{}, domain.NewAlayaError(domain.ErrInvalidInput, "unknown kind %q", o.Kind)
	}
	if strings.TrimSpace(o.Content) == "" {
		return preparedObservation{}, domain.NewAlayaError(domain.ErrInvalidInput, "observation content must not be empty")
	}
	conf := baseConfidence
	if o.Confidence != nil {
		conf = domain.Clamp01(*o.Confidence)
	}
	subject := o.Subject
	if subject == "" {
		subject = defaultSubject
	}
	norm := textutil.NormalizeText(o.Content)
	return preparedObservation{obs: o, subject: subject, conf: conf, norm: norm,
		identity: domain.ContributionIdentity(host.Source, host.SessionID, host.ExecutionID, host.MessageSeq, subject, o.Kind, norm)}, nil
}

func unionStrings(a, b []string) []string {
	seen := map[string]bool{}
	for _, x := range a {
		seen[x] = true
	}
	for _, x := range b {
		if !seen[x] {
			seen[x] = true
			a = append(a, x)
		}
	}
	sort.Strings(a)
	return a
}

// namesOmitted reports whether an endpoint spelling (any spelling — an
// alias, an id) resolves to an entity omitted from this batch.
