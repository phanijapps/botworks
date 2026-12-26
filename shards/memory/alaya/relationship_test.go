package alaya

// The relationship rules proven at the service and driver level
// (distill-relations D-R2–D-R6): the ledger's identity (a replay never
// inflates; same-batch citations fold), the write gate, Connect's one
// transaction, the declaration resolver's ambiguity refusal, and the
// retired verb's verdict. The fake driver in the budgeted suite; the
// transactional cases re-run on the real driver under ALAYA_DRIVER.

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

func relBatch(from, to, typ, session string, basis string, recs ...string) domain.DistillationBatch {
	return domain.DistillationBatch{Session: session,
		Relationships: []domain.Relationship{{From: from, To: to, Type: typ, Confidence: domain.BasisConfidence(basis), Provenance: domain.ProvenanceFor(domain.SourceDistiller, session)}},
		Contributions: []domain.RelationshipContribution{{Provenance: domain.ProvenanceFor(domain.SourceDistiller, session), Basis: basis, RecordIDs: recs, AssertedFrom: from, AssertedTo: to}},
	}
}

// A batch applied twice at the DRIVER level (the marker reset to a failed
// attempt between — the only way data survives without its success
// marker): the edge keeps ONE unit and its confidence converged once.
func TestLedgerReplayNeverInflates(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "pnpm", Type: "tool"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme uses pnpm", Entities: []string{"pnpm"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	acme, _, _ := s.store.ResolveEntity(ctx, "acme", nil)
	pnpm, _, _ := s.store.ResolveEntity(ctx, "pnpm", nil)
	drv := s.storeSnapshot()
	b := relBatch(acme.ID, pnpm.ID, "uses", "sess-r", domain.BasisStated)
	if _, err := drv.ApplyDistillation(ctx, b); err != nil {
		t.Fatal(err)
	}
	edges := edgesOf(t, s, ctx)
	units := unitsOf(t, s, ctx, edges[0].ID)
	if len(edges) != 1 || len(units) != 1 {
		t.Fatalf("one edge, one unit: %+v %d", edges, len(units))
	}
	before := edges[0]
	if err := drv.MarkDistilled(ctx, "sess-r", 1, false); err != nil { // a failed-attempt marker: retryable
		t.Fatal(err)
	}
	if _, err := drv.ApplyDistillation(ctx, b); err != nil {
		t.Fatalf("the replay applies (the marker is retryable): %v", err)
	}
	edges = edgesOf(t, s, ctx)
	units = unitsOf(t, s, ctx, edges[0].ID)
	if len(edges) != 1 || len(units) != 1 || edges[0].Confidence != before.Confidence || edges[0].Support != 1 {
		t.Fatalf("the replay wrote nothing and converged nothing: edges %d units %d confidence %f (was %f) support %d", len(edges), len(units), edges[0].Confidence, before.Confidence, edges[0].Support)
	}
	// a DIFFERENT session with the same evidence is a second unit and converges once
	b2 := relBatch(acme.ID, pnpm.ID, "uses", "sess-r2", domain.BasisStated)
	if _, err := drv.ApplyDistillation(ctx, b2); err != nil {
		t.Fatal(err)
	}
	edges = edgesOf(t, s, ctx)
	units = unitsOf(t, s, ctx, edges[0].ID)
	if len(units) != 2 || edges[0].Support != 2 || edges[0].Confidence <= before.Confidence {
		t.Fatalf("a distinct session converges once: units %d support %d confidence %f (was %f)", len(units), edges[0].Support, edges[0].Confidence, before.Confidence)
	}
}

// One session asserting the same edge twice with different bases and
// records: ONE unit, the strongest basis, the union of the record ids.
func TestSameBatchCitationsFoldIntoOneUnit(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	x := DistillationExtraction{Entities: []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "pnpm", Type: "tool"}},
		Observations: []domain.Observation{
			{Kind: domain.MemoryKindFact, Content: "Acme uses pnpm", Entities: []string{"pnpm"}},
			{Kind: domain.MemoryKindObservation, Content: "Acme's builds depend on pnpm", Entities: []string{"pnpm"}},
		},
		Relationships: []DistillationRelationship{
			{From: "Acme", To: "pnpm", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated},
			{From: "Acme", To: "pnpm", Type: "uses", EvidenceSlots: []int{1}, Basis: domain.BasisImplied},
		}}
	if _, err := s.ApplyDistillation(ctx, "sess-f", x, hostFor("sess-f")); err != nil {
		t.Fatal(err)
	}
	edges := edgesOf(t, s, ctx)
	if len(edges) != 1 {
		t.Fatalf("one edge: %+v", edges)
	}
	units := unitsOf(t, s, ctx, edges[0].ID)
	if len(units) != 1 || units[0].Basis != domain.BasisStated || len(units[0].RecordIDs) != 2 || edges[0].Basis[domain.BasisStated] != 1 {
		t.Fatalf("one unit, the strongest basis, both records: %+v / %+v", units, edges[0].Basis)
	}
}

// The write gate: an unaccepted verb is refused with the accepted list; an
// unresolved id is a dangling error (never a new entity named by an id); a
// later failure orphans the endpoint an earlier step created.
func TestConnectGate(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	_, err := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Acme", Type: "hangs_out_with"}, agentCtx("e1"))
	var ae *domain.AlayaError
	if !errors.As(err, &ae) || ae.Code != domain.ErrInvalidInput || !strings.Contains(err.Error(), "accepted: ") || !strings.Contains(err.Error(), "uses") {
		t.Fatalf("an unaccepted verb is refused with the accepted list: %v", err)
	}
	if _, found := entityByRefOK(t, s, ctx, "alice"); found {
		t.Fatal("a refusal creates no endpoint")
	}
	_, err = s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "ent_missing", Type: "uses"}, agentCtx("e1"))
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("a dangling id is an error: %v", err)
	}
	if _, found := entityByRefOK(t, s, ctx, "ent_missing"); found {
		t.Fatal("an id is never created as a name")
	}
	if _, found := entityByRefOK(t, s, ctx, "alice"); found {
		t.Fatal("the later failure orphans the endpoint the earlier step created (one transaction)")
	}
	// a name miss creates both endpoints (reported); a repeat within the execution is the same unit
	res, err := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Acme", Type: "works_on"}, agentCtx("e1"))
	if err != nil || len(res.CreatedEndpoints) != 2 || res.Confidence != domain.BasisConfidence(domain.BasisAgentAssertion) {
		t.Fatalf("a name miss creates, reported: %+v %v", res, err)
	}
	res2, err := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Acme", Type: "works_on"}, agentCtx("e1"))
	if err != nil || res2.ID != res.ID || res2.Confidence != res.Confidence || len(res2.CreatedEndpoints) != 0 {
		t.Fatalf("a repeat within one execution is the same unit: %+v %v", res2, err)
	}
	res3, err := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Acme", Type: "works_on"}, agentCtx("e2"))
	if err != nil || res3.Confidence <= res.Confidence {
		t.Fatalf("a later execution converges once: %+v %v", res3, err)
	}
	// the unit and the summary read back
	d, err := s.BrowseRelationship(ctx, res.ID, 20)
	if err != nil || len(d.Contributions) != 2 || d.Relationship.Basis[domain.BasisAgentAssertion] != 2 || d.Relationship.TypeStatus != domain.TypeStatusAccepted || d.TypeDefinition == "" {
		t.Fatalf("the detail: %+v %v", d, err)
	}
	// two calls WITHOUT an execution on the existing edge: two units, the confidence unchanged
	noExec := domain.AlayaHostContext{Source: domain.SourceAgent, SessionID: "s-agent", AgentID: "root"}
	a, _ := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Acme", Type: "works_on"}, noExec)
	b, _ := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Acme", Type: "works_on"}, noExec)
	units := unitsOf(t, s, ctx, a.ID)
	if a.Confidence != res3.Confidence || b.Confidence != res3.Confidence || len(units) != 4 {
		t.Fatalf("a call without an execution appends a unit and never converges: units %d conf %f %f (was %f)", len(units), a.Confidence, b.Confidence, res3.Confidence)
	}
	// the supplied confidence argument is ignored (host policy by basis)
	res4, err := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Bob", Type: "knows_not", Confidence: f64p(0.99)}, agentCtx("e3"))
	_ = res4
	if err == nil {
		t.Fatal("an unaccepted verb is refused whatever the confidence")
	}
	res5, err := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Bob", Type: "related_to", Confidence: f64p(0.99)}, agentCtx("e3"))
	if err != nil || res5.Confidence != domain.BasisConfidence(domain.BasisAgentAssertion) {
		t.Fatalf("the confidence argument is ignored: %+v %v", res5, err)
	}
}

// A REFUSED or CONFLICTING relation proposal never authorizes its verb: the
// edge is not written under the accepted fallback the refusal carries; the
// verb goes to the correction (G2 P1-2).
func TestRefusedProposalNeverAuthorizesAVerb(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	p := ProposedType{Kind: "relation", Name: "hangs_out_with", Definition: "X hangs out with Y.", Parent: "related_to"}
	ballot := func(session string, def string) DistillationExtraction {
		return DistillationExtraction{ProposedTypes: []ProposedType{{Kind: "relation", Name: "hangs_out_with", Definition: def, Parent: "related_to"}},
			Entities:      []DistillationEntity{{Name: "A", Type: "tool"}, {Name: "B", Type: "tool"}},
			Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "A hangs out with B"}},
			Relationships: []DistillationRelationship{{From: "A", To: "B", Type: "hangs_out_with", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}
	}
	if _, err := s.ApplyDistillation(ctx, "s1", ballot("s1", p.Definition), hostFor("s1")); err != nil {
		t.Fatal(err)
	}
	// a conflicting definition: the vote is refused; its verb is NOT usable this time
	_, err := s.ApplyDistillation(ctx, "s2", ballot("s2", "A different meaning entirely."), hostFor("s2"))
	var ud *domain.UndeclaredTypes
	if !errors.As(err, &ud) || !containsStr(ud.Relations, "hangs_out_with") {
		t.Fatalf("a conflicting proposal's verb goes to the correction, never under the fallback: %v", err)
	}
	if edges := edgesOf(t, s, ctx); len(edges) != 1 {
		t.Fatalf("no second edge: %+v", edges)
	}
}

// The agent's event carries the edge AND the endpoints the call created;
// a failed call carries none (G2 P1-5).
func TestConnectEventCarriesCommittedIDs(t *testing.T) {
	s, bus := newTestSystemWithBus(t)
	ctx := context.Background()
	n := countToolEvents(bus)
	var res ConnectResult
	if err := json.Unmarshal(mustDispatch(t, s, ToolConnect, `{"from":"Alice","to":"Acme","type":"works_on"}`, agentCtx("e1")), &res); err != nil {
		t.Fatal(err)
	}
	if countToolEvents(bus) != n+1 {
		t.Fatalf("one event per call: %d", countToolEvents(bus)-n)
	}
	ev := lastToolEvent(bus).AlayaToolInvoked
	want := append([]string{res.ID}, idsOf(res.CreatedEndpoints)...)
	sort.Strings(want)
	got := append([]string(nil), ev.AffectedIDs...)
	sort.Strings(got)
	if ev.Outcome != "success" || ev.Provenance.Source != domain.SourceAgent || strings.Join(got, ",") != strings.Join(want, ",") || len(want) != 3 {
		t.Fatalf("the agent's event carries the edge and both created endpoints: %v vs %v", got, want)
	}
	n = countToolEvents(bus)
	_, err := s.Dispatch(ctx, ToolConnect, json.RawMessage(`{"from":"Alice","to":"ent_missing","type":"uses"}`), agentCtx("e2"))
	if err == nil || countToolEvents(bus) != n+1 {
		t.Fatalf("a failed call emits one error event: %v %d", err, countToolEvents(bus)-n)
	}
	if ev := lastToolEvent(bus).AlayaToolInvoked; ev.Outcome != "error" || len(ev.AffectedIDs) != 0 {
		t.Fatalf("a failed call reports no committed ids: %+v", ev)
	}
}

func idsOf(ents []domain.Entity) []string {
	out := make([]string, 0, len(ents))
	for _, e := range ents {
		out = append(out, e.ID)
	}
	return out
}

// The declaration resolver: an existing entity whose alias equals another
// declaration's name IS that entity — the declaration resolves to it (B1 v2;
// v1 refused the batch, a dead-letter loop on live data); an
// existing-but-undeclared endpoint is skipped and reported; an omitted
// entity by id is not an endpoint.
func TestDeclarationResolver(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	// "Gizmo" exists with the alias "widget"; "Widget" is also declared as a new entity
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "Gizmo", Type: "tool", Aliases: []string{"widget"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	out, err := s.ApplyDistillation(ctx, "sess-amb", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "Widget", Type: "tool"}, {Name: "Alice", Type: "person"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice uses Widget"}},
		Relationships: []DistillationRelationship{{From: "Alice", To: "Widget", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}, hostFor("sess-amb"))
	if err != nil {
		t.Fatalf("a declared name that is one stored row's alias resolves to it: %v", err)
	}
	if !hasLine(out.Proposals, `a stored alias of "Gizmo" — resolved to it`) || len(out.Relationships) != 1 {
		t.Fatalf("the resolution is reported and the edge lands on the owner: %v %+v", out.Proposals, out.Relationships)
	}
	if e, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "widget", []string{domain.ScopeOperator}); !ok || e.Name != "Gizmo" {
		t.Fatalf("widget still names Gizmo — no second row is born: %+v", e)
	}
	// two NEW declarations sharing an alias refuse the batch (G2 P1-3)
	_, err = s.ApplyDistillation(ctx, "sess-shared", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "Alpha", Type: "tool", Aliases: []string{"shared"}}, {Name: "Beta", Type: "tool", Aliases: []string{"shared"}}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alpha and Beta exist"}},
		Relationships: []DistillationRelationship{{From: "Alpha", To: "Beta", Type: "related_to", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}, hostFor("sess-shared"))
	if err == nil || !strings.Contains(err.Error(), "declared by both") {
		t.Fatalf("a shared new alias refuses the batch: %v", err)
	}
	// an existing but undeclared endpoint BINDS to the known entity and says so (B8 — door 4 used to
	// drop it and leave the entity isolated); the citation names the other endpoint, so it is evidence
	gizmo := entityByName(t, s, ctx, "gizmo")
	out, err = s.ApplyDistillation(ctx, "sess-und", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "Alice", Type: "person"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice uses tools"}},
		Relationships: []DistillationRelationship{{From: "Alice", To: gizmo.ID, Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}, hostFor("sess-und"))
	if err != nil || len(out.Relationships) != 1 || !hasLine(out.Proposals, "endpoint resolved to a known entity") {
		t.Fatalf("an existing-but-undeclared endpoint (by id) binds and is reported: %v %+v", err, out.Proposals)
	}
	// a declaration BY ID: the batch bumps that row (never re-resolves the id as a
	// new name — G2 P1-3) and the edge links it
	alice := entityByName(t, s, ctx, "alice")
	x := DistillationExtraction{Entities: []DistillationEntity{{Name: gizmo.ID, Type: "tool"}, {Name: alice.ID, Type: "person"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice uses the gizmo"}},
		Relationships: []DistillationRelationship{{From: alice.ID, To: gizmo.ID, Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}
	if _, err := s.ApplyDistillation(ctx, "sess-byid", x, hostFor("sess-byid")); err != nil {
		t.Fatalf("a declaration by id: %v", err)
	}
	if edges := edgesOf(t, s, ctx); len(edges) != 1 || edges[0].From != alice.ID || edges[0].To != gizmo.ID {
		t.Fatalf("the edge links the declared rows by id: %+v", edges)
	}
	if entities, _ := s.FindEntities(ctx, domain.EntitySearchRequest{Limit: 100}); len(entities.Items) != 2 {
		t.Fatalf("no entity was created from an id declaration: %d", len(entities.Items))
	}
}

// A retired relation type is refused by name and never falls back; it
// reaches the kinded correction with the accepted relation types.
func TestRetiredVerbNeverFallsBack(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	applyProps(s, "sess-p", ProposedType{Kind: "relation", Name: "hangs_out_with", Definition: "X hangs out with Y.", Parent: "related_to"})
	if _, err := s.DecideOntologyType(ctx, "relation:hangs_out_with", domain.DecisionAccept, 1, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideOntologyType(ctx, "relation:hangs_out_with", domain.DecisionRetire, lookup(s, "relation:hangs_out_with").Revision, "test"); err != nil {
		t.Fatal(err)
	}
	_, err := s.ApplyDistillation(ctx, "sess-ret", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "A", Type: "tool"}, {Name: "B", Type: "tool"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "A hangs out with B"}},
		Relationships: []DistillationRelationship{{From: "A", To: "B", Type: "hangs_out_with", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}, hostFor("sess-ret"))
	var ud *domain.UndeclaredTypes
	if !errors.As(err, &ud) || len(ud.Retired) != 1 || ud.Retired[0] != "hangs_out_with" || len(ud.Relations) != 0 || !containsStr(ud.AcceptedRelations, "related_to") {
		t.Fatalf("a retired verb reaches the kinded correction as RETIRED (not undeclared) with the accepted relation types: %v", err)
	}
	if edges := edgesOf(t, s, ctx); len(edges) != 0 {
		t.Fatalf("nothing is written under a parent: %+v", edges)
	}
}

// The crossing batch uses the relation type it promotes; the third
// DISTINCT session promotes; a same-session retry never voted twice.
func TestRelationPromotionCrossing(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	p := ProposedType{Kind: "relation", Name: "hangs_out_with", Definition: "X hangs out with Y.", Parent: "related_to"}
	ballot := func(session string) DistillationExtraction {
		return DistillationExtraction{ProposedTypes: []ProposedType{p},
			Entities:      []DistillationEntity{{Name: "A", Type: "tool"}, {Name: "B", Type: "tool"}},
			Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "A hangs out with B"}},
			Relationships: []DistillationRelationship{{From: "A", To: "B", Type: "hangs_out_with", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}
	}
	for _, session := range []string{"s1", "s2"} { // through the real commit: a retry of s1 is the same session (its marker refuses a second run — never a second vote)
		if _, err := s.ApplyDistillation(ctx, session, ballot(session), hostFor(session)); err != nil {
			t.Fatal(err)
		}
	}
	ty, props := lookup2(s, ctx, "relation:hangs_out_with")
	if ty.Status != domain.TypeProposed || len(props) != 2 {
		t.Fatalf("two distinct votes: %+v %d", ty, len(props))
	}
	// the third session's extraction types relationships with the type it promotes
	x := DistillationExtraction{ProposedTypes: []ProposedType{p},
		Entities:      []DistillationEntity{{Name: "A", Type: "tool"}, {Name: "B", Type: "tool"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "A hangs out with B"}},
		Relationships: []DistillationRelationship{{From: "A", To: "B", Type: "hangs_out_with", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}
	if _, err := s.ApplyDistillation(ctx, "s3", x, hostFor("s3")); err != nil {
		t.Fatal(err)
	}
	ty, _ = lookup2(s, ctx, "relation:hangs_out_with")
	if ty.Status != domain.TypeAccepted || ty.Support != 3 {
		t.Fatalf("promoted on the third distinct vote: %+v", ty)
	}
	// pending occurrences are never relabelled: s1/s2's edge stays related_to;
	// the crossing batch writes under the promoted key itself
	edges := edgesOf(t, s, ctx)
	if len(edges) != 2 {
		t.Fatalf("two stored edges: %+v", edges)
	}
	var pending, promoted *domain.Relationship
	for i := range edges {
		switch edges[i].Type {
		case "related_to":
			pending = &edges[i]
		case "hangs_out_with":
			promoted = &edges[i]
		}
	}
	if pending == nil || pending.Support != 2 || promoted == nil || promoted.Support != 1 || promoted.TypeStatus != domain.TypeStatusAccepted {
		t.Fatalf("the crossing batch writes under the promoted key: %+v", edges)
	}
	if units := unitsOf(t, s, ctx, pending.ID); len(units) != 2 || units[0].RequestedType != "hangs_out_with" {
		t.Fatalf("the pending edge's units record the requested type: %+v", units)
	}
}

func lookup2(s *System, ctx context.Context, id string) (domain.OntologyType, []domain.TypeProposal) {
	ty, props, _ := s.GetOntologyType(ctx, id)
	return ty, props
}

func agentCtx(exec string) domain.AlayaHostContext {
	return domain.AlayaHostContext{Source: domain.SourceAgent, SessionID: "s-agent", ExecutionID: exec, AgentID: "root"}
}

func f64p(v float64) *float64 { return &v }

// A citation of a SUPERSEDED record is not support: the observation that
// reproduces a revised record's content is ignored_superseded, the edge
// is skipped as unsupported (D-R4).
func TestSupersededCitationIsUnusable(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	old, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme uses npm", Entities: []string{"Acme"}}}, hostFor("s0"))
	if err != nil || len(old) != 1 {
		t.Fatalf("remember: %v %+v", err, old)
	}
	if _, err := s.Revise(ctx, domain.ReviseRequest{Supersedes: old[0].Record.ID, Content: "Acme uses pnpm"}, hostFor("s0")); err != nil {
		t.Fatal(err)
	}
	x := DistillationExtraction{Entities: []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "npm", Type: "tool"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme uses npm"}},
		Relationships: []DistillationRelationship{{From: "Acme", To: "npm", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}
	out, err := s.ApplyDistillation(ctx, "s1", x, hostFor("s1"))
	if err != nil || len(out.Relationships) != 0 || !hasLine(out.Proposals, "unsupported") {
		t.Fatalf("a superseded citation is not support: %v %+v %v", err, out.Relationships, out.Proposals)
	}
}

// The resolver collapses whitespace; the store only trims and lowercases.
// A declaration written `x  y` with the alias `x y` must probe EVERY raw
// spelling against the store, so a second stored row claiming `x y` is
// seen and the batch refuses (G2b P1-5 — the old index probed only the
// first spelling and let the batch through).
func TestDeclarationResolverProbesEverySpelling(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	// the ambiguity is seeded through the store (the distiller's own gate
	// refuses to CREATE it): "X Y" canonical, "Zed" aliasing "x y"
	drv := s.storeSnapshot()
	now := time.Now().UTC()
	for _, e := range []struct {
		name    string
		aliases []string
	}{{"X Y", nil}, {"Zed", []string{"x y"}}} {
		if _, err := drv.UpsertEntityByName(ctx, e.name, domain.EntityTool, domain.EntityTool, e.aliases, nil, now); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.ApplyDistillation(ctx, "sess-space", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "x  y", Type: "tool", Aliases: []string{"x y"}}, {Name: "Alice", Type: "person"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice uses x y"}},
		Relationships: []DistillationRelationship{{From: "Alice", To: "x  y", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}, hostFor("sess-space"))
	// Re-adjudicated under knowledge-graph B1 v1: a declared alias that equals the
	// declaration's own name is redundant and stripped; the endpoint then resolves by
	// NAME first — deterministically to "X Y" — and the edge lands. The stored ambiguity
	// (seeded here directly) is an operator's merge concern; a batch can no longer
	// CREATE one (TestAliasCollisionRefusedAndReported), and no batch dies on a merge hint.
	if err != nil {
		t.Fatalf("a merge hint never fails the batch: %v", err)
	}
	xy, ok, _ := drv.ResolveEntity(ctx, "x y", nil)
	if !ok || xy.Name != "X Y" {
		t.Fatalf("x y resolves by name first: %+v", xy)
	}
	edges := edgesOf(t, s, ctx)
	if len(edges) != 1 || edges[0].To != xy.ID {
		t.Fatalf("the edge lands on the by-name match: %+v", edges)
	}
}

// A unit without a session (a sessionless agent call) is corroboration but
// NOT a session: the support count excludes the empty session id while the
// basis counts and the timestamps include the unit (G2b P1-4 — the real
// driver bound "" as a string and counted it).
func TestSessionlessUnitsAreNotSessions(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	first, err := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Acme", Type: "works_on"}, agentCtx("e1"))
	if err != nil {
		t.Fatal(err)
	}
	sessionless := domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"}
	for i := 0; i < 2; i++ {
		if _, err := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Acme", Type: "works_on"}, sessionless); err != nil {
			t.Fatal(err)
		}
	}
	d, err := s.BrowseRelationship(ctx, first.ID, 20)
	if err != nil || len(d.Contributions) != 3 || d.Relationship.Support != 1 || d.Relationship.Basis[domain.BasisAgentAssertion] != 3 {
		t.Fatalf("two sessionless units are corroboration, not sessions: %+v %v", d, err)
	}
	if _, err := s.ConnectReporting(ctx, domain.ConnectRequest{From: "Alice", To: "Acme", Type: "works_on"}, domain.AlayaHostContext{Source: domain.SourceAgent, SessionID: "s-agent-2", ExecutionID: "e9"}); err != nil {
		t.Fatal(err)
	}
	d, err = s.BrowseRelationship(ctx, first.ID, 20)
	if err != nil || d.Relationship.Support != 2 || len(d.Contributions) != 4 {
		t.Fatalf("a second named session counts once more: %+v %v", d, err)
	}
}
