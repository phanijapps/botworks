package alaya

// The batch's ACCOUNT: what it proposed, refused and capped, the write
// path's semantic decisions (X1/X2) as report lines, and its one event.
// apply.go commits the batch; this is how it tells the operator what it did.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"zbot/zh/domain"
)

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

// resultsNotes surfaces the write path's semantic decisions (X1/X2) as
// report lines — a merge by cosine, a near duplicate, a targeted or
// untargeted correction — so the operator reads them where the batch's
// other decisions are read.
type resultNote struct{ key, note string }

func resultsNotes(results []domain.RememberResult) []resultNote {
	var out []resultNote
	for _, r := range results {
		if r.Note == "" || r.Record == nil {
			continue
		}
		out = append(out, resultNote{key: "observation " + r.Record.ID, note: r.Note})
	}
	return out
}
