package alaya

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

// The registry rules on the fake driver (knowledge-ontology D-O4–D-O7,
// D-O12): typed writes resolve or refuse; proposals validate, vote once
// per session, promote at the third MATCHING vote, respect both caps;
// the operator's decisions carry typed refusals; refinement is narrow.

func hostFor(session string) domain.AlayaHostContext {
	return domain.AlayaHostContext{Source: domain.SourceDistiller, SessionID: session, AgentID: "distiller"}
}

// runProps runs proposals through the real path — prepare (reads only),
// then commit in one transaction — and returns the proposal report.
func runProps(s *System, session string, props ...ProposedType) (proposalReport, error) {
	batch, _, report, err := s.prepareDistillation(context.Background(), session, DistillationExtraction{ProposedTypes: props}, hostFor(session)) // takes s.mu itself
	if err != nil {
		return report, err
	}
	_, err = s.storeSnapshot().ApplyDistillation(context.Background(), batch)
	return report, err
}

// applyProps is runProps with a FRESH session every time (the marker
// keys on it), for tests that count sessions.
func applyProps(s *System, session string, props ...ProposedType) proposalReport {
	report, err := runProps(s, session+"-"+newID("run"), props...)
	if err != nil {
		panic(err)
	}
	return report
}

func lookup(s *System, id string) domain.OntologyType {
	t, _, _ := s.GetOntologyType(context.Background(), id)
	return t
}

func TestOntologyTypedWritesResolveOrRefuse(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	drv := s.storeSnapshot()
	for _, tc := range []struct{ name, want string }{{"tool", "tool"}, {"Org", "organization"}, {"organization", "organization"}} {
		got, err := s.resolveTypeForWrite(ctx, drv, domain.KindEntity, tc.name)
		if err != nil || got.Key != tc.want {
			t.Fatalf("%s: %+v %v", tc.name, got, err)
		}
	}
	_, err := s.resolveTypeForWrite(ctx, drv, domain.KindEntity, "database")
	if err == nil || !strings.Contains(err.Error(), `"database" is not an accepted entity type`) || !strings.Contains(err.Error(), "accepted: ") {
		t.Fatalf("an undeclared type is refused with the accepted list: %v", err)
	}
	// a retired type does not resolve for assignment
	if _, err := s.DecideOntologyType(ctx, "entity:person", domain.DecisionRetire, 1, "test"); err == nil {
		t.Fatal("a seed root cannot be retired")
	}
}

func TestOntologyProposalsVotePromoteAndRefuse(t *testing.T) {
	s := newTestSystem(t)
	editor := ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"}
	r, err := runProps(s, "sess-a", editor)
	if err != nil || r["editor|entity"].Refusal != "" || r["editor|entity"].Usable.Key != "tool" {
		t.Fatalf("a first valid vote is a reference: %+v %v", r, err)
	}
	if ty := lookup(s, "entity:editor"); ty.Status != domain.TypeProposed || ty.Support != 1 || ty.Definition != "A text editor." || ty.ParentKey != "tool" {
		t.Fatalf("pending row: %+v", ty)
	}
	// a committed session cannot be applied twice (idempotent re-runs)
	if _, err := runProps(s, "sess-a", editor); err == nil {
		t.Fatal("a committed session must be refused on re-run")
	}
	if ty := lookup(s, "entity:editor"); ty.Support != 1 {
		t.Fatalf("a re-run must not add support: %+v", ty)
	}
	// a failed commit rolls everything back — the retry commits once (the
	// fault injection is the fake driver's; the real driver takes the
	// plain second session here and proves its rollback in apply_test)
	if fake, isFake := s.store.(*fakeDriver); isFake {
		fake.failAt = "marker"
		if _, err := runProps(s, "sess-r", editor); err == nil {
			t.Fatal("the injected marker failure must fail the batch")
		}
		if ty := lookup(s, "entity:editor"); ty.Support != 1 {
			t.Fatalf("a rolled-back batch must leave no vote: %+v", ty)
		}
	}
	if _, err := runProps(s, "sess-r", editor); err != nil {
		t.Fatalf("the retry commits: %v", err)
	}
	if ty := lookup(s, "entity:editor"); ty.Support != 2 {
		t.Fatalf("the retry is one vote: %+v", ty)
	}
	// a conflicting definition is recorded, does not count
	r, err = runProps(s, "sess-c", ProposedType{Kind: "entity", Name: "editor", Definition: "A person who edits.", Parent: "tool"})
	if o := r["editor|entity"]; err != nil || o.Refusal == "" || !strings.Contains(o.Refusal, "conflicts") || o.Usable.Key != "tool" {
		t.Fatalf("conflict: %+v %v", o, err)
	}
	if ty := lookup(s, "entity:editor"); ty.Support != 2 || ty.Status != domain.TypeProposed {
		t.Fatalf("a conflict must not count: %+v", ty)
	}
	_, props, _ := s.GetOntologyType(context.Background(), "entity:editor")
	if len(props) != 3 || props[2].Valid {
		t.Fatalf("the evidence: %+v", props)
	}
	// the third matching vote promotes; the crossing batch may assign
	r, err = runProps(s, "sess-d", editor)
	if o := r["editor|entity"]; err != nil || o.Refusal != "" || o.Usable.Key != "editor" {
		t.Fatalf("the crossing batch assigns: %+v %v", o, err)
	}
	if ty := lookup(s, "entity:editor"); ty.Status != domain.TypeAccepted || ty.Support != 3 || ty.Origin != domain.OriginProposal || ty.DecidedBy != "votes" {
		t.Fatalf("promoted: %+v", ty)
	}
	// now it resolves for assignment
	if got, err := s.resolveTypeForWrite(context.Background(), s.storeSnapshot(), domain.KindEntity, "editor"); err != nil || got.Key != "editor" {
		t.Fatalf("accepted editor resolves: %+v %v", got, err)
	}
}

func TestOntologyProposalValidation(t *testing.T) {
	s := newTestSystem(t)
	for _, tc := range []struct {
		name string
		p    ProposedType
		want string
	}{
		{"bad name", ProposedType{Kind: "entity", Name: "Data Base!", Definition: "x", Parent: "tool"}, "snake_case"},
		{"empty definition", ProposedType{Kind: "entity", Name: "db", Definition: "  ", Parent: "tool"}, "definition"},
		{"long definition", ProposedType{Kind: "entity", Name: "db", Definition: strings.Repeat("x", domain.TypeDefinitionMax+1), Parent: "tool"}, "definition"},
		{"unknown parent", ProposedType{Kind: "entity", Name: "db", Definition: "x", Parent: "software"}, "not an accepted"},
		{"bad kind", ProposedType{Kind: "thing", Name: "db", Definition: "x", Parent: "tool"}, "kind"},
		{"already accepted", ProposedType{Kind: "entity", Name: "org", Definition: "x", Parent: "concept"}, "already accepted"},
		{"too deep", ProposedType{Kind: "entity", Name: "leaf", Definition: "x", Parent: "level3"}, "deeper"},
	} {
		// build a three-deep chain under tool for the depth case
		if tc.name == "too deep" { // a three-deep accepted chain under tool
			for _, lvl := range []struct{ name, def, parent string }{{"level1", "l1", "tool"}, {"level2", "l2", "level1"}, {"level3", "l3", "level2"}} {
				applyProps(s, "s1", ProposedType{Kind: "entity", Name: lvl.name, Definition: lvl.def, Parent: lvl.parent})
				if _, err := s.DecideOntologyType(context.Background(), "entity:"+lvl.name, domain.DecisionAccept, 1, "test"); err != nil {
					t.Fatalf("accept %s: %v", lvl.name, err)
				}
			}
		}
		r := applyProps(s, "sess-x", tc.p)
		o := r[normalizeTypeName(tc.p.Name)+"|"+tc.p.Kind]
		if o.Refusal == "" || !strings.Contains(o.Refusal, tc.want) {
			t.Fatalf("%s: refusal %q must mention %q", tc.name, o.Refusal, tc.want)
		}
		if tc.name == "unknown parent" {
			// no verified accepted ancestor: the dependents are OMITTED (reported), never typed other
			if !o.Omit || o.Usable.ID != "" {
				t.Fatalf("%s: %+v", tc.name, o)
			}
		} else if tc.p.Kind == "entity" && (o.Usable.Key == "" || o.Omit) {
			t.Fatalf("%s: the dependents must have a usable type", tc.name)
		}
	}
	if _, _, found, _ := s.storeSnapshot().GetOntologyType(context.Background(), "entity:db"); found {
		t.Fatal("a refused proposal creates no type")
	}
}

func TestOntologyCapsAreVisible(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	drv := s.storeSnapshot()
	// fill the pending cap with distinct pending types
	for i := 0; i < domain.MaxPendingTypes; i++ {
		_ = drv.InsertProposedType(ctx, domain.OntologyType{ID: "entity:pend" + strings.Repeat("x", i+1), Kind: domain.KindEntity,
			Key: "pend" + strings.Repeat("x", i+1), Definition: "p", ParentKey: "tool"})
	}
	r := applyProps(s, "sess-a", ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"})
	if o := r["editor|entity"]; o.Refusal != ReasonPendingLimit || o.Usable.Key != "tool" {
		t.Fatalf("pending cap: %+v", o)
	}
	if _, _, err := s.GetOntologyType(ctx, "entity:editor"); err == nil {
		t.Fatal("no pending row beyond the cap")
	}
	// the accepted cap blocks promotion, keeps the vote: fill to exactly the cap
	for i := 0; i < domain.MaxPendingTypes; i++ {
		id := "entity:pend" + strings.Repeat("x", i+1)
		_ = drv.SetOntologyStatus(ctx, id, domain.TypeAccepted, domain.OriginUser, "test")
	}
	n, _ := drv.CountOntologyTypes(ctx, domain.TypeAccepted)
	for i := 0; n+i < domain.MaxAcceptedTypes; i++ {
		id := "entity:cap" + strings.Repeat("y", i+1)
		_ = drv.InsertProposedType(ctx, domain.OntologyType{ID: id, Kind: domain.KindEntity, Key: "cap" + strings.Repeat("y", i+1), Definition: "c", ParentKey: "tool"})
		_ = drv.SetOntologyStatus(ctx, id, domain.TypeAccepted, domain.OriginUser, "test")
	}
	if n, _ := drv.CountOntologyTypes(ctx, domain.TypeAccepted); n != domain.MaxAcceptedTypes {
		t.Fatalf("fill to the cap: %d", n)
	}
	applyProps(s, "sess-a", ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"})
	applyProps(s, "sess-b", ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"})
	r = applyProps(s, "sess-c", ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"})
	if o := r["editor|entity"]; len(o.Notes) != 1 || o.Notes[0] != ReasonAcceptedLimit || o.Usable.Key != "tool" {
		t.Fatalf("accepted cap: %+v", o)
	}
	if ty := lookup(s, "entity:editor"); ty.Status != domain.TypeProposed || ty.Support != 3 {
		t.Fatalf("the vote is kept, the type stays pending: %+v", ty)
	}
	// a manual accept at the cap is refused with the typed code
	_, err := s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, lookup(s, "entity:editor").Revision, "test")
	var rr *OntologyRefusal
	if !errors.As(err, &rr) || rr.Code != ReasonAcceptedLimit {
		t.Fatalf("manual accept at the cap: %v", err)
	}
	// retiring frees capacity: accept succeeds after one retirement
	if _, err := s.DecideOntologyType(ctx, "entity:capy", domain.DecisionRetire, lookup(s, "entity:capy").Revision, "test"); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if _, err := s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, lookup(s, "entity:editor").Revision, "test"); err != nil {
		t.Fatalf("accept after a retirement: %v", err)
	}
}

func TestOntologyDecisionsAreTyped(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	applyProps(s, "sess-a", ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"})
	_, err := s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, 99, "test")
	var rr *OntologyRefusal
	if !errors.As(err, &rr) || rr.Code != ReasonStaleRevision || rr.CurrentRevision != 1 {
		t.Fatalf("stale revision refusal: %v", err)
	}
	_, err = s.DecideOntologyType(ctx, "entity:tool", domain.DecisionRetire, 1, "test")
	rr = nil
	if !errors.As(err, &rr) || rr.Code != ReasonProtectedRoot {
		t.Fatalf("protected root: %v", err)
	}
	ty, err := s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, 1, "alice")
	if err != nil || ty.Status != domain.TypeAccepted || ty.Origin != domain.OriginUser || ty.DecidedBy != "alice" || ty.Revision != 2 || ty.DecidedAt == nil {
		t.Fatalf("accept: %+v %v", ty, err)
	}
	// a child makes retirement refused
	applyProps(s, "sess-a", ProposedType{Kind: "entity", Name: "modal_editor", Definition: "A modal editor.", Parent: "editor"})
	_, err = s.DecideOntologyType(ctx, "entity:editor", domain.DecisionRetire, 2, "test")
	rr = nil
	if !errors.As(err, &rr) || rr.Code != ReasonLiveChildren || !strings.Contains(rr.Message, "entity:modal_editor") {
		t.Fatalf("live children: %v", err)
	}
	_, _ = s.DecideOntologyType(ctx, "entity:modal_editor", domain.DecisionRetire, 1, "test")
	if ty, err := s.DecideOntologyType(ctx, "entity:editor", domain.DecisionRetire, 2, "test"); err != nil || ty.Status != domain.TypeRetired {
		t.Fatalf("retire after the child: %+v %v", ty, err)
	}
	if _, err := s.resolveTypeForWrite(ctx, s.storeSnapshot(), domain.KindEntity, "editor"); err == nil {
		t.Fatal("a retired type no longer resolves for assignment")
	}
	// it still reads back
	if ty := lookup(s, "entity:editor"); ty.Status != domain.TypeRetired {
		t.Fatalf("historical read: %+v", ty)
	}
	// the review loop the legacy definition promises: a retired name is
	// accepted again (with its revision), and resolves for assignment once more
	if ty, err := s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, 3, "alice"); err != nil || ty.Status != domain.TypeAccepted || ty.Revision != 4 {
		t.Fatalf("accept a retired name: %+v %v", ty, err)
	}
	if _, err := s.resolveTypeForWrite(ctx, s.storeSnapshot(), domain.KindEntity, "editor"); err != nil {
		t.Fatalf("the re-accepted name resolves for assignment: %v", err)
	}
	// an accepted name cannot be "accepted" again
	if _, err := s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, 4, "alice"); err == nil {
		t.Fatal("accepting an accepted type is refused")
	}
}

// G2b: re-acceptance keeps the hierarchy and the alias space — a child
// whose parent is retired is refused, and a legacy key that shadows a
// seed alias is refused; both name the blocker.
func TestReacceptanceKeepsTheHierarchy(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	applyProps(s, "sess-a", ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"})
	_, _ = s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, 1, "test")
	applyProps(s, "sess-b", ProposedType{Kind: "entity", Name: "modal_editor", Definition: "A modal editor.", Parent: "editor"})
	_, _ = s.DecideOntologyType(ctx, "entity:modal_editor", domain.DecisionAccept, 1, "test")
	_, _ = s.DecideOntologyType(ctx, "entity:modal_editor", domain.DecisionRetire, lookup(s, "entity:modal_editor").Revision, "test")
	_, _ = s.DecideOntologyType(ctx, "entity:editor", domain.DecisionRetire, lookup(s, "entity:editor").Revision, "test")
	// the child cannot come back while its parent is retired
	_, err := s.DecideOntologyType(ctx, "entity:modal_editor", domain.DecisionAccept, lookup(s, "entity:modal_editor").Revision, "test")
	var rr *OntologyRefusal
	if !errors.As(err, &rr) || rr.Code != ReasonAncestorNotAccepted || !strings.Contains(err.Error(), "ancestor entity:editor is not accepted") {
		t.Fatalf("a child of a retired parent is refused with the typed code: %v", err)
	}
	// the parent comes back first, then the child
	if _, err := s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, lookup(s, "entity:editor").Revision, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideOntologyType(ctx, "entity:modal_editor", domain.DecisionAccept, lookup(s, "entity:modal_editor").Revision, "test"); err != nil {
		t.Fatalf("with its parent accepted, the child returns: %v", err)
	}
	// a legacy row with a DISTINCT key whose canonical NAME is an accepted
	// type's name collides through the shared rule (the resolver matches names)
	// (the store sets Name = Key on insert — a distinct canonical name exists
	// only after a rename, slice 3; the fake carries one here for the rule)
	if f, ok := s.store.(*fakeDriver); ok {
		f.mu.Lock()
		o := f.ontologyLocked()
		o.types["entity:org_group"] = &domain.OntologyType{ID: "entity:org_group", Kind: domain.KindEntity, Key: "org_group", Name: "Organization", Definition: "x", ParentKey: "other", Status: domain.TypeRetired, Origin: domain.OriginLegacy, Revision: 1}
		f.mu.Unlock()
	} else if err := s.store.InsertProposedType(ctx, domain.OntologyType{ID: "entity:org_group", Kind: domain.KindEntity, Key: "org_group", Definition: "x", ParentKey: "other"}); err != nil {
		t.Fatal(err)
	} else if err := s.store.SetOntologyStatus(ctx, "entity:org_group", domain.TypeRetired, domain.OriginLegacy, ""); err != nil {
		t.Fatal(err)
	}
	rr = nil
	_, err = s.DecideOntologyType(ctx, "entity:org_group", domain.DecisionAccept, lookup(s, "entity:org_group").Revision, "test")
	if _, isFake := s.store.(*fakeDriver); isFake && (!errors.As(err, &rr) || rr.Code != ReasonNameCollision) {
		t.Fatalf("a canonical-name collision is refused with the typed code: %v", err)
	} else if !isFake && err != nil {
		t.Fatalf("on the real store Name = Key, so nothing collides: %v", err)
	}
	// a verbatim legacy key `org` would shadow the seed alias `org`
	// a legacy row as the migration writes it (retired, legacy) — through the interface, on either driver
	if err := s.store.InsertProposedType(ctx, domain.OntologyType{ID: "entity:org", Kind: domain.KindEntity, Key: "org", Definition: "A group.", ParentKey: "other"}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.SetOntologyStatus(ctx, "entity:org", domain.TypeRetired, domain.OriginLegacy, ""); err != nil {
		t.Fatal(err)
	}
	rr = nil
	if _, err := s.DecideOntologyType(ctx, "entity:org", domain.DecisionAccept, lookup(s, "entity:org").Revision, "test"); !errors.As(err, &rr) || rr.Code != ReasonNameCollision || !strings.Contains(err.Error(), "already the key, name or alias of accepted entity:organization") {
		t.Fatalf("an alias collision with a seed is refused with the typed code: %v", err)
	}
	// the collision check covers the KEY as the resolver sees it: a legacy row
	// whose key IS the seed alias (normalized) is refused the same way
	if err := s.store.InsertProposedType(ctx, domain.OntologyType{ID: "entity:ORG", Kind: domain.KindEntity, Key: "ORG", Definition: "x", ParentKey: "other"}); err != nil {
		t.Log("the store normalizes keys (ORG → org exists already): ", err)
	} else {
		_ = s.store.SetOntologyStatus(ctx, "entity:ORG", domain.TypeRetired, domain.OriginLegacy, "")
		rr = nil
		if _, err := s.DecideOntologyType(ctx, "entity:ORG", domain.DecisionAccept, 2, "test"); !errors.As(err, &rr) || rr.Code != ReasonNameCollision {
			t.Fatalf("a key colliding after normalization is refused: %v", err)
		}
	}
	if ty := lookup(s, "entity:org"); ty.Status != domain.TypeRetired {
		t.Fatalf("nothing changed: %+v", ty)
	}
}

func TestOntologyRefinementIsNarrow(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	drv := s.storeSnapshot()
	applyProps(s, "a", ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"})
	_, _ = s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, 1, "test")
	applyProps(s, "a", ProposedType{Kind: "entity", Name: "modal_editor", Definition: "A modal editor.", Parent: "editor"})
	_, _ = s.DecideOntologyType(ctx, "entity:modal_editor", domain.DecisionAccept, 1, "test")
	tool, _, _ := drv.ResolveOntologyType(ctx, domain.KindEntity, "tool")
	editor, _, _ := drv.ResolveOntologyType(ctx, domain.KindEntity, "editor")
	modal, _, _ := drv.ResolveOntologyType(ctx, domain.KindEntity, "modal_editor")
	if got := s.refine(ctx, drv, tool, editor); got.ID != "entity:editor" {
		t.Fatalf("an ancestor narrows to the named descendant: %+v", got)
	}
	if got := s.refine(ctx, drv, modal, editor); got.ID != "entity:modal_editor" {
		t.Fatalf("an ancestor named for a descendant never widens: %+v", got)
	}
	if got := s.refine(ctx, drv, editor, modal); got.ID != "entity:modal_editor" {
		t.Fatalf("tool → modal: %+v", got)
	}
	person, _, _ := drv.ResolveOntologyType(ctx, domain.KindEntity, "person")
	if got := s.refine(ctx, drv, editor, person); got.ID != "entity:editor" {
		t.Fatalf("an unrelated type never changes it: %+v", got)
	}
}

func TestOntologySnapshotAndList(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	applyProps(s, "a", ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"})
	snap, err := s.OntologySnapshot(ctx)
	// 35 accepted roots: 10 entity + 25 relation (knowledge-graph B5 grew both).
	if err != nil || len(snap.Accepted) != 35 || len(snap.Pending) != 1 || snap.Pending[0].Key != "editor" || snap.Pending[0].Parent != "tool" || snap.Pending[0].Support != 1 {
		t.Fatalf("snapshot: %+v %v", snap, err)
	}
	var org *SnapshotType
	for i := range snap.Accepted {
		if snap.Accepted[i].Key == "organization" {
			org = &snap.Accepted[i]
		}
	}
	if org == nil || len(org.Aliases) != 1 || org.Aliases[0] != "org" || org.Definition == "" {
		t.Fatalf("the seed with its alias and definition: %+v", org)
	}
	page, err := s.ListOntologyTypes(ctx, "entity", "proposed", 10, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Usage != 0 {
		t.Fatalf("list pending: %+v %v", page, err)
	}
	if _, err := s.ListOntologyTypes(ctx, "widgets", "", 10, ""); err == nil {
		t.Fatal("an unknown kind is refused")
	}
	var _ OntologyService = s
}

// The eighth tool and the typed search (knowledge-ontology D-O4, D-O10):
// knowledge_schema explains the registry read-only with one event per
// call; knowledge_find_entities filters by the precise type and its
// descendants and carries both altitudes on every result.
func TestSchemaToolAndTypedSearch(t *testing.T) {
	s, bus := newTestSystemWithBus(t)
	ctx := context.Background()
	editorProposal := ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"}
	for i, e := range []DistillationEntity{{Name: "Neovim", Type: "editor"}, {Name: "Git", Type: "tool"}, {Name: "Alice", Type: "person"}} {
		props := []ProposedType{}
		if e.Type == "editor" {
			props = append(props, editorProposal)
		}
		if _, err := s.ApplyDistillation(ctx, fmt.Sprintf("sess-%d", i), DistillationExtraction{Entities: []DistillationEntity{e}, ProposedTypes: props}, hostFor(fmt.Sprintf("sess-%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, lookup(s, "entity:editor").Revision, "test")
	out := mustDispatch(t, s, ToolSchema, `{"kind":"entity","status":"accepted"}`, agentHost())
	page := decodeTypesPage(t, out)
	if len(page.Items) != 11 { // the ten entity roots (B5) + editor (relation roots are filtered out)
		t.Fatalf("schema page: %d types", len(page.Items))
	}
	var shown *domain.OntologyType
	for i := range page.Items {
		if page.Items[i].Key == "editor" {
			shown = &page.Items[i]
		}
	}
	if shown == nil || shown.Definition != "A text editor." || shown.ParentKey != "tool" || shown.Usage != 0 { // nothing typed editor yet: Neovim carries the parent while editor was pending
		t.Fatalf("the schema explains the type: %+v", shown)
	}
	if n := countToolEvents(bus); n != 3 { // three batches so far; the schema tool's own event comes next
		t.Logf("events before the schema call: %d", n)
	}
	// the typed search: the root finds the subtypes; the precise type finds its descendants
	roots := decodeEntitiesPage(t, mustDispatch(t, s, ToolFindEntities, `{"prefix":"","type":"tool"}`, agentHost()))
	if len(roots.Items) != 2 { // Git (tool) + Neovim (editor)
		t.Fatalf("root filter: %+v", roots.Items)
	}
	for _, e := range roots.Items {
		if e.Name == "Neovim" && (e.Type != "tool" || e.OntologyType != "tool") { // still the parent: editor was pending when Neovim was created
			t.Fatalf("both altitudes on the result: %+v", e)
		}
	}
	if precise := decodeEntitiesPage(t, mustDispatch(t, s, ToolFindEntities, `{"prefix":"","ontology_type":"editor"}`, agentHost())); len(precise.Items) != 0 {
		t.Fatalf("nothing is typed editor yet: %+v", precise.Items)
	}
	// refine Neovim: it was created while editor was pending (tool) — a fresh mention after acceptance narrows it
	if _, err := s.ApplyDistillation(ctx, "sess-again", DistillationExtraction{Entities: []DistillationEntity{{Name: "Neovim", Type: "editor"}}, ProposedTypes: []ProposedType{editorProposal}}, hostFor("sess-again")); err != nil {
		t.Fatal(err)
	}
	precise := decodeEntitiesPage(t, mustDispatch(t, s, ToolFindEntities, `{"prefix":"","ontology_type":"editor"}`, agentHost()))
	if len(precise.Items) != 1 || precise.Items[0].Name != "Neovim" || precise.Items[0].OntologyType != "editor" {
		t.Fatalf("precise filter: %+v", precise.Items)
	}
	if _, err := s.Dispatch(ctx, ToolFindEntities, json.RawMessage(`{"ontology_type":"gizmo"}`), agentHost()); err == nil {
		t.Fatal("an undeclared precise filter is refused")
	}
	if ty := lookup(s, "entity:editor"); ty.Usage != 1 { // the refinement moved Neovim onto the accepted type
		t.Fatalf("usage after the refinement: %+v", ty)
	}
	// one event per batch (4) and per tool call (schema, three searches, the failed search)
	if n := countToolEvents(bus); n != 9 {
		t.Fatalf("one event per tool call and per batch: %d", n)
	}
}

func decodeTypesPage(t *testing.T, raw json.RawMessage) domain.OntologyTypePage {
	t.Helper()
	var p domain.OntologyTypePage
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("page: %v", err)
	}
	return p
}

// G2c P2: equal timestamps break ties by session id — a total order.
func TestProposalOrderIsTotal(t *testing.T) {
	if os.Getenv("ALAYA_DRIVER") == "ladybug" {
		t.Skip("equal stamps are injected in the fake's rows; the real driver's ORDER BY created_at, session_id is the same total order")
	}
	s := newTestSystem(t)
	ctx := context.Background()
	p := ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"}
	applyProps(s, "sess-b", p)
	applyProps(s, "sess-a", p)
	f := s.store.(*fakeDriver)
	f.mu.Lock()
	for _, pr := range f.ontologyLocked().proposals { // the same stamp for both
		pr.CreatedAt = time.Unix(0, 0).UTC()
	}
	f.mu.Unlock()
	_, props, _ := s.GetOntologyType(ctx, "entity:editor")
	if len(props) != 2 || !strings.HasPrefix(props[0].SessionID, "sess-a") || !strings.HasPrefix(props[1].SessionID, "sess-b") { // session ids carry a run suffix; the order is lexical on the whole id
		t.Fatalf("ordered by session id at an equal stamp: %+v", props)
	}
	// the comparator itself, pinned both ways (a two-row map can pass by chance)
	x := domain.TypeProposal{SessionID: "b", CreatedAt: time.Unix(0, 0).UTC()}
	y := domain.TypeProposal{SessionID: "a", CreatedAt: time.Unix(0, 0).UTC()}
	if !proposalLess(y, x) || proposalLess(x, y) {
		t.Fatal("an equal stamp orders by session id")
	}
	x.CreatedAt, y.CreatedAt = time.Unix(0, 0).UTC(), time.Unix(1, 0).UTC() // the earlier one now has the LARGER session id
	if !proposalLess(x, y) || proposalLess(y, x) {
		t.Fatal("an earlier stamp orders first, whatever the session ids")
	}
}

// G2c P1-5: a typed upsert by the row's ID, or by an alias, bumps THAT row
// — the stored id comes back and no duplicate is created (the driver looks
// the resolved reference up first).
func TestTypedUpsertByIDOrAliasBumpsTheRow(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if _, err := s.UpsertEntity(ctx, domain.EntityUpsert{Name: "PostgreSQL", Type: "tool", Aliases: []string{"postgres"}}); err != nil {
		t.Fatal(err)
	}
	pg, _, _ := s.store.ResolveEntity(ctx, "postgres", nil)
	if pg.ID == "" {
		t.Fatal("the alias resolves")
	}
	for _, ref := range []string{pg.ID, "postgres", "POSTGRESQL"} {
		e, err := s.UpsertEntity(ctx, domain.EntityUpsert{Name: ref, Type: "tool"})
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		if e.ID != pg.ID || e.MentionCount < 2 {
			t.Fatalf("%s: the same row is bumped: %+v", ref, e)
		}
	}
	page, err := s.store.SearchEntities(ctx, domain.EntitySearchRequest{Prefix: "post", Limit: 10})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("no duplicate under the id or alias spelling: %v %+v", err, page.Items)
	}
	if page, err := s.store.SearchEntities(ctx, domain.EntitySearchRequest{Prefix: pg.ID, Limit: 10}); err != nil || len(page.Items) != 0 {
		t.Fatalf("the id is not a name: %v %+v", err, page.Items)
	}
}
