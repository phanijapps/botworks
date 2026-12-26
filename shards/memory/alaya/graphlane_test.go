package alaya

import (
	"context"
	"strings"
	"testing"

	"zbot/zh/domain"
)

// C1 — the graph lane matches multi-word names and aliases, walks one hop
// out through the edges, and respects the scopes.
func TestGraphLaneMatchesPhrasesAndWalksOneHop(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	// NVIDIA Corporation (alias NVDA) — uses → CUDA — part of → NVIDIA Corporation. India (a place).
	if _, err := s.ApplyDistillation(ctx, "g1", DistillationExtraction{
		Entities: []DistillationEntity{{Name: "NVIDIA Corporation", Type: "organization", Aliases: []string{"NVDA"}}, {Name: "CUDA", Type: "tool"}, {Name: "India", Type: "place"}},
		Observations: []domain.Observation{
			{Kind: domain.MemoryKindFact, Content: "NVIDIA Corporation makes GPUs", Entities: []string{"NVIDIA Corporation"}},
			{Kind: domain.MemoryKindFact, Content: "CUDA is a parallel computing platform", Entities: []string{"CUDA"}},
			{Kind: domain.MemoryKindFact, Content: "India manufactures solar modules", Entities: []string{"India"}},
		},
		Relationships: []DistillationRelationship{
			{From: "NVIDIA Corporation", To: "CUDA", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated},
			{From: "CUDA", To: "NVIDIA Corporation", Type: "part_of", EvidenceSlots: []int{1}, Basis: domain.BasisStated},
		},
	}, hostFor("g1")); err != nil {
		t.Fatal(err)
	}
	// "nvidia corporation" — two words — resolves through the name index; its
	// neighbour CUDA's record arrives through the graph-1hop lane.
	page, err := s.Recall(ctx, domain.RecallRequest{Query: "who makes nvidia corporation gpus", Limit: 10, Scopes: []string{domain.ScopeOperator}}, domain.AlayaHostContext{})
	if err != nil {
		t.Fatal(err)
	}
	var sawGPU, sawCUDA bool
	for _, h := range page.Items {
		if strings.Contains(h.Record.Content, "makes GPUs") {
			sawGPU = true
			if !hasLane(h.Lanes, domain.LaneGraph) {
				t.Fatalf("the entity's own record rides the graph lane: %v", h.Lanes)
			}
		}
		if strings.Contains(h.Record.Content, "CUDA") {
			sawCUDA = true
			if !hasLane(h.Lanes, LaneGraphHop) {
				t.Fatalf("the neighbour's record rides graph-1hop: %v", h.Lanes)
			}
		}
	}
	if !sawGPU || !sawCUDA {
		t.Fatalf("phrase match and one hop: gpu=%v cuda=%v (%+v)", sawGPU, sawCUDA, page.Items)
	}
	// An alias resolves too; an unrelated query pulls nothing through the hop.
	if page, _ := s.Recall(ctx, domain.RecallRequest{Query: "nvda", Limit: 10}, domain.AlayaHostContext{}); len(page.Items) == 0 {
		t.Fatal("an alias resolves through the lane")
	}
	// The index rebuilds after a write: a new entity is found on the next recall.
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Northwind Energy builds solar cells", Entities: []string{"Northwind Energy"}}}, hostFor("g2")); err != nil {
		t.Fatal(err)
	}
	if page, _ := s.Recall(ctx, domain.RecallRequest{Query: "northwind energy", Limit: 10}, domain.AlayaHostContext{}); len(page.Items) == 0 {
		t.Fatal("a multi-word entity created after the index was built is found")
	}
	// Scopes: a ward's record is not pulled through the hop for chat.
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "CUDA roadmap for the lora tuner", Entities: []string{"CUDA"}}}, wardHost("g3", "pixelforge")); err != nil {
		t.Fatal(err)
	}
	page, _ = s.Recall(ctx, domain.RecallRequest{Query: "nvidia corporation", Limit: 10}, domain.AlayaHostContext{}) // chat: {user, shared}
	for _, h := range page.Items {
		if h.Record.Realm == domain.RealmForWard("pixelforge") {
			t.Fatal("a ward's record does not reach chat through the hop")
		}
	}
}

func hasLane(lanes []domain.RecallLane, want domain.RecallLane) bool {
	for _, l := range lanes {
		if l == want {
			return true
		}
	}
	return false
}
