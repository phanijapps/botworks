package alaya

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"zbot/zh/domain"
)

// What the dream already wrote for an entity, and what it reports. The
// dream keeps ONE current briefing per entity: its idempotency is by
// EVIDENCE (briefingsFor/covers), the duplicates the old text comparison
// wrote are folded on the next pass (ToolDreamConsolidate), and the
// summary says so (folded).

// briefingsFor lists the entity's ACTIVE briefings — the dream's own records
// for it — oldest first. Idempotency is by EVIDENCE, not text: a real store
// held one entity briefed twice from the identical eight records, differing by
// a hair in two lines (0.9997 cosine), because this used to compare content.
func (s *System) briefingsFor(ctx context.Context, entityID string) []domain.MemoryRecord {
	page, err := s.storeSnapshot().RecordsMentioning(ctx, entityID, 100, "", []string{domain.ScopeOperator})
	if err != nil {
		return nil
	}
	var out []domain.MemoryRecord
	for _, r := range page.Items {
		// A briefing is a dream record TAGGED as one that cites evidence — never
		// any dream record with evidence tags (the reconcile phase writes
		// correction candidates that cite their two sides).
		if r.Status != domain.MemoryStatusActive || r.Provenance.Source != domain.SourceDream || !containsStr(r.Tags, "dream:briefing") || len(evidenceOf(&r)) == 0 {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// evidenceOf reads a briefing's cited record ids from its `evidence:` tags.
func evidenceOf(r *domain.MemoryRecord) map[string]bool {
	have := map[string]bool{}
	for _, tag := range r.Tags {
		if id, ok := strings.CutPrefix(tag, "evidence:"); ok {
			have[id] = true
		}
	}
	return have
}

// covers reports whether a briefing cites every one of the wanted records.
func covers(have map[string]bool, want []string) bool {
	for _, id := range want {
		if !have[id] {
			return false
		}
	}
	return true
}

// ToolDreamConsolidate is the dream folding its own duplicate briefings into
// one (never a record the user or the distiller wrote).
const ToolDreamConsolidate = "dream_consolidate"

// folded is the summary's clause for the duplicate briefings a dream removed.
func folded(out DreamOutcome) string {
	if out.Consolidated == 0 {
		return ""
	}
	return fmt.Sprintf(", %d duplicate briefing%s folded", out.Consolidated, plural(out.Consolidated))
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
