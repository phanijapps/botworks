package alaya

import (
	"context"
	"errors"
	"testing"

	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// R4 — operator forget, on the fake driver AND (gated) the real one.

func seedGraph(t *testing.T, s *System, ctx context.Context) (rec, ent, ent2, edge string) {
	t.Helper()
	host := wardHost("s-seed", "market-watcher")
	out, err := s.ApplyDistillation(ctx, "s-seed", DistillationExtraction{
		Entities: []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "Gizmo", Type: "tool"}},
		Observations: []domain.Observation{
			{Kind: domain.MemoryKindFact, Content: "Acme uses the gizmo", Entities: []string{"Acme", "Gizmo"}},
			{Kind: domain.MemoryKindFact, Content: "Acme is in Mumbai", Entities: []string{"Acme"}},
		},
		Relationships: []DistillationRelationship{{From: "Acme", To: "Gizmo", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}},
	}, host)
	if err != nil {
		t.Fatal(err)
	}
	acme, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "acme", []string{domain.ScopeOperator})
	if !ok {
		t.Fatal("acme")
	}
	gizmo, _, _ := s.storeSnapshot().ResolveEntity(ctx, "gizmo", []string{domain.ScopeOperator})
	for _, res := range out.Results { // the record that names both entities is the evidence
		if res.Record != nil && len(res.Record.Entities) == 2 {
			rec = res.Record.ID
			break
		}
	}
	if rec == "" {
		t.Fatal("the evidence record")
	}
	edges, _ := s.storeSnapshot().Neighborhood(ctx, acme.ID, 1, nil, 10, []string{domain.ScopeOperator})
	if len(edges.Edges) != 1 {
		t.Fatalf("one edge: %+v", edges.Edges)
	}
	return rec, acme.ID, gizmo.ID, edges.Edges[0].ID
}

func TestForgetRecordCleansUpAndEmits(t *testing.T) {
	bus := eventbus.New()
	s := &System{store: newFakeDriver(), bus: bus}
	ctx := context.Background()
	rec, acme, _, edge := seedGraph(t, s, ctx)
	sub := bus.Subscribe(ctx, OperatorTopic)
	counts, err := s.ForgetRecord(ctx, rec)
	if err != nil || counts.Records != 1 || counts.Contributions < 1 {
		t.Fatalf("the record and its contribution: %+v %v", counts, err)
	}
	if _, err := s.storeSnapshot().GetRecord(ctx, rec); err == nil {
		t.Fatal("the record is gone")
	}
	// The edge survives; its ledger row lost the citation (it reads as unrecorded now).
	if e, ok, _ := s.storeSnapshot().GetRelationship(ctx, edge); !ok || e.ID != edge {
		t.Fatalf("the edge stays, flagged by its (now empty) evidence: %v", ok)
	}
	units, _, _ := s.storeSnapshot().ListRelationshipContributions(ctx, edge, 10)
	for _, u := range units {
		if len(u.RecordIDs) != 0 {
			t.Fatalf("the citation was removed: %+v", u)
		}
	}
	if _, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "acme", []string{domain.ScopeOperator}); !ok || acme == "" {
		t.Fatal("the entities stay")
	}
	// An unknown id is a refusal, never a silent success.
	var ae *domain.AlayaError
	if _, err := s.ForgetRecord(ctx, "mem_nope"); !errors.As(err, &ae) || ae.Code != domain.ErrNotFound {
		t.Fatalf("unknown record: %v", err)
	}
	// One event, ids only.
	select {
	case ev := <-sub.Events():
		if p := ev.AlayaToolInvoked; p == nil || p.Tool != ToolForgetRecord || len(p.AffectedIDs) != 1 || p.AffectedIDs[0] != rec {
			t.Fatalf("the event: %+v", p)
		}
	default:
		t.Fatal("one event expected")
	}
}

func TestForgetEntityTakesItsEdgesAndMentions(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	_, acme, gizmo, edge := seedGraph(t, s, ctx)
	counts, err := s.ForgetEntity(ctx, acme)
	if err != nil || counts.Entities != 1 || counts.Relationships != 1 || counts.Mentions != 2 || counts.Contributions < 1 {
		t.Fatalf("the entity, its edge, the edge's ledger row and its two mentions: %+v %v", counts, err)
	}
	if _, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "acme", []string{domain.ScopeOperator}); ok {
		t.Fatal("acme is gone")
	}
	if _, ok, _ := s.storeSnapshot().GetRelationship(ctx, edge); ok {
		t.Fatal("its edge is gone")
	}
	if e, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "gizmo", []string{domain.ScopeOperator}); !ok || e.ID != gizmo {
		t.Fatal("the other endpoint stays")
	}
	page, _ := s.History(ctx, domain.HistoryRequest{Limit: 10, Scopes: []string{domain.ScopeOperator}})
	if len(page.Items) != 2 {
		t.Fatalf("the records stay: %d", len(page.Items))
	}
	for _, r := range page.Items {
		if containsStr(r.Entities, acme) {
			t.Fatalf("no record names acme anymore: %+v", r.Entities)
		}
	}
	var ae *domain.AlayaError
	if _, err := s.ForgetEntity(ctx, "ent_nope"); !errors.As(err, &ae) || ae.Code != domain.ErrNotFound {
		t.Fatalf("unknown entity: %v", err)
	}
}

func TestForgetRelationshipAndRealm(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	_, _, gizmo, edge := seedGraph(t, s, ctx)
	if c, err := s.ForgetRelationship(ctx, edge); err != nil || c.Relationships != 1 {
		t.Fatalf("the edge: %+v %v", c, err)
	}
	var ae *domain.AlayaError
	if _, err := s.ForgetRelationship(ctx, edge); !errors.As(err, &ae) || ae.Code != domain.ErrNotFound {
		t.Fatalf("gone twice is not-found: %v", err)
	}
	// The whole ward realm: records, both entities (no reference left), the user's realm untouched.
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "the user's own note"}}, wardHost("u", "")); err != nil {
		t.Fatal(err)
	}
	counts, err := s.ForgetRealm(ctx, domain.RealmForWard("market-watcher"))
	if err != nil || counts.Records != 2 || counts.Entities != 2 {
		t.Fatalf("the realm's records and its two entities: %+v %v", counts, err)
	}
	if _, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "gizmo", []string{domain.ScopeOperator}); ok || gizmo == "" {
		t.Fatal("gizmo went with its realm")
	}
	page, _ := s.History(ctx, domain.HistoryRequest{Limit: 10, Scopes: []string{domain.ScopeOperator}})
	if len(page.Items) != 1 || page.Items[0].Content != "the user's own note" {
		t.Fatalf("the user's model is untouched: %+v", page.Items)
	}
	// The protected realms refuse.
	if _, err := s.ForgetRealm(ctx, domain.RealmUser); err == nil {
		t.Fatal("the user's realm cannot be forgotten as a whole")
	}
}
