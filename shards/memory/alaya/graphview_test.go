package alaya

import (
	"context"
	"testing"

	"zbot/zh/domain"
)

// D1: the whole graph for the map — nodes with degree and record counts,
// the edges between kept nodes, full-graph stats, scopes and the bound.
func TestGraphView(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "g1", DistillationExtraction{
		Entities: []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "pnpm", Type: "tool"}, {Name: "Vim", Type: "tool"}},
		Observations: []domain.Observation{
			{Kind: domain.MemoryKindFact, Content: "Acme uses pnpm", Entities: []string{"Acme", "pnpm"}},
			{Kind: domain.MemoryKindFact, Content: "Acme uses Vim", Entities: []string{"Acme", "Vim"}},
			{Kind: domain.MemoryKindFact, Content: "pnpm is related to Vim", Entities: []string{"pnpm", "Vim"}},
		},
		Relationships: []DistillationRelationship{
			{From: "Acme", To: "pnpm", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated},
			{From: "Acme", To: "Vim", Type: "uses", EvidenceSlots: []int{1}, Basis: domain.BasisStated},
			{From: "pnpm", To: "Vim", Type: "related_to", EvidenceSlots: []int{2}, Basis: domain.BasisStated},
		},
	}, hostFor("g1")); err != nil {
		t.Fatal(err)
	}
	// A ward's entity (born in the ward through its own batch) and a record naming it.
	if _, err := s.ApplyDistillation(ctx, "g2", DistillationExtraction{
		Entities:     []DistillationEntity{{Name: "Codename", Type: "project"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "The codename project ships in March", Entities: []string{"Codename"}}},
	}, wardHost("g2", "market-watcher")); err != nil {
		t.Fatal(err)
	}
	op := []string{domain.ScopeOperator}
	got, err := s.GraphView(ctx, 0, false, op)
	if err != nil || len(got.Items) != 4 || len(got.Relationships) != 3 {
		t.Fatalf("four nodes, three edges: %+v %v", got, err)
	}
	// The most connected first; degree and the records naming it.
	if got.Items[0].Name != "Acme" || got.Items[0].DegreeOut != 2 || got.Items[0].DegreeIn != 0 || got.Items[0].Records != 2 {
		t.Fatalf("Acme leads with two out-edges and two records: %+v", got.Items[0])
	}
	if got.Items[1].Name != "Vim" || got.Items[1].DegreeIn != 2 {
		t.Fatalf("Vim has two in-edges: %+v", got.Items[1])
	}
	st := got.Stats
	if st.Entities != 4 || st.Relationships != 3 || st.Isolated != 1 || st.ByType["tool"] != 2 || st.ByRealm[string(domain.RealmForWard("market-watcher"))] != 1 || st.ByBasis["stated"] != 3 {
		t.Fatalf("the full stats: %+v", st)
	}
	// The bound keeps the most connected; edges only between kept nodes.
	got, _ = s.GraphView(ctx, 2, false, op)
	if len(got.Items) != 2 || got.Items[0].Name != "Acme" || got.Items[1].Name != "Vim" || len(got.Relationships) != 1 || got.Relationships[0].Type != "uses" {
		t.Fatalf("two kept, the edge between them: %+v", got)
	}
	if got.Stats.Entities != 4 {
		t.Fatalf("stats stay over the FULL graph: %+v", got.Stats)
	}
	// Chat's scope: names are vocabulary (a node born in a ward is still a name),
	// but its RECORDS are not readable — the count is the scope's, not the graph's.
	got, _ = s.GraphView(ctx, 0, false, nil)
	var codename *GraphNode
	for i := range got.Items {
		if got.Items[i].Name == "Codename" {
			codename = &got.Items[i]
		}
	}
	if codename == nil || codename.Records != 0 {
		t.Fatalf("the ward's node is a name; its records stay in the ward: %+v", codename)
	}
	// A candidate edge is hidden unless asked for.
	if _, err := s.ApplyDistillation(ctx, "g3", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "Node.js", Type: "tool"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme evaluated Node.js"}},
		Relationships: []DistillationRelationship{{From: "Acme", To: "Node.js", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisInferred}},
	}, hostFor("g3")); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GraphView(ctx, 0, false, op); len(got.Items) != 5 || len(got.Relationships) != 3 {
		t.Fatalf("the candidate edge is hidden by default: %d edges", len(got.Relationships))
	}
	if got, _ := s.GraphView(ctx, 0, true, op); len(got.Relationships) != 4 {
		t.Fatalf("shown when asked: %d edges", len(got.Relationships))
	}
}

// The map's state marks: a node carries how many records naming it the dream
// flagged stale, and how many are open proposals for the operator — a merge
// candidate or an unapplied correction candidate. Nothing marked: zero.
func TestGraphViewCarriesTheDreamsMarks(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "m1", DistillationExtraction{
		Entities: []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "pnpm", Type: "tool"}},
		Observations: []domain.Observation{
			{Kind: domain.MemoryKindFact, Content: "Acme uses pnpm", Entities: []string{"Acme", "pnpm"}},
			{Kind: domain.MemoryKindFact, Content: "Acme is large", Entities: []string{"Acme"}},
			{Kind: domain.MemoryKindFact, Content: "Acme hires slowly", Entities: []string{"Acme"}},
		},
	}, hostFor("m1")); err != nil {
		t.Fatal(err)
	}
	if err := s.TagRecords(ctx, []string{byContentID(t, s, "Acme is large")}, TagStale); err != nil {
		t.Fatal(err)
	}
	if err := s.TagRecords(ctx, []string{byContentID(t, s, "Acme hires slowly")}, TagMergeCandidate); err != nil {
		t.Fatal(err)
	}
	got, err := s.GraphView(ctx, 0, false, []string{domain.ScopeOperator})
	if err != nil || len(got.Items) != 2 {
		t.Fatalf("two nodes: %+v %v", got, err)
	}
	for _, n := range got.Items {
		switch n.Name {
		case "Acme":
			if n.Stale != 1 || n.Proposed != 1 {
				t.Fatalf("Acme carries one stale and one proposed record: %+v", n)
			}
		case "pnpm":
			if n.Stale != 0 || n.Proposed != 0 {
				t.Fatalf("pnpm carries none: %+v", n)
			}
		}
	}
}

func byContentID(t *testing.T, s *System, content string) string {
	t.Helper()
	page, err := s.History(context.Background(), domain.HistoryRequest{Scopes: []string{domain.ScopeOperator}, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range page.Items {
		if r.Content == content {
			return r.ID
		}
	}
	t.Fatalf("no record %q", content)
	return ""
}
