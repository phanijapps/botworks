package alaya

import (
	"context"
	"errors"
	"sort"

	"zbot/zh/domain"
)

// The dream flags; the operator decides. A dream never deletes a first-hand
// record — it marks what it noticed, and the flagged list (Memory › Flagged)
// is where the record is deleted or kept. Four flags, each one meaning:
//
//   - stale: no recall has returned the record in DefaultStaleAfter;
//   - consolidated: the record backs a relationship that other records back
//     too — its knowledge lives in the graph, the memory has become
//     long-term knowledge, and the graph no longer needs it as its only
//     witness;
//   - merge_candidate: a near-duplicate of another record (the pair is
//     decided in the proposals card, or the duplicate deleted here);
//   - correction: a proposed correction not yet decided (applied or
//     dismissed in the proposals card).
//
// A recall lifts stale and consolidated on its own (TouchRecalled); the
// operator can lift any of the three with UnflagRecords ("Keep").

// MemoryFlag is why the dream flagged a record.
type MemoryFlag string

const (
	// FlagStale is raised when no recall has returned the record in DefaultStaleAfter.
	FlagStale MemoryFlag = "stale"
	// FlagConsolidated is raised when the record backs a relationship other records back too.
	FlagConsolidated MemoryFlag = "consolidated"
	// FlagMergeCandidate is raised on a near-duplicate of another record.
	FlagMergeCandidate MemoryFlag = "merge_candidate"
	// FlagCorrection is raised on a proposed correction not yet decided.
	FlagCorrection MemoryFlag = "correction"
)

// TagConsolidated marks a record that is redundant evidence (the dream).
const TagConsolidated = "consolidated"

// ToolUnflagRecords is the event UnflagRecords emits.
const ToolUnflagRecords = "unflag_records"

// FlaggedLimit bounds the flagged list; FlaggedScan bounds each flag's read
// (the counts are over the scan, the list over the limit).
const (
	FlaggedLimit = 200
	FlaggedScan  = 1000
)

// flagOrder is the listing's order: what decays first, what the graph
// already holds, the pairs, then the corrections.
var flagOrder = []MemoryFlag{FlagStale, FlagConsolidated, FlagMergeCandidate, FlagCorrection}

var flagTags = map[MemoryFlag]string{
	FlagStale: TagStale, FlagConsolidated: TagConsolidated, FlagMergeCandidate: TagMergeCandidate, FlagCorrection: TagDreamCorrection,
}

// FlaggedRecord is one record and every flag it carries, in flagOrder.
type FlaggedRecord struct {
	Record domain.MemoryRecord `json:"record"`
	Flags  []MemoryFlag        `json:"flags"`
}

// FlaggedList is the flagged records and how many carry each flag (a record
// with two flags counts twice).
type FlaggedList struct {
	Counts map[string]int  `json:"counts"`
	Items  []FlaggedRecord `json:"items"`
}

// ListFlagged lists what the dream flagged, over every realm the operator
// may read: ordered by the record's first flag, then oldest first, bounded.
func (s *System) ListFlagged(ctx context.Context) (FlaggedList, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return FlaggedList{}, closedErr
	}
	out := FlaggedList{Counts: map[string]int{}, Items: []FlaggedRecord{}}
	byID := map[string]*FlaggedRecord{}
	for _, flag := range flagOrder {
		page, err := drv.ListRecords(ctx, domain.HistoryRequest{Scopes: []string{domain.ScopeOperator}, ActiveOnly: true, Tags: []string{flagTags[flag]}, Limit: FlaggedScan})
		if err != nil {
			return out, err
		}
		rows := page.Items
		if flag == FlagCorrection {
			// A candidate whose cited pair is no longer both active is moot:
			// Proposals hides it, so the decision the tab points to does not
			// exist. The dream withdraws it on its next pass.
			rows = rows[:0:0]
			for _, r := range page.Items {
				if _, _, ok := openCorrection(ctx, drv, &r); ok {
					rows = append(rows, r)
				}
			}
		}
		out.Counts[string(flag)] = len(rows)
		for _, r := range rows {
			if fr := byID[r.ID]; fr != nil {
				fr.Flags = append(fr.Flags, flag)
			} else {
				byID[r.ID] = &FlaggedRecord{Record: r, Flags: []MemoryFlag{flag}}
			}
		}
	}
	for _, fr := range byID {
		out.Items = append(out.Items, *fr)
	}
	rank := func(f MemoryFlag) int {
		for i, x := range flagOrder {
			if x == f {
				return i
			}
		}
		return len(flagOrder)
	}
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if ra, rb := rank(a.Flags[0]), rank(b.Flags[0]); ra != rb {
			return ra < rb
		}
		return a.Record.CreatedAt.Before(b.Record.CreatedAt)
	})
	if len(out.Items) > FlaggedLimit {
		out.Items = out.Items[:FlaggedLimit]
	}
	return out, nil
}

// ForgottenBatch is what a bulk forget removed.
type ForgottenBatch struct {
	Forgotten int
	Unknown   int // ids that named no record — skipped
	Counts    domain.ForgetCounts
}

// ForgetRecords forgets several records — the single forget in bulk: each
// one's own event, an unknown id skipped and counted, any other error
// returned with what went so far.
func (s *System) ForgetRecords(ctx context.Context, ids []string) (ForgottenBatch, error) {
	out := ForgottenBatch{}
	for _, id := range ids {
		c, err := s.ForgetRecord(ctx, id)
		if err != nil {
			var ae *domain.AlayaError
			if errors.As(err, &ae) && ae.Code == domain.ErrNotFound {
				out.Unknown++
				continue
			}
			return out, err
		}
		out.Forgotten++
		out.Counts.Records += c.Records
		out.Counts.Relationships += c.Relationships
		out.Counts.Entities += c.Entities
		out.Counts.Contributions += c.Contributions
		out.Counts.Mentions += c.Mentions
	}
	return out, nil
}

// UnflagRecords is "Keep": it removes ONE flag's tags from each record —
// the records themselves stay as they were. A correction is not unflaggable
// (it is applied or dismissed as a proposal); an unknown id is skipped and
// counted. One event names what was kept.
func (s *System) UnflagRecords(ctx context.Context, ids []string, flag MemoryFlag) (unflagged, unknown int, err error) {
	switch flag {
	case FlagStale, FlagConsolidated, FlagMergeCandidate:
	case FlagCorrection:
		return 0, 0, domain.NewAlayaError(domain.ErrInvalidInput, "a proposed correction is applied or dismissed, not kept: %s", FlagCorrection)
	default:
		return 0, 0, domain.NewAlayaError(domain.ErrInvalidInput, "unknown flag %q", flag)
	}
	drv := s.storeSnapshot()
	if drv == nil {
		return 0, 0, closedErr
	}
	var kept []string
	for _, id := range ids {
		rec, err := drv.GetRecord(ctx, id)
		if err != nil {
			var ae *domain.AlayaError
			if errors.As(err, &ae) && ae.Code == domain.ErrNotFound {
				unknown++
				continue
			}
			return unflagged, unknown, err
		}
		if err := drv.RemoveTags(ctx, []string{id}, unflagTags(flag, rec.Tags)...); err != nil {
			return unflagged, unknown, err
		}
		unflagged++
		kept = append(kept, id)
	}
	if len(kept) > 0 {
		s.EmitOperator(ctx, ToolUnflagRecords, kept)
	}
	return unflagged, unknown, nil
}

// unflagTags is what a flag wears on a record.
func unflagTags(flag MemoryFlag, tags []string) []string {
	switch flag {
	case FlagStale:
		return []string{TagStale}
	case FlagConsolidated:
		return []string{TagConsolidated}
	default:
		return proposalTagsOf(tags) // the marker and every duplicate-of it accumulated
	}
}

// withdrawMootCandidates is the dream cleaning up after itself: a correction
// candidate it wrote whose cited pair is no longer both active (a record
// merged away, forgotten, superseded) is withdrawn — forgotten, as a
// dismissed candidate is. The dream's own record, never a first-hand one.
func (s *System) withdrawMootCandidates(ctx context.Context, drv driver, realm domain.MemoryRealm, rc *reconcileCounts) error {
	page, err := drv.ListRecords(ctx, domain.HistoryRequest{Scopes: []string{string(realm)}, ActiveOnly: true, Tags: []string{TagDreamCorrection}, Limit: 500})
	if err != nil {
		return err
	}
	for i := range page.Items {
		r := &page.Items[i]
		if r.Provenance.Source != domain.SourceDream || containsStr(r.Tags, TagOperatorApplied) {
			continue
		}
		if _, _, ok := openCorrection(ctx, drv, r); ok {
			continue
		}
		if _, err := drv.ForgetRecord(ctx, r.ID); err != nil {
			return err
		}
		rc.withdrawn++
		rc.touched = append(rc.touched, r.ID)
	}
	return nil
}

// flagConsolidated is the dream pass that raises the flag: the realm's
// first-hand records that back a relationship other records back too.
func (s *System) flagConsolidated(ctx context.Context, drv driver, realm domain.MemoryRealm, rc *reconcileCounts) error {
	page, err := drv.ListRecords(ctx, domain.HistoryRequest{Scopes: []string{string(realm)}, ActiveOnly: true, Limit: DuplicateLimit})
	if err != nil {
		return err
	}
	ids := []string{}
	for _, r := range page.Items {
		if r.Provenance.Source == domain.SourceDream || containsStr(r.Tags, TagConsolidated) {
			continue // the dream's own records are never flagged; flagged once is enough
		}
		ids = append(ids, r.ID)
	}
	red, err := drv.RedundantEvidence(ctx, ids)
	if err != nil {
		return err
	}
	if len(red) == 0 {
		return nil
	}
	if err := drv.AddTags(ctx, red, TagConsolidated); err != nil {
		return err
	}
	rc.consolidated = len(red)
	rc.touched = append(rc.touched, red...)
	return nil
}
