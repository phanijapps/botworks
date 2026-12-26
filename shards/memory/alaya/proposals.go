package alaya

import (
	"context"
	"sort"
	"strings"
	"time"

	"zbot/zh/domain"
)

// The operator's decision on a dream's proposal (the reconcile phase's other
// half): a dream proposes, the operator decides. Two kinds, told apart by the
// record's tags:
//
//   - a correction candidate (TagDreamCorrection, citing the two records that
//     disagree): applied, it becomes the correction — it supersedes the OLDER
//     of the two, whose validity ends now; the newer stands as it was.
//     Dismissed, the candidate is forgotten;
//   - a merge candidate (TagMergeCandidate, TagDuplicateOfPrefix + the older
//     id): applied, the pair merges with the write path's semantics (the older
//     folds into the newer, which is confirmed and keeps the evidence).
//     Dismissed, the tags go and both records stand.
//
// Nothing here deletes what a user, an agent or the distiller wrote: a
// superseded record's history is kept.

const (
	// ToolRecallStamp is the event a failed recall stamp emits (a recall never
	// fails for it; rule 4 wants it said).
	ToolRecallStamp = "recall_stamp"
	// ToolProposalApply is the event an applied proposal emits.
	ToolProposalApply = "proposal_apply"
	// ToolProposalDismiss is the event a dismissed proposal emits.
	ToolProposalDismiss = "proposal_dismiss"
	// TagOperatorApplied marks a correction the operator confirmed.
	TagOperatorApplied = "operator:applied"
	// OperatorConfidence is a confirmed correction's confidence.
	OperatorConfidence = 0.9
	// TagUntargetedCorrection is written on a correction that names no target;
	// an applied candidate has one, so it goes.
	TagUntargetedCorrection = "correction:untargeted"
)

// ProposalListLimit bounds each kind in a listing.
const ProposalListLimit = 50

// ProposalCorrection is a correction candidate with the two records it cites,
// the older first — applying supersedes Evidence[0].
type ProposalCorrection struct {
	Record   domain.MemoryRecord   `json:"record"`
	Evidence []domain.MemoryRecord `json:"evidence"`
}

// ProposalMerge is a record tagged as a near-duplicate: applying folds
// DuplicateOf into Record.
type ProposalMerge struct {
	Record      domain.MemoryRecord `json:"record"`
	DuplicateOf domain.MemoryRecord `json:"duplicate_of"`
}

// ProposalList is the open proposals — nothing here has been decided.
type ProposalList struct {
	Corrections []ProposalCorrection `json:"corrections"`
	Merges      []ProposalMerge      `json:"merges"`
}

// ListProposals lists what the dream left for the operator: unapplied
// correction candidates with their evidence, and merge candidates with the
// record each duplicates. A record whose evidence has since been superseded
// or forgotten is skipped (its proposal is moot).
func (s *System) ListProposals(ctx context.Context) (ProposalList, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return ProposalList{}, closedErr
	}
	out := ProposalList{Corrections: []ProposalCorrection{}, Merges: []ProposalMerge{}}
	tagged := func(tag string) ([]domain.MemoryRecord, error) {
		page, err := drv.ListRecords(ctx, domain.HistoryRequest{Scopes: []string{domain.ScopeOperator}, ActiveOnly: true, Tags: []string{tag}, Limit: ProposalListLimit})
		if err != nil {
			return nil, err
		}
		return page.Items, nil
	}
	cands, err := tagged(TagDreamCorrection)
	if err != nil {
		return out, err
	}
	for _, r := range cands {
		a, b, ok := openCorrection(ctx, drv, &r)
		if !ok {
			continue // a cited record gone or superseded since: moot
		}
		out.Corrections = append(out.Corrections, ProposalCorrection{Record: r, Evidence: []domain.MemoryRecord{a, b}})
	}
	taggedMerges, err := tagged(TagMergeCandidate)
	if err != nil {
		return out, err
	}
	for _, r := range taggedMerges {
		olderID, ok := duplicateOf(r.Tags)
		if !ok {
			continue
		}
		older, err := drv.GetRecord(ctx, olderID)
		if err != nil || older.Status != domain.MemoryStatusActive {
			continue // the pair is no longer a pair
		}
		out.Merges = append(out.Merges, ProposalMerge{Record: r, DuplicateOf: older})
	}
	return out, nil
}

// DecideProposal applies or dismisses the proposal `id`. It returns the record
// after the decision — nil for a dismissed candidate, which is forgotten.
func (s *System) DecideProposal(ctx context.Context, id string, apply bool) (*domain.MemoryRecord, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return nil, closedErr
	}
	rec, err := drv.GetRecord(ctx, id)
	if err != nil {
		return nil, err
	}
	if rec.Status != domain.MemoryStatusActive {
		return nil, domain.NewAlayaError(domain.ErrInvalidInput, "record %s is not active", id)
	}
	now := time.Now().UTC()
	// An applied correction loses the proposal tag (its provenance is the
	// dream source on the record); what still wears it is an open proposal.
	switch {
	case containsStr(rec.Tags, TagDreamCorrection):
		return s.decideCorrection(ctx, drv, rec, apply, now)
	case containsStr(rec.Tags, TagMergeCandidate):
		return s.decideMerge(ctx, drv, rec, apply, now)
	}
	return nil, domain.NewAlayaError(domain.ErrInvalidInput, "record %s is not an open proposal (neither an unapplied %s nor a %s)", id, TagDreamCorrection, TagMergeCandidate)
}

func (s *System) decideCorrection(ctx context.Context, drv driver, rec domain.MemoryRecord, apply bool, now time.Time) (*domain.MemoryRecord, error) {
	if !apply {
		if _, err := drv.ForgetRecord(ctx, rec.ID); err != nil {
			return nil, err
		}
		s.EmitOperator(ctx, ToolProposalDismiss, []string{rec.ID})
		return nil, nil
	}
	ev := evidenceIDs(&rec)
	if len(ev) != 2 {
		return nil, domain.NewAlayaError(domain.ErrInvalidInput, "the candidate cites %d records; two expected", len(ev))
	}
	a, err := drv.GetRecord(ctx, ev[0])
	if err != nil {
		return nil, err
	}
	b, err := drv.GetRecord(ctx, ev[1])
	if err != nil {
		return nil, err
	}
	older := a
	if b.CreatedAt.Before(a.CreatedAt) {
		older = b
	}
	if older.Status != domain.MemoryStatusActive {
		return nil, domain.NewAlayaError(domain.ErrConflict, "the older statement %s is no longer active", older.ID)
	}
	// The proposal tag goes with the untargeted marker; the record's dream
	// source keeps the provenance.
	if err := drv.ApplyCorrection(ctx, rec.ID, older.ID, OperatorConfidence, []string{TagDreamCorrection, TagUntargetedCorrection}, []string{TagOperatorApplied}, now); err != nil {
		return nil, err
	}
	s.EmitOperator(ctx, ToolProposalApply, []string{rec.ID, older.ID})
	out, err := drv.GetRecord(ctx, rec.ID)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *System) decideMerge(ctx context.Context, drv driver, rec domain.MemoryRecord, apply bool, now time.Time) (*domain.MemoryRecord, error) {
	older, ok := duplicateOf(rec.Tags)
	if !ok {
		return nil, domain.NewAlayaError(domain.ErrInvalidInput, "the merge candidate names no duplicate-of record")
	}
	proposalTags := proposalTagsOf(rec.Tags)
	if apply {
		if o, err := drv.GetRecord(ctx, older); err != nil {
			return nil, err
		} else if o.Status != domain.MemoryStatusActive {
			return nil, domain.NewAlayaError(domain.ErrConflict, "the older statement %s is no longer active", older)
		}
		if err := drv.MergeRecords(ctx, older, rec.ID, now); err != nil {
			return nil, err
		}
		// Other candidates that named the folded record name its survivor now —
		// the same statement, and the pair is still a pair.
		if err := s.repointCandidates(ctx, drv, older, rec.ID); err != nil {
			return nil, err
		}
	}
	if err := drv.RemoveTags(ctx, []string{rec.ID}, proposalTags...); err != nil {
		return nil, err
	}
	tool, touched := ToolProposalDismiss, []string{rec.ID}
	if apply {
		tool, touched = ToolProposalApply, []string{rec.ID, older}
	}
	s.EmitOperator(ctx, tool, touched)
	out, err := drv.GetRecord(ctx, rec.ID)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// repointCandidates moves every OTHER merge candidate's `duplicate-of:<from>`
// tag to `<into>`, so a merged-away record leaves no undecidable proposal.
func (s *System) repointCandidates(ctx context.Context, drv driver, from, into string) error {
	page, err := drv.ListRecords(ctx, domain.HistoryRequest{Scopes: []string{domain.ScopeOperator}, ActiveOnly: true, Tags: []string{TagDuplicateOfPrefix + from}, Limit: ProposalListLimit})
	if err != nil {
		return err
	}
	for _, r := range page.Items {
		if r.ID == into {
			continue
		}
		if err := drv.AddTags(ctx, []string{r.ID}, TagDuplicateOfPrefix+into); err != nil {
			return err
		}
		if err := drv.RemoveTags(ctx, []string{r.ID}, TagDuplicateOfPrefix+from); err != nil {
			return err
		}
	}
	return nil
}

// openCorrection is whether a correction candidate can still be decided:
// it cites exactly two records and both are active. One whose evidence was
// merged away or forgotten is moot — neither listing shows it, and the
// dream withdraws it (withdrawMootCandidates).
func openCorrection(ctx context.Context, drv driver, rec *domain.MemoryRecord) (a, b domain.MemoryRecord, ok bool) {
	ev := evidenceIDs(rec)
	if len(ev) != 2 {
		return a, b, false
	}
	a, err := drv.GetRecord(ctx, ev[0])
	if err != nil || a.Status != domain.MemoryStatusActive {
		return a, b, false
	}
	b, err = drv.GetRecord(ctx, ev[1])
	if err != nil || b.Status != domain.MemoryStatusActive {
		return a, b, false
	}
	if b.CreatedAt.Before(a.CreatedAt) {
		a, b = b, a
	}
	return a, b, true
}

// proposalTagsOf is the tags a merge proposal wears — the marker and every
// duplicate-of it accumulated.
func proposalTagsOf(tags []string) []string {
	var out []string
	for _, t := range tags {
		if t == TagMergeCandidate || strings.HasPrefix(t, TagDuplicateOfPrefix) {
			out = append(out, t)
		}
	}
	return out
}

// evidenceIDs is the record's evidence tags as ids, sorted.
func evidenceIDs(r *domain.MemoryRecord) []string {
	seen := evidenceOf(r)
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// TagRecords adds tags to records in place — a flag, never a revision. A
// trusted-host operation (the seed, the operator's tooling); the dream uses
// the driver's directly.
func (s *System) TagRecords(ctx context.Context, ids []string, tags ...string) error {
	return s.withDriver(func(drv driver) error { return drv.AddTags(ctx, ids, tags...) })
}

// duplicateOf is the id a merge candidate's `duplicate-of:<id>` tag names.
func duplicateOf(tags []string) (string, bool) {
	for _, t := range tags {
		if strings.HasPrefix(t, TagDuplicateOfPrefix) {
			return strings.TrimPrefix(t, TagDuplicateOfPrefix), true
		}
	}
	return "", false
}
