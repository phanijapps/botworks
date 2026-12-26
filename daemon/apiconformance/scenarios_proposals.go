package apiconformance

// The proposal scenario (knowledge-graph F, the operator's half of the dream's
// reconcile phase): the seed leaves a correction candidate and two merge
// candidates; the route applies, merges, dismisses and refuses — asserted
// through the generated client and the SSE stream only.

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	c "zbot/daemon/apiclient"
	"zbot/zh/domain"
)

func recordWhere(ctx context.Context, d *Driver, q string, keep func(*c.RecallHit) bool) (*c.RecallHit, error) {
	r, err := d.Client.SearchMemoryRecordsWithResponse(ctx, &c.SearchMemoryRecordsParams{Q: q, IncludeEnded: ptr(true), Limit: ptr(20)})
	if err != nil || r.JSON200 == nil {
		return nil, fmt.Errorf("records %q: %+v (%w)", q, r, err)
	}
	for i := range r.JSON200.Items {
		if it := &r.JSON200.Items[i]; keep(it) {
			return it, nil
		}
	}
	return nil, fmt.Errorf("no record %q among %d", q, len(r.JSON200.Items))
}

func byContent(content string) func(*c.RecallHit) bool {
	return func(h *c.RecallHit) bool { return h.Record.Content == content }
}

func taggedWith(tag string) func(*c.RecallHit) bool {
	return func(h *c.RecallHit) bool { return hasTag(&h.Record, tag) }
}

// hasTag reads the wire record's optional tag list.
func hasTag(r *c.MemoryRecord, tag string) bool {
	return r.Tags != nil && slices.Contains(*r.Tags, tag)
}

func scenarioProposals(ctx context.Context, d *Driver) error {
	frames, errs, stop, err := d.Stream(ctx, domain.OperatorTopic)
	if err != nil {
		return fmt.Errorf("the operator topic must stream: %w", err)
	}
	defer stop()

	// 0. The listing: what the seed left, with the evidence resolved — the
	//    correction's two records oldest first, each merge's duplicate.
	l, err := d.Client.ListMemoryProposalsWithResponse(ctx)
	if err != nil || l.JSON200 == nil || len(l.JSON200.Corrections) != 1 || len(l.JSON200.Merges) != 2 {
		return fmt.Errorf("the listing names the seed's proposals: %+v (%w)", l.JSON200, err)
	}
	if c0 := l.JSON200.Corrections[0]; c0.Record.Content != "I work from the Paris office now." || len(c0.Evidence) != 2 || c0.Evidence[1].CreatedAt.Before(c0.Evidence[0].CreatedAt) {
		return fmt.Errorf("a correction with its evidence, oldest first: %+v", c0)
	}
	for _, m := range l.JSON200.Merges {
		if m.DuplicateOf.Content == "" || m.Record.Content == m.DuplicateOf.Content {
			return fmt.Errorf("a merge names the record it duplicates: %+v", m)
		}
	}

	// 1. A correction candidate applied: it supersedes the OLDER of the two it
	//    cites; the newer stands. Which is older is read, not assumed.
	cand, err := recordWhere(ctx, d, "Paris office", taggedWith("dream:correction"))
	if err != nil {
		return err
	}
	berlin, err := recordWhere(ctx, d, "Paris office", byContent("Works from the Berlin office"))
	if err != nil {
		return err
	}
	paris, err := recordWhere(ctx, d, "Paris office", byContent("Works from the Paris office"))
	if err != nil {
		return err
	}
	older, newer := berlin, paris
	if paris.Record.CreatedAt.Before(berlin.Record.CreatedAt) {
		older, newer = paris, berlin
	}
	r, err := d.Client.DecideMemoryProposalWithResponse(ctx, cand.Record.Id, c.ProposalDecision{Decision: c.Apply})
	if err != nil || r.JSON200 == nil {
		return fmt.Errorf("apply the correction: %+v (%w)", r, err)
	}
	got := r.JSON200
	if got.Id != cand.Record.Id || got.Supersedes == nil || *got.Supersedes != older.Record.Id || got.Confidence != 0.9 || !hasTag(got, "operator:applied") || hasTag(got, "correction:untargeted") || hasTag(got, "dream:correction") {
		return fmt.Errorf("the correction names the older record at the operator's confidence: %+v (older %s)", got, older.Record.Id)
	}
	if err := awaitTool(frames, errs, "proposal_apply"); err != nil {
		return err
	}
	if s, err := recordWhere(ctx, d, "Paris office", byContent(older.Record.Content)); err != nil || s.Record.Status != c.Superseded || s.Record.SupersededBy == nil || *s.Record.SupersededBy != cand.Record.Id {
		return fmt.Errorf("the older statement is superseded by the correction: %+v (%w)", s, err)
	}
	if s, err := recordWhere(ctx, d, "Paris office", byContent(newer.Record.Content)); err != nil || s.Record.Status != c.Active {
		return fmt.Errorf("the newer statement stands: %+v (%w)", s, err)
	}
	// Applied once: it is no longer a proposal.
	if r, err := d.Client.DecideMemoryProposalWithResponse(ctx, cand.Record.Id, c.ProposalDecision{Decision: c.Apply}); err != nil || r.JSON400 == nil {
		return fmt.Errorf("an applied correction is not a proposal any more: %+v (%w)", r, err)
	}

	// 2. A merge candidate applied: the pair merges with the write path's
	//    semantics — the older folds into the newer, which is confirmed.
	newerRec, err := recordWhere(ctx, d, "pull requests", taggedWith("merge-candidate"))
	if err != nil {
		return err
	}
	olderRec, err := recordWhere(ctx, d, "pull requests", byContent("Reviews pull requests every morning"))
	if err != nil || olderRec.Record.Id == newerRec.Record.Id {
		return fmt.Errorf("the merge pair: %+v (%w)", olderRec, err)
	}
	r, err = d.Client.DecideMemoryProposalWithResponse(ctx, newerRec.Record.Id, c.ProposalDecision{Decision: c.Apply})
	if err != nil || r.JSON200 == nil || r.JSON200.MentionCount != 2 || hasTag(r.JSON200, "merge-candidate") {
		return fmt.Errorf("the merge's survivor, confirmed and untagged: %+v (%w) status=%v", r.JSON200, err, statusOf(r.HTTPResponse))
	}
	if err := awaitTool(frames, errs, "proposal_apply"); err != nil {
		return err
	}
	if s, err := recordWhere(ctx, d, "pull requests", byContent("Reviews pull requests every morning")); err != nil || s.Record.SupersededBy == nil || *s.Record.SupersededBy != newerRec.Record.Id {
		return fmt.Errorf("the older folded into the newer: %+v (%w)", s, err)
	}

	// 3. A merge candidate dismissed: the tags go, both records stand, and the
	//    body is the untagged record (null is a dismissed CORRECTION, which is
	//    forgotten).
	tagged, err := recordWhere(ctx, d, "Obsidian", taggedWith("merge-candidate"))
	if err != nil {
		return err
	}
	r, err = d.Client.DecideMemoryProposalWithResponse(ctx, tagged.Record.Id, c.ProposalDecision{Decision: c.Dismiss})
	if err != nil || r.JSON200 == nil || r.JSON200.Id != tagged.Record.Id || hasTag(r.JSON200, "merge-candidate") {
		return fmt.Errorf("dismissed: the untagged record: %+v (%w)", r.JSON200, err)
	}
	if err := awaitTool(frames, errs, "proposal_dismiss"); err != nil {
		return err
	}
	for _, content := range []string{"Takes notes in Obsidian", "Takes notes in Obsidian daily"} {
		s, err := recordWhere(ctx, d, "Obsidian", byContent(content))
		if err != nil || s.Record.Status != c.Active || hasTag(&s.Record, "merge-candidate") {
			return fmt.Errorf("%q stands, untagged: %+v (%w)", content, s, err)
		}
	}

	// 4. Refusals by name: a plain record is 400, an unknown id 404, an
	//    unknown decision 400, and nothing was mutated.
	plain, err := recordWhere(ctx, d, "concise answers", byContent("Prefers concise answers with code examples"))
	if err != nil {
		return err
	}
	if r, err := d.Client.DecideMemoryProposalWithResponse(ctx, plain.Record.Id, c.ProposalDecision{Decision: c.Apply}); err != nil || r.JSON400 == nil {
		return fmt.Errorf("a plain record is not a proposal: %+v (%w)", r, err)
	}
	if r, err := d.Client.DecideMemoryProposalWithResponse(ctx, "mem_nope", c.ProposalDecision{Decision: c.Dismiss}); err != nil || r.JSON404 == nil {
		return fmt.Errorf("an unknown record is the typed 404: %+v (%w)", r, err)
	}
	if r, err := d.Client.DecideMemoryProposalWithResponse(ctx, plain.Record.Id, c.ProposalDecision{Decision: "maybe"}); err != nil || r.JSON400 == nil {
		return fmt.Errorf("an unknown decision is 400: %+v (%w)", r, err)
	}
	// Decided proposals leave the listing.
	l, err = d.Client.ListMemoryProposalsWithResponse(ctx)
	if err != nil || l.JSON200 == nil || len(l.JSON200.Corrections) != 0 || len(l.JSON200.Merges) != 0 {
		return fmt.Errorf("nothing left to decide: %+v (%w)", l.JSON200, err)
	}
	return nil
}

func statusOf(r *http.Response) string {
	if r == nil {
		return "<nil>"
	}
	return r.Status
}
