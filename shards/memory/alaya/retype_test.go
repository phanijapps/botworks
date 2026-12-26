package alaya

import (
	"context"
	"errors"
	"testing"

	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// B2: the operator retypes an entity the distiller may only narrow.
func TestRetypeEntity(t *testing.T) {
	bus := eventbus.New()
	s := &System{store: newFakeDriver(), bus: bus}
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "s1", DistillationExtraction{Entities: []DistillationEntity{{Name: "India", Type: "other"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "India manufactures solar modules"}}}, hostFor("s1")); err != nil {
		t.Fatal(err)
	}
	india, _, _ := s.storeSnapshot().ResolveEntity(ctx, "india", []string{domain.ScopeOperator})
	sub := bus.Subscribe(ctx, OperatorTopic)
	got, err := s.RetypeEntity(ctx, india.ID, "place", "operator")
	if err != nil || got.Type != domain.EntityPlace || got.OntologyType != domain.EntityPlace {
		t.Fatalf("retyped to a place: %+v %v", got, err)
	}
	if e, _, _ := s.storeSnapshot().ResolveEntity(ctx, "india", []string{domain.ScopeOperator}); e.OntologyType != domain.EntityPlace {
		t.Fatalf("stored: %+v", e)
	}
	select {
	case ev := <-sub.Events():
		if p := ev.AlayaToolInvoked; p == nil || p.Tool != ToolRetypeEntity || len(p.AffectedIDs) != 1 {
			t.Fatalf("one retype event: %+v", p)
		}
	default:
		t.Fatal("one event expected")
	}
	// A type not in the registry, and one not accepted, are typed refusals.
	var rf *OntologyRefusal
	if _, err := s.RetypeEntity(ctx, india.ID, "kingdom", "operator"); !errors.As(err, &rf) || rf.Code != ReasonUnknownType {
		t.Fatalf("unknown type: %v", err)
	}
	// A PROPOSED type registers when a batch uses it (one vote: pending, not accepted).
	if _, err := s.ApplyDistillation(ctx, "s2", DistillationExtraction{ProposedTypes: []ProposedType{{Kind: "entity", Name: "region", Definition: "A region of a country.", Parent: "place"}},
		Entities:     []DistillationEntity{{Name: "Konkan", Type: "region"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "The Konkan coast", Entities: []string{"Konkan"}}}}, hostFor("s2")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RetypeEntity(ctx, india.ID, "region", "operator"); !errors.As(err, &rf) || rf.Code != ReasonNotAccepted {
		t.Fatalf("a proposed type is not accepted yet: %v", err)
	}
	var ae *domain.AlayaError
	if _, err := s.RetypeEntity(ctx, "ent_nope", "place", "operator"); !errors.As(err, &ae) || ae.Code != domain.ErrNotFound {
		t.Fatalf("unknown entity: %v", err)
	}
}

// B3: a paraphrased definition is the same definition for a promotion vote.
func TestPromotionByDefinitionSimilarity(t *testing.T) {
	s := newTestSystem(t)
	s.SetEmbedder(hashEmbedder{})
	ctx := context.Background()
	ballot := func(session, def string) {
		_, err := s.ApplyDistillation(ctx, session, DistillationExtraction{
			ProposedTypes: []ProposedType{{Kind: "entity", Name: "court_judgment", Definition: def, Parent: "concept"}},
			Entities:      []DistillationEntity{{Name: "Shirur Mutt", Type: "concept"}},
			Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "The Shirur Mutt case ruling"}},
		}, hostFor(session))
		if err != nil {
			t.Fatal(err)
		}
	}
	// The toy embedder is word overlap: these three differ by addition and order, as
	// paraphrases do — verbatim matching gave each its own conflict.
	ballot("v1", "A decision delivered by a court in a case.")
	ballot("v2", "A decision delivered by a court in a case, as a judgment.")
	ballot("v3", "A court decision delivered in a case.")
	ty, props, found, err := s.storeSnapshot().GetOntologyType(ctx, "entity:court_judgment")
	if err != nil || !found {
		t.Fatalf("the proposal: %v %v", found, err)
	}
	valid := 0
	for _, p := range props {
		if p.Valid {
			valid++
		}
	}
	if valid != 3 || ty.Status != domain.TypeAccepted {
		t.Fatalf("three paraphrased votes promote: %d valid, status %s", valid, ty.Status)
	}
}
