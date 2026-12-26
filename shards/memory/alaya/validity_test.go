package alaya

import (
	"context"
	"testing"
	"time"

	"zbot/zh/domain"
)

// A6 + X3: a record points at the message it restates, carries its
// validity, and a correction ends its target's validity; recall drops
// what is no longer true.
func TestMessageTraceAndValidity(t *testing.T) {
	s := newTestSystem(t)
	s.SetEmbedder(hashEmbedder{})
	ctx := context.Background()
	res, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses pnpm as the package manager", Message: 42, ValidFrom: "2026-06"}}, hostFor("v1"))
	if err != nil {
		t.Fatal(err)
	}
	rec := res[0].Record
	if rec.Provenance.MessageSeq == nil || *rec.Provenance.MessageSeq != 42 {
		t.Fatalf("the record points at message 42: %+v", rec.Provenance)
	}
	if rec.ValidFrom == nil || rec.ValidFrom.Year() != 2026 || rec.ValidFrom.Month() != time.June {
		t.Fatalf("valid_from parsed from \"2026-06\": %v", rec.ValidFrom)
	}
	embedAll(t, s)
	// A correction targets it (0.894 on the toy — above the 0.86 target bar; the 0.816 wording
	// is deliberately refused, see TestSemanticDedupMergesNearAndTargetsCorrections): the
	// target gets valid_to = now, and recall no longer returns it.
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindCorrection, Content: "Uses pnpm as the package manager, corrected"}}, hostFor("v2")); err != nil {
		t.Fatal(err)
	}
	old, _ := s.storeSnapshot().GetRecord(ctx, rec.ID)
	if old.ValidTo == nil || old.Status != domain.MemoryStatusSuperseded {
		t.Fatalf("the target's validity ended with the correction: %+v", old)
	}
	recalled := func(req domain.RecallRequest) (oldSeen bool) {
		page, _ := s.Recall(ctx, req, domain.AlayaHostContext{})
		for _, h := range page.Items {
			if h.Record.ID == rec.ID {
				oldSeen = true
			}
		}
		return oldSeen
	}
	if recalled(domain.RecallRequest{Query: "pnpm", Limit: 10}) {
		t.Fatal("a statement that is no longer true is not recalled")
	}
	if !recalled(domain.RecallRequest{Query: "pnpm", Limit: 10, IncludeEnded: true}) {
		t.Fatal("include_ended keeps it")
	}
}
