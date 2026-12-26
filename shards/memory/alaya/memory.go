package alaya

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"zbot/shard/memory/textutil"

	"zbot/zh/domain"
)

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

// batchLimit bounds one remember batch.
const batchLimit = 64

// defaultSubject is the contracts' record subject default.
const defaultSubject = "user"

// baseConfidence is the confidence of a first-seen observation when the
// caller does not suggest one.
const baseConfidence = 0.5

// ---------------------------------------------------------------------------
// Memory service (memory domain)
// ---------------------------------------------------------------------------

// Remember writes a bounded, all-or-nothing batch of observations with
// evidence-aware merge semantics. The service lock serializes logical
// read-modify-write sequences (evidence uniqueness, confidence updates,
// revision decisions) — the driver lock only serializes statements.
func (s *System) Remember(ctx context.Context, observations []domain.Observation, host domain.AlayaHostContext) ([]domain.RememberResult, error) {
	s.mu.Lock()
	drv := s.store
	s.mu.Unlock()
	if drv == nil {
		return nil, closedErr
	}
	return emitSeam(s, ctx, ToolRemember, host, func() ([]domain.RememberResult, []string, error) {
		res, err := s.rememberLocked(ctx, drv, observations, host)
		ids := []string{}
		for _, r := range res {
			if r.Record != nil {
				ids = append(ids, r.Record.ID)
			}
		}
		return res, ids, err
	})
}

// rememberLocked runs the batch against a store snapshot (no re-lock).
func (s *System) rememberLocked(ctx context.Context, drv driver, observations []domain.Observation, host domain.AlayaHostContext) ([]domain.RememberResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(observations) == 0 {
		return nil, domain.NewAlayaError(domain.ErrInvalidInput, "empty observation batch")
	}
	if len(observations) > batchLimit {
		return nil, domain.NewAlayaError(domain.ErrInvalidInput, "batch of %d exceeds limit %d", len(observations), batchLimit)
	}
	// Validate all first: all-or-nothing.
	items := make([]preparedObservation, 0, len(observations))
	for _, o := range observations {
		if !o.Kind.Valid() {
			return nil, domain.NewAlayaError(domain.ErrInvalidInput, "unknown kind %q", o.Kind)
		}
		if strings.TrimSpace(o.Content) == "" {
			return nil, domain.NewAlayaError(domain.ErrInvalidInput, "observation content must not be empty")
		}
		conf := baseConfidence
		if o.Confidence != nil {
			conf = domain.Clamp01(*o.Confidence)
		}
		subject := o.Subject
		if domain.SubjectIsTopic(o.Kind, subject) { // the resource index keys its rows by subject; distilled knowledge gets a closed set (R1) // a closed set (R1): the free text becomes a topic tag
			o.Tags = append(o.Tags, domain.TopicTag(subject))
			subject = ""
		}
		if subject == "" {
			subject = defaultSubject
		}
		norm := textutil.NormalizeText(o.Content)
		p := preparedObservation{obs: o, subject: subject, conf: conf, norm: norm,
			msgSeq: citedSeq(o), validFrom: domain.ParseValidFrom(o.ValidFrom),
			identity: domain.ContributionIdentity(host.Source, host.SessionID, host.ExecutionID, host.MessageSeq, subject, o.Kind, norm)}
		items = append(items, p)
	}

	ops := make([]domain.ObservationOp, 0, len(items))
	results := make([]domain.RememberResult, 0, len(items))
	now := time.Now().UTC()
	for _, p := range items {
		res, op, err := s.prepareObservation(ctx, drv, p, host, now)
		if err != nil {
			return nil, err
		}
		results = append(results, res)
		if op != nil {
			ops = append(ops, *op)
		}
	}
	if len(ops) > 0 {
		if err := drv.ApplyObservations(ctx, ops); err != nil {
			return nil, err
		}
	}
	return results, nil
}

// preparedObservation is one validated observation awaiting its write.
type preparedObservation struct {
	obs      domain.Observation
	subject  string
	conf     float64
	norm     string
	identity string
	// msgSeq is the transcript message the observation cited (A6), nil when none.
	msgSeq *int64
	// validFrom is the parsed `valid_from` (X3), nil when unknown.
	validFrom *time.Time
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
	if domain.SubjectIsTopic(o.Kind, subject) { // the resource index keys its rows by subject; distilled knowledge gets a closed set (R1) // a closed set (R1): "Oil bonds" was a topic, not a subject
		o.Tags = append(o.Tags, domain.TopicTag(subject))
		subject = ""
	}
	if subject == "" {
		subject = defaultSubject
	}
	norm := textutil.NormalizeText(o.Content)
	return preparedObservation{obs: o, subject: subject, conf: conf, norm: norm,
		msgSeq: citedSeq(o), validFrom: domain.ParseValidFrom(o.ValidFrom),
		identity: domain.ContributionIdentity(host.Source, host.SessionID, host.ExecutionID, host.MessageSeq, subject, o.Kind, norm)}, nil
}

// prepareObservation decides one observation's disposition and builds
// its write op — no storage writes happen here; the whole batch commits
// atomically via ApplyObservations (review round 3).
func (s *System) prepareObservation(ctx context.Context, drv driver, p preparedObservation, host domain.AlayaHostContext, now time.Time) (domain.RememberResult, *domain.ObservationOp, error) {
	return s.prepareObservationWith(ctx, drv, p, host, now, nil)
}

// prepareObservationWith is prepareObservation with an overlay of entity
// ids the batch is about to create (the distiller's single transaction
// prepares observations before the commit but writes entities first —
// a mention of a new entity must resolve against the overlay).
func (s *System) prepareObservationWith(ctx context.Context, drv driver, p preparedObservation, host domain.AlayaHostContext, now time.Time, pending map[string]string) (domain.RememberResult, *domain.ObservationOp, error) {
	obs, subject, conf, norm, identity := p.obs, p.subject, p.conf, p.norm, p.identity

	if entry, exists, err := drv.GetContribution(ctx, identity); err != nil {
		return domain.RememberResult{}, nil, domain.NewAlayaError(domain.ErrUnavailable, "evidence ledger: %v", err)
	} else if exists {
		// Identical replay: disposition follows the LEDGERED record's
		// current status. Storage failures propagate; a missing ledger
		// target is an explicit integrity error (review round 3).
		rec, err := drv.GetRecord(ctx, entry.RecordID)
		if err != nil {
			var ce *domain.AlayaError
			if errors.As(err, &ce) && ce.Code == domain.ErrNotFound {
				return domain.RememberResult{}, nil, domain.NewAlayaError(domain.ErrNotFound,
					"contribution references missing record %s (ledger integrity)", entry.RecordID)
			}
			return domain.RememberResult{}, nil, err
		}
		if rec.Status == domain.MemoryStatusActive {
			return domain.RememberResult{Disposition: domain.DispositionMerged, Record: &rec}, nil, nil
		}
		return domain.RememberResult{Disposition: domain.DispositionIgnoredSuperseded}, nil, nil
	}

	match, status, ok, err := drv.FindActiveByContent(ctx, subject, obs.Kind, norm, realmOf(host))
	if err != nil {
		return domain.RememberResult{}, nil, domain.NewAlayaError(domain.ErrUnavailable, "content match: %v", err)
	}
	if ok && status == domain.MemoryStatusSuperseded {
		// Corrections are never resurrected.
		return domain.RememberResult{Disposition: domain.DispositionIgnoredSuperseded}, nil, nil
	}
	if ok && (match.Provenance.Source == domain.SourceDream) != (host.Source == domain.SourceDream) {
		// A dream briefing and a first-hand statement never merge, even verbatim: the
		// briefing is a digest OF the other (the lane below excludes dream records for
		// the same reason). The dream's own idempotency is briefingCover's.
		ok = false
	}

	linked, err := s.resolveMentionsWith(ctx, drv, obs.Content, obs.Entities, pending, scopesForWrite(realmOf(host)))
	if err != nil {
		return domain.RememberResult{}, nil, err
	}
	seq := host.MessageSeq
	if p.msgSeq != nil { // A6: the record points at the message it restates
		seq = p.msgSeq
	}
	contrib := &domain.MemoryContribution{
		Source:      host.Source,
		SessionID:   host.SessionID,
		ExecutionID: host.ExecutionID,
		MessageSeq:  seq,
		ContentHash: identity,
		CreatedAt:   now,
	}

	if ok {
		newConf := domain.ConvergeConfidence(match.Confidence, domain.DefaultConfidenceAlpha)
		match.Confidence = newConf
		match.MentionCount++
		match.LastConfirmedAt = &now
		for _, id := range linked {
			match.Entities = appendUnique(match.Entities, id)
		}
		contrib.RecordID = match.ID
		return domain.RememberResult{Disposition: domain.DispositionMerged, Record: &match},
			&domain.ObservationOp{
				MergeID: match.ID, NewConfidence: newConf,
				LastConfirmed: now, Updated: now,
				AddEntities: linked, Contribution: contrib,
			}, nil
	}

	// X1 / X2: the exact match missed — the same statement in other words, or
	// a correction with a target? A cold model skips this (an exact-match world).
	var near, target *domain.MemoryRecord
	var score float64
	if host.Source != domain.SourceDream { // a dream briefing is a digest: its echoes are the dream's own idempotency's business, never the lane's
		near, score, target = s.semanticMatch(ctx, drv, obs, subject, realmOf(host))
	}
	if obs.Kind != domain.MemoryKindCorrection && near != nil && score >= SemanticMergeAbove {
		newConf := domain.ConvergeConfidence(near.Confidence, domain.DefaultConfidenceAlpha)
		near.Confidence = newConf
		near.MentionCount++
		near.LastConfirmedAt = &now
		for _, id := range linked {
			near.Entities = appendUnique(near.Entities, id)
		}
		contrib.RecordID = near.ID
		return domain.RememberResult{Disposition: domain.DispositionMerged, Record: near,
				Note: fmt.Sprintf("the same statement in other words (%.2f cosine): merged into %s", score, near.ID)},
			&domain.ObservationOp{MergeID: near.ID, NewConfidence: newConf, LastConfirmed: now, Updated: now, AddEntities: linked, Contribution: contrib}, nil
	}
	var note string
	if obs.Kind == domain.MemoryKindCorrection && target == nil {
		obs.Tags = append(obs.Tags, "correction:untargeted") // visible to the health card, never silent (a correction that supersedes nothing)
		note = fmt.Sprintf("correction without a target in this realm (nothing within %.2f cosine)", SemanticCorrectionTargetAbove)
	}
	record := &domain.MemoryRecord{
		ID:              newID("mem"),
		Kind:            obs.Kind,
		Realm:           realmOf(host), // the namespace this write lands in (R1)
		ValidFrom:       p.validFrom,   // X3
		Subject:         subject,
		Content:         strings.TrimSpace(obs.Content),
		Tags:            obs.Tags,
		Confidence:      conf,
		Status:          domain.MemoryStatusActive,
		Entities:        linked,
		Provenance:      host.Provenance(),
		MentionCount:    1,
		LastConfirmedAt: &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	record.Provenance.MessageSeq = seq
	contrib.RecordID = record.ID
	op := &domain.ObservationOp{Create: record, Contribution: contrib}
	res := domain.RememberResult{Disposition: domain.DispositionCreated, Record: record, Note: note}
	switch {
	case obs.Kind == domain.MemoryKindCorrection && target != nil:
		// X2: the correction supersedes the record it corrects — inside the
		// batch's own transaction (Supersedes on the op), as Revise would.
		record.Supersedes, op.Supersedes = target.ID, target.ID
		op.SupersedesAt = now // X3: the target was true until now
		res.Related = target.ID
		res.Note = "correction targets " + target.ID + " — that record is superseded"
	case near != nil && score >= SemanticNearAbove:
		res.Related = near.ID // the same statement in other words, short of a merge: the operator decides
		res.Note = fmt.Sprintf("near duplicate of %s (%.2f cosine) — the operator may merge", near.ID, score)
	}
	return res, op, nil
}

// Revise — Revise applies an explicit edit to an existing memory record.
func (s *System) Revise(ctx context.Context, req domain.ReviseRequest, host domain.AlayaHostContext) (domain.MemoryRecord, error) {
	s.mu.Lock()
	drv := s.store
	s.mu.Unlock()
	if drv == nil {
		return domain.MemoryRecord{}, closedErr
	}
	return emitSeam(s, ctx, ToolRevise, host, func() (domain.MemoryRecord, []string, error) {
		rec, err := s.reviseLocked(ctx, drv, req, host)
		return rec, []string{rec.ID, req.Supersedes}, err
	})
}

func (s *System) reviseLocked(ctx context.Context, drv driver, req domain.ReviseRequest, host domain.AlayaHostContext) (domain.MemoryRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.Supersedes == "" || strings.TrimSpace(req.Content) == "" {
		return domain.MemoryRecord{}, domain.NewAlayaError(domain.ErrInvalidInput, "supersedes and content are required")
	}
	old, err := drv.GetRecord(ctx, req.Supersedes)
	if err != nil {
		return domain.MemoryRecord{}, err
	}
	if old.Status != domain.MemoryStatusActive {
		return domain.MemoryRecord{}, domain.NewAlayaError(domain.ErrConflict, "record %s is already superseded", req.Supersedes)
	}
	now := time.Now().UTC()
	kind := old.Kind // inheritance unless explicit
	if req.Kind != nil {
		kind = *req.Kind
		if !kind.Valid() {
			return domain.MemoryRecord{}, domain.NewAlayaError(domain.ErrInvalidInput, "unknown kind %q", kind)
		}
	}
	conf := old.Confidence
	if req.Confidence != nil {
		conf = domain.Clamp01(*req.Confidence)
	}
	revision := domain.MemoryRecord{
		ID:              newID("mem"),
		Realm:           normalizeRealm(old.Realm), // a revision stays in its record's realm (R1)
		Kind:            kind,
		Subject:         old.Subject,
		Content:         strings.TrimSpace(req.Content),
		Tags:            req.Tags,
		Confidence:      conf,
		Status:          domain.MemoryStatusActive,
		Supersedes:      old.ID,
		Entities:        old.Entities,
		Provenance:      host.Provenance(),
		MentionCount:    1,
		LastConfirmedAt: &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	revContrib := &domain.MemoryContribution{
		RecordID:    revision.ID,
		Source:      host.Source,
		SessionID:   host.SessionID,
		ExecutionID: host.ExecutionID,
		MessageSeq:  host.MessageSeq,
		ContentHash: domain.ContributionIdentity(host.Source, host.SessionID, host.ExecutionID, host.MessageSeq, old.Subject, kind, textutil.NormalizeText(revision.Content)),
		CreatedAt:   now,
	}
	if err := drv.Supersede(ctx, old.ID, &revision, revContrib); err != nil {
		return domain.MemoryRecord{}, err
	}
	return revision, nil
}

// History returns the chronological audit view (per-tool total order:
// created_at then id).
func (s *System) History(ctx context.Context, req domain.HistoryRequest) (domain.Page[domain.MemoryRecord], error) {
	if req.Limit <= 0 || req.Limit > domain.RecallMaxLimit {
		req.Limit = domain.RecallDefaultLimit
	}
	return s.store.ListRecords(ctx, req)
}

// GetRecord is the seam-level direct read.
func (s *System) GetRecord(ctx context.Context, id string) (domain.MemoryRecord, error) {
	return s.store.GetRecord(ctx, id)
}

// Contributions returns the evidence ledger for one record.
func (s *System) Contributions(ctx context.Context, recordID string) ([]domain.MemoryContribution, error) {
	return s.store.ListContributions(ctx, recordID)
}

// SetRecordEmbeddings is the trusted host embedding write.
func (s *System) SetRecordEmbeddings(ctx context.Context, embeddings []domain.RecordEmbedding) error {
	return s.store.SetEmbeddings(ctx, embeddings)
}

// resolveMentions links the observation to entities referenced
// explicitly (names or ids) AND mentioned in its content (normalized
// token match against existing entities — conservative: no creation).
// resolveMentionsWith resolves against the store and, for names the
// store does not know yet, against pending (normalized name → id).
func (s *System) resolveMentionsWith(ctx context.Context, drv driver, content string, refs []string, pending map[string]string, scopes []string) ([]string, error) {
	var linked []string
	for _, ref := range refs {
		e, found, err := drv.ResolveEntity(ctx, ref, scopes)
		if err != nil {
			return nil, domain.NewAlayaError(domain.ErrUnavailable, "resolve entity: %v", err)
		}
		if found {
			linked = appendUnique(linked, e.ID)
			continue
		}
		if id, ok := pending[textutil.NormalizeText(ref)]; ok {
			linked = appendUnique(linked, id)
		}
	}
	for _, tok := range splitTokens(textutil.NormalizeText(content)) {
		if e, found, err := drv.ResolveEntity(ctx, tok, scopes); err != nil {
			return nil, domain.NewAlayaError(domain.ErrUnavailable, "resolve mention: %v", err)
		} else if found {
			linked = appendUnique(linked, e.ID)
		}
	}
	return linked, nil
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// citedSeq is the transcript message an observation cited (A6): its
// `message` field, when positive.
func citedSeq(o domain.Observation) *int64 {
	if o.Message <= 0 {
		return nil
	}
	seq := int64(o.Message)
	return &seq
}
