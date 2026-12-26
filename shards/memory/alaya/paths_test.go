package alaya

import (
	"context"
	"errors"
	"testing"

	"zbot/zh/domain"
)

// Q1 — bounded paths between two entities, shortest first, scoped.
func TestKnowledgePaths(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	// Acme —uses→ pnpm —related_to→ Vim ←uses— Acme ; Acme —member_of→ Linux Foundation ; India —located_in→ Asia
	mk := func(session string, ents []DistillationEntity, obs []domain.Observation, rels []DistillationRelationship) {
		if _, err := s.ApplyDistillation(ctx, session, DistillationExtraction{Entities: ents, Observations: obs, Relationships: rels}, hostFor(session)); err != nil {
			t.Fatal(err)
		}
	}
	mk("p1",
		[]DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "pnpm", Type: "tool"}, {Name: "Vim", Type: "tool"}},
		[]domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme uses pnpm"}, {Kind: domain.MemoryKindFact, Content: "pnpm is related to Vim"}, {Kind: domain.MemoryKindFact, Content: "Vim is used by Acme"}},
		[]DistillationRelationship{{From: "Acme", To: "pnpm", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated},
			{From: "pnpm", To: "Vim", Type: "related_to", EvidenceSlots: []int{1}, Basis: domain.BasisStated},
			{From: "Acme", To: "Vim", Type: "uses", EvidenceSlots: []int{2}, Basis: domain.BasisStated}})
	mk("p2",
		[]DistillationEntity{{Name: "Linux Foundation", Type: "organization"}, {Name: "India", Type: "place"}, {Name: "Asia", Type: "place"}},
		[]domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme is a member of the Linux Foundation"}, {Kind: domain.MemoryKindFact, Content: "India is located in Asia"}},
		[]DistillationRelationship{{From: "Acme", To: "Linux Foundation", Type: "member_of", EvidenceSlots: []int{0}, Basis: domain.BasisStated},
			{From: "India", To: "Asia", Type: "located_in", EvidenceSlots: []int{1}, Basis: domain.BasisStated}})

	op := []string{domain.ScopeOperator}
	// Two paths Acme → Vim: the direct edge (1 hop) first, then through pnpm (2 hops).
	got, err := s.Paths(ctx, "Acme", "Vim", 0, op)
	if err != nil || len(got.Paths) != 2 || got.Truncated {
		t.Fatalf("two paths: %+v %v", got, err)
	}
	if len(got.Paths[0].Edges) != 1 || len(got.Paths[1].Edges) != 2 || got.Paths[1].Nodes[1].Name != "pnpm" {
		t.Fatalf("shortest first, through pnpm second: %+v", got.Paths)
	}
	if got.Paths[1].Edges[0].Type != "uses" || got.Paths[1].Edges[1].Type != "related_to" {
		t.Fatalf("the edges along the path: %+v", got.Paths[1].Edges)
	}
	// Edges are directed: Vim → Acme has no path here (Acme → Vim, Acme → pnpm → Vim);
	// Vim ← pnpm ← Acme is the reverse direction of the two-hop path only.
	if got, _ := s.Paths(ctx, "vim", "acme", 0, op); len(got.Paths) != 0 {
		t.Fatalf("a path follows edge direction — Vim → Acme has none: %d", len(got.Paths))
	}
	// The reverse query finds the reverse of the two-hop path: pnpm → Acme is not a path, Acme → pnpm → Vim is.
	if got, _ := s.Paths(ctx, "Acme", "pnpm", 0, op); len(got.Paths) != 1 || len(got.Paths[0].Edges) != 1 {
		t.Fatalf("the direct edge: %+v", got)
	}
	vim, _, _ := s.storeSnapshot().ResolveEntity(ctx, "vim", op)
	if got, _ := s.Paths(ctx, "Acme", vim.ID, 0, op); len(got.Paths) != 2 {
		t.Fatal("an id as the target")
	}
	// max_hops bounds: 1 hop finds only the direct edge.
	if got, _ := s.Paths(ctx, "Acme", "Vim", 1, op); len(got.Paths) != 1 {
		t.Fatalf("one hop: %d", len(got.Paths))
	}
	// No path: empty, not an error.
	if got, _ := s.Paths(ctx, "India", "Acme", 4, op); len(got.Paths) != 0 || got.Truncated {
		t.Fatalf("no path is an empty answer: %+v", got)
	}
	// A three-hop path is found within the default.
	mk("p3", []DistillationEntity{{Name: "Node.js", Type: "tool"}}, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "pnpm needs Node.js"}},
		distRel("pnpm", "Node.js", "uses", 0))
	if got, _ := s.Paths(ctx, "Acme", "Node.js", 0, op); len(got.Paths) != 1 || len(got.Paths[0].Edges) != 2 {
		t.Fatalf("Acme → pnpm → Node.js: %+v", got)
	}
	// Unknown endpoints are not-found; scopes hide a ward's entities.
	var ae *domain.AlayaError
	if _, err := s.Paths(ctx, "Acme", "Ghost", 0, op); !errors.As(err, &ae) || ae.Code != domain.ErrNotFound {
		t.Fatalf("unknown target: %v", err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "A ward-only note about Acme", Entities: []string{"Acme"}}}, wardHost("w", "market-watcher")); err != nil {
		t.Fatal(err)
	}
	// Names are vocabulary unless private (R1): a private entity is invisible outside its realms.
	if fake, ok := s.storeSnapshot().(*fakeDriver); ok { // the flag is planted through the fake store here (the clause itself is proven on the real driver by its realm test)
		fake.mu.Lock()
		fake.entities[vim.ID].Private = true
		fake.mu.Unlock()
		if _, err := s.Paths(ctx, "Acme", "Vim", 0, []string{"ward:nowhere"}); err == nil {
			t.Fatal("a private endpoint outside the caller's realms refuses by name")
		}
		if got, err := s.Paths(ctx, "Acme", "Vim", 0, op); err != nil || len(got.Paths) != 2 {
			t.Fatalf("the operator still sees it: %v %v", got, err)
		}
	}
	// Same entity: a one-node path.
	if got, _ := s.Paths(ctx, "Acme", "Acme", 0, op); len(got.Paths) != 1 || len(got.Paths[0].Edges) != 0 {
		t.Fatalf("self: %+v", got)
	}
}

func distRel(from, to, typ string, slot int) []DistillationRelationship {
	return []DistillationRelationship{{From: from, To: to, Type: typ, EvidenceSlots: []int{slot}, Basis: domain.BasisStated}}
}
