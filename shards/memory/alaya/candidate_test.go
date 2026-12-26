package alaya

import (
	"context"
	"errors"
	"strings"
	"testing"

	"zbot/zh/domain"
)

// B10: an inferred edge is recorded as a candidate — hidden from the main
// reads and from recall until corroborated, shown when asked for.
func TestInferredEdgesAreCandidates(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	out, err := s.ApplyDistillation(ctx, "c1", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "pnpm", Type: "tool"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme evaluated pnpm once"}},
		Relationships: []DistillationRelationship{{From: "Acme", To: "pnpm", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisInferred}},
	}, hostFor("c1"))
	if err != nil || len(out.Relationships) != 1 || !hasLine(out.Proposals, "candidate: inferred") {
		t.Fatalf("recorded as a candidate: %+v %v %v", out.Relationships, err, out.Proposals)
	}
	if out.Relationships[0].Confidence != 0.5 {
		t.Fatalf("a candidate carries 0.5: %v", out.Relationships[0].Confidence)
	}
	acme, _, _ := s.storeSnapshot().ResolveEntity(ctx, "acme", []string{domain.ScopeOperator})
	// Hidden from About by default; shown with IncludeCandidates, flagged.
	d, _ := s.About(ctx, domain.ExploreRequest{Target: acme.ID, Scopes: []string{domain.ScopeOperator}})
	if len(d.Neighborhood.Edges) != 0 {
		t.Fatalf("hidden from the main read: %+v", d.Neighborhood.Edges)
	}
	d, _ = s.About(ctx, domain.ExploreRequest{Target: acme.ID, Scopes: []string{domain.ScopeOperator}, IncludeCandidates: true})
	if len(d.Neighborhood.Edges) != 1 || !d.Neighborhood.Edges[0].Candidate {
		t.Fatalf("shown as a candidate when asked: %+v", d.Neighborhood.Edges)
	}
	// Never a step on a path, and no hop through it in recall.
	if p, _ := s.Paths(ctx, "acme", "pnpm", 2, []string{domain.ScopeOperator}); len(p.Paths) != 0 {
		t.Fatalf("a candidate is never a path: %+v", p)
	}
	// Corroborated by a stated contribution from another session: no longer a candidate.
	if _, err := s.ApplyDistillation(ctx, "c2", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "pnpm", Type: "tool"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme uses pnpm for every build"}},
		Relationships: []DistillationRelationship{{From: "Acme", To: "pnpm", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}},
	}, hostFor("c2")); err != nil {
		t.Fatal(err)
	}
	d, _ = s.About(ctx, domain.ExploreRequest{Target: acme.ID, Scopes: []string{domain.ScopeOperator}})
	if len(d.Neighborhood.Edges) != 1 || d.Neighborhood.Edges[0].Candidate || d.Neighborhood.Edges[0].Support != 2 {
		t.Fatalf("corroborated: a fact now, two sessions of support: %+v", d.Neighborhood.Edges)
	}
	if p, _ := s.Paths(ctx, "acme", "pnpm", 2, []string{domain.ScopeOperator}); len(p.Paths) != 1 {
		t.Fatalf("a path now: %+v", p)
	}
}

// X4: an agent's cited edge is stated; an uncited one stays an assertion; a
// dangling citation is refused.
func TestAgentEvidenceMakesAnEdgeStated(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	res, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme uses pnpm for every build"}}, hostFor("x1"))
	if err != nil {
		t.Fatal(err)
	}
	recID := res[0].Record.ID
	host := hostFor("x2")
	if _, err := s.Connect(ctx, domain.ConnectRequest{From: "Acme", To: "pnpm", Type: "uses", EvidenceRecordIds: []string{"mem_nope"}}, host); !isAlayaCode(err, domain.ErrInvalidInput) {
		t.Fatalf("a dangling citation is invalid_input: %v", err)
	}
	e, err := s.Connect(ctx, domain.ConnectRequest{From: "Acme", To: "pnpm", Type: "uses", EvidenceRecordIds: []string{recID}}, host)
	if err != nil || e.Confidence != 0.9 {
		t.Fatalf("a cited edge is stated at 0.9: %+v %v", e, err)
	}
	e2, err := s.Connect(ctx, domain.ConnectRequest{From: "Acme", To: "Vim", Type: "related_to"}, host)
	if err != nil || e2.Confidence != 0.6 {
		t.Fatalf("an uncited edge stays the agent's assertion at 0.6: %+v %v", e2, err)
	}
	// Through the tool, with the argument decoded.
	out, err := s.Dispatch(ctx, ToolConnect, []byte(`{"from":"Acme","to":"Node.js","type":"uses","evidence_record_ids":["`+recID+`"]}`), host)
	if err != nil || !strings.Contains(string(out), `"confidence":0.9`) {
		t.Fatalf("the tool accepts evidence_record_ids: %s %v", out, err)
	}
}

func isAlayaCode(err error, code domain.AlayaErrorCode) bool {
	var ae *domain.AlayaError
	return errors.As(err, &ae) && ae.Code == code
}
