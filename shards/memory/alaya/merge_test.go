package alaya

import (
	"context"
	"testing"
	"zbot/zh/domain"
)

// B1 v3 — the operator's merge, one transaction: records cite the survivor,
// edges through the folded row are re-pointed WITH their units (what was
// asserted stays as asserted), an edge between the two rows is dropped as a
// self-loop, the count folds, the folded row is gone, and one event names both.
// The fixture has the shape a real store had: a short name and the full
// name, where one's name is the other's alias.
func TestMergeEntityFoldsRecordsEdgesUnitsAndCounts(t *testing.T) {
	s, bus := newTestSystemWithBus(t) // the fake, or the real driver under ALAYA_DRIVER=ladybug
	ctx := context.Background()
	// The live shape, built the way history built it: the row first, then the other row
	// given its name as an alias — through the driver, as the legacy writer did (today's
	// governed batch refuses that alias, B1 v1; a name that is another's alias resolves to
	// its owner, B1 v2 — so the twin cannot be born any other way now).
	if _, err := s.storeSnapshot().UpsertEntity(ctx, domain.EntityUpsert{Name: "NVDA", Type: "other"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.storeSnapshot().UpsertEntity(ctx, domain.EntityUpsert{Name: "NVIDIA Corporation", Type: "other", Aliases: []string{"nvda"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "NVIDIA Corporation is in Santa Clara", Entities: []string{"NVIDIA Corporation"}}}, hostFor("s1")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyDistillation(ctx, "s2", DistillationExtraction{Entities: []DistillationEntity{{Name: "NVDA", Type: "other"}, {Name: "NVIDIA Corporation", Type: "other"}, {Name: "Acme", Type: "organization"}},
		Observations: []domain.Observation{
			{Kind: domain.MemoryKindFact, Content: "Acme uses NVDA chips", Entities: []string{"Acme", "NVDA"}},
			{Kind: domain.MemoryKindFact, Content: "NVDA and NVIDIA Corporation name the same company", Entities: []string{"NVDA", "NVIDIA Corporation"}},
		},
		Relationships: []DistillationRelationship{
			{From: "Acme", To: "NVDA", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated},
			{From: "NVDA", To: "NVIDIA Corporation", Type: "related_to", EvidenceSlots: []int{1}, Basis: domain.BasisStated},
		}}, hostFor("s2")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "NVDA is a ticker symbol", Entities: []string{"NVDA"}}}, hostFor("s3")); err != nil {
		t.Fatal(err)
	}
	nvda, corp, acme := EntityIDForName("nvda"), EntityIDForName("nvidia corporation"), EntityIDForName("acme")
	before, _, _ := s.storeSnapshot().ResolveEntity(ctx, "nvda", []string{domain.ScopeOperator})
	corpBefore, _, _ := s.storeSnapshot().ResolveEntity(ctx, "nvidia corporation", []string{domain.ScopeOperator})
	if before.MentionCount < 2 || corpBefore.MentionCount < 2 {
		t.Fatalf("fixture: NVDA cited by two records (%+v), the corporation by one (%+v)", before, corpBefore)
	}

	// Duplicates, both ways, by the shared spelling.
	dups, err := s.EntityDuplicates(ctx, nvda)
	if err != nil || len(dups) != 1 || dups[0].Entity.ID != corp || len(dups[0].Shared) != 1 || dups[0].Shared[0] != "NVDA" {
		t.Fatalf("NVDA's duplicate is the corporation that aliases it: %+v %v", dups, err)
	}
	if dups, err = s.EntityDuplicates(ctx, corp); err != nil || len(dups) != 1 || dups[0].Entity.ID != nvda {
		t.Fatalf("and the other way round: %+v %v", dups, err)
	}

	out, err := s.MergeEntity(ctx, nvda, corp)
	if err != nil {
		t.Fatal(err)
	}
	if out.Into != corp || out.Folded != nvda || out.Records != 3 || out.Edges != 1 || out.Dropped != 1 {
		t.Fatalf("the outcome: %+v", out)
	}
	var mergeEvent *domain.AlayaToolInvokedPayload
	for i := len(bus.events) - 1; i >= 0; i-- {
		if ev := bus.events[i]; ev.Kind == domain.EventAlayaToolInvoked && ev.AlayaToolInvoked != nil && ev.AlayaToolInvoked.Tool == ToolMergeEntity {
			mergeEvent = ev.AlayaToolInvoked
			break
		}
	}
	if mergeEvent == nil || len(mergeEvent.AffectedIDs) != 2 || mergeEvent.AffectedIDs[0] != nvda || mergeEvent.AffectedIDs[1] != corp || mergeEvent.Provenance == nil || mergeEvent.Provenance.SessionID != OperatorTopic {
		t.Fatalf("one entity_merge event naming both, on the operator topic: %+v", mergeEvent)
	}
	// The folded row is gone; its id is an error, not a silent no-op.
	if _, found, _ := s.storeSnapshot().ResolveEntity(ctx, nvda, []string{domain.ScopeOperator}); found {
		t.Fatal("the folded row is deleted")
	}
	if _, err := s.MergeEntity(ctx, nvda, corp); err == nil {
		t.Fatal("merging a row that no longer exists is an error")
	}
	if _, err := s.MergeEntity(ctx, corp, corp); err == nil {
		t.Fatal("an entity cannot be merged into itself")
	}
	// The survivor carries the count.
	after, _, _ := s.storeSnapshot().ResolveEntity(ctx, "nvidia corporation", []string{domain.ScopeOperator})
	if after.MentionCount != corpBefore.MentionCount+before.MentionCount {
		t.Fatalf("the mention counts fold: before %d+%d, after %d", corpBefore.MentionCount, before.MentionCount, after.MentionCount)
	}
	// Records cite the survivor, never the folded row.
	page, _ := s.storeSnapshot().ListRecords(ctx, domain.HistoryRequest{Limit: 50, Scopes: []string{domain.ScopeOperator}})
	for _, r := range page.Items {
		if r.Status != domain.MemoryStatusActive {
			continue
		}
		for _, id := range r.Entities {
			if id == nvda {
				t.Fatalf("record %s still cites the folded row", r.ID)
			}
		}
	}
	// Edges: Acme → the corporation (uses), its unit moved and still asserting what it asserted; the NVDA ↔ corporation edge is gone.
	rels, _ := s.storeSnapshot().ListRelationships(ctx, 50)
	var moved *domain.Relationship
	for i := range rels {
		r := &rels[i]
		if r.From == nvda || r.To == nvda {
			t.Fatalf("an edge still runs through the folded row: %+v", r)
		}
		if r.From == acme && r.To == corp && r.Type == "uses" {
			moved = r
		}
	}
	if moved == nil {
		t.Fatalf("the Acme edge is re-pointed to the survivor: %+v", rels)
	}
	units, _, _ := s.storeSnapshot().ListRelationshipContributions(ctx, moved.ID, 10)
	if len(units) != 1 || units[0].AssertedTo != nvda || units[0].AssertedFrom != acme || units[0].Basis != domain.BasisStated {
		t.Fatalf("the unit moved with the edge, as it was asserted: %+v", units)
	}
}

// A fold that adds NO alias — the folded row's name is a third row's spelling, so it
// is not the survivor's to take — leaves the survivor's (empty) alias list empty. The
// engine cannot bind an empty list; the fold writes the aliases only when there are any.
func TestMergeThatAddsNoAliasLeavesTheSurvivorsEmptyListAlone(t *testing.T) {
	s, _ := newTestSystemWithBus(t)
	ctx := context.Background()
	for _, e := range []domain.EntityUpsert{{Name: "Gamma", Type: "other"}, {Name: "Alpha", Type: "other"}, {Name: "Delta", Type: "other", Aliases: []string{"alpha"}}} {
		if _, err := s.storeSnapshot().UpsertEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	alpha, gamma := EntityIDForName("alpha"), EntityIDForName("gamma")
	out, err := s.MergeEntity(ctx, alpha, gamma)
	if err != nil {
		t.Fatal(err)
	}
	if out.Aliases != 0 || out.Records != 0 || out.Edges != 0 {
		t.Fatalf("nothing to move, no alias to add: %+v", out)
	}
	g, found, _ := s.storeSnapshot().ResolveEntity(ctx, gamma, []string{domain.ScopeOperator})
	if !found || len(g.Aliases) != 0 {
		t.Fatalf("the survivor's aliases stay empty: %+v", g)
	}
	if d, found, _ := s.storeSnapshot().ResolveEntity(ctx, "alpha", []string{domain.ScopeOperator}); !found || d.Name != "Delta" {
		t.Fatalf("'alpha' still names Delta: %+v %v", d, found)
	}
	// Then Delta folds into Gamma: both of its spellings are free NOW (Alpha is gone,
	// and Delta is the folded row — its own name never blocks its transfer) and move.
	out, err = s.MergeEntity(ctx, EntityIDForName("delta"), gamma)
	if err != nil || out.Aliases != 2 {
		t.Fatalf("the folded row's name and its free alias move with it: %+v %v", out, err)
	}
	if g, _, _ := s.storeSnapshot().ResolveEntity(ctx, "gamma", []string{domain.ScopeOperator}); len(g.Aliases) != 2 {
		t.Fatalf("Gamma carries both: %+v", g.Aliases)
	}
	if d, found, _ := s.storeSnapshot().ResolveEntity(ctx, "alpha", []string{domain.ScopeOperator}); !found || d.ID != gamma {
		t.Fatalf("'alpha' now names Gamma: %+v %v", d, found)
	}
}
