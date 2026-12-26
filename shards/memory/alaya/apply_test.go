package alaya

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"zbot/zh/domain"
)

// The distiller's single transaction through the real path (knowledge-
// ontology D-O5, D-O9): a batch commits whole, an undeclared type
// writes nothing, a failure at any step rolls everything back, a re-run
// is refused, and exactly one event is emitted per batch.

func extractionFixture() DistillationExtraction {
	return DistillationExtraction{
		ProposedTypes: []ProposedType{{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"}},
		Entities: []DistillationEntity{
			{Name: "Neovim", Type: "editor", Aliases: []string{"nvim"}},
			{Name: "Acme", Type: "org"},
			{Name: "Alice", Type: "person"},
		},
		Observations: []domain.Observation{
			{Kind: domain.MemoryKindFact, Content: "Alice uses Neovim at Acme", Confidence: f64(0.9), Entities: []string{"Neovim", "Acme"}},
			{Kind: domain.MemoryKindPreference, Content: "Prefers modal editing", Confidence: f64(0.8)},
		},
		Relationships: []DistillationRelationship{{From: "Alice", To: "Neovim", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}, {From: "Alice", To: "Acme", Type: "member_of", EvidenceSlots: []int{0}, Basis: domain.BasisStated}},
	}
}

func f64(v float64) *float64 { return &v }

// fakeBus records every published event.
type fakeBus struct {
	mu     sync.Mutex
	events []domain.TimelineEvent
}

func (b *fakeBus) Publish(ctx context.Context, ev domain.TimelineEvent) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, ev)
	return nil
}
func (b *fakeBus) Subscribe(ctx context.Context, sessionID string) domain.Subscription {
	return &fakeSub{}
}

// fakeSub is an empty subscription (these tests never subscribe).
type fakeSub struct{}

func (f *fakeSub) Events() <-chan domain.TimelineEvent { return make(chan domain.TimelineEvent) }
func (f *fakeSub) OverflowCount() int64                { return 0 }

// newTestSystemWithBus is newTestSystem with a recording bus; the fault
// injections need the fake driver, so the ladybug run skips those tests.
func newTestSystemWithBus(t *testing.T) (*System, *fakeBus) {
	t.Helper()
	bus := &fakeBus{}
	if os.Getenv("ALAYA_DRIVER") == "ladybug" {
		sys, cleanup, err := openForTest(bus)
		if err != nil {
			t.Fatalf("ladybug driver: %v", err)
		}
		t.Cleanup(cleanup)
		return sys, bus
	}
	return &System{store: newFakeDriver(), bus: bus}, bus
}

func TestApplyDistillationCommitsWhole(t *testing.T) {
	s, bus := newTestSystemWithBus(t)
	ctx := context.Background()
	// an existing entity typed tool that the batch narrows to editor's parent (editor is pending → tool)
	if _, err := s.UpsertEntity(ctx, domain.EntityUpsert{Name: "Acme", Type: "organization"}); err != nil {
		t.Fatal(err)
	}
	out, err := s.ApplyDistillation(ctx, "sess-1", extractionFixture(), hostFor("sess-1"))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(out.Entities) != 3 || len(out.Relationships) != 2 || len(out.Results) != 2 || out.Votes != 1 {
		t.Fatalf("outcome: ents %d rels %d results %d votes %d proposals %v", len(out.Entities), len(out.Relationships), len(out.Results), out.Votes, out.Proposals)
	}
	neovim, found, _ := s.storeSnapshot().ResolveEntity(ctx, "nvim", nil)
	if !found || neovim.Type != "tool" || neovim.OntologyType != "tool" { // editor is pending: the reference carries its parent
		t.Fatalf("Neovim: %+v", neovim)
	}
	acme, _, _ := s.storeSnapshot().ResolveEntity(ctx, "acme", nil)
	if acme.OntologyType != "organization" || acme.MentionCount != 2 {
		t.Fatalf("Acme bumped, type kept: %+v", acme)
	}
	// the observation mentions the NEW entity through the overlay
	var rec domain.MemoryRecord
	page, _ := s.storeSnapshot().ListRecords(ctx, domain.HistoryRequest{Subject: "user", ActiveOnly: true, Limit: 10})
	for _, r := range page.Items {
		if strings.Contains(r.Content, "Alice uses") {
			rec = r
		}
	}
	if len(rec.Entities) != 2 {
		t.Fatalf("the record's entities: %+v", rec)
	}
	// the marker is inside the transaction
	markers, _ := s.storeSnapshot().DistillationMarkers(ctx)
	if m, ok := markers["sess-1"]; !ok || m.Attempts != 0 || m.DeadLetter {
		t.Fatalf("marker: %+v", markers)
	}
	// a re-run is refused and writes nothing
	if _, err := s.ApplyDistillation(ctx, "sess-1", extractionFixture(), hostFor("sess-1")); err == nil || !strings.Contains(err.Error(), "already distilled") {
		t.Fatalf("re-run: %v", err)
	}
	// exactly two events: one per batch (the second an error)
	if n := countToolEvents(bus); n != 2 {
		t.Fatalf("events: %d (want one per batch)", n)
	}
}

func TestApplyDistillationUndeclaredWritesNothing(t *testing.T) {
	s, bus := newTestSystemWithBus(t)
	ctx := context.Background()
	x := extractionFixture()
	x.Entities = append(x.Entities, DistillationEntity{Name: "Thing", Type: "gizmo"})
	_, err := s.ApplyDistillation(ctx, "sess-2", x, hostFor("sess-2"))
	var ud *domain.UndeclaredTypes
	if !errors.As(err, &ud) || len(ud.Names) != 1 || ud.Names[0] != "gizmo" || !containsStr(ud.Accepted, "tool") {
		t.Fatalf("the refusal names the labels and the choices: %v", err)
	}
	// nothing: no votes (the editor proposal was valid, but the batch is one), no entities, no marker
	if ty, _, found, _ := s.storeSnapshot().GetOntologyType(ctx, "entity:editor"); found {
		t.Fatalf("no vote may persist: %+v", ty)
	}
	if _, found, _ := s.storeSnapshot().ResolveEntity(ctx, "neovim", nil); found {
		t.Fatal("no entity may persist")
	}
	if markers, _ := s.storeSnapshot().DistillationMarkers(ctx); len(markers) != 0 {
		t.Fatalf("no marker may persist: %+v", markers)
	}
	if n := countToolEvents(bus); n != 1 {
		t.Fatalf("events: %d (want the one error outcome)", n)
	}
}

func TestApplyDistillationRollsBackAtEveryStep(t *testing.T) {
	if os.Getenv("ALAYA_DRIVER") == "ladybug" {
		t.Skip("fault injections run on the fake driver only (the real driver's rollback is the next test)")
	}
	for _, step := range []string{"votes", "entities", "observations", "relationships", "marker"} {
		t.Run(step, func(t *testing.T) {
			s := newTestSystem(t)
			s.store.(*fakeDriver).failAt = step
			ctx := context.Background()
			_, err := s.ApplyDistillation(ctx, "sess-3", extractionFixture(), hostFor("sess-3"))
			if err == nil || !strings.Contains(err.Error(), "injected failure at "+step) {
				t.Fatalf("%s: %v", step, err)
			}
			drv := s.storeSnapshot()
			if _, _, found, _ := drv.GetOntologyType(ctx, "entity:editor"); found {
				t.Fatalf("%s: a vote persisted", step)
			}
			if _, found, _ := drv.ResolveEntity(ctx, "neovim", nil); found {
				t.Fatalf("%s: an entity persisted", step)
			}
			if page, _ := drv.ListRecords(ctx, domain.HistoryRequest{ActiveOnly: true, Limit: 10}); len(page.Items) != 0 {
				t.Fatalf("%s: an observation persisted", step)
			}
			if page, _ := drv.ListRecords(ctx, domain.HistoryRequest{ActiveOnly: true, Limit: 10}); len(page.Items) != 0 {
				t.Fatalf("%s: an observation persisted", step)
			}
			if n := len(drv.(*fakeDriver).relationships); n != 0 {
				t.Fatalf("%s: %d relationships persisted", step, n)
			}
			if markers, _ := drv.DistillationMarkers(ctx); len(markers) != 0 {
				t.Fatalf("%s: a marker persisted", step)
			}
			// the session is retryable
			s.store.(*fakeDriver).failAt = ""
			if _, err := s.ApplyDistillation(ctx, "sess-3", extractionFixture(), hostFor("sess-3")); err != nil {
				t.Fatalf("%s: the retry must commit: %v", step, err)
			}
		})
	}
}

func countToolEvents(bus *fakeBus) int {
	bus.mu.Lock()
	defer bus.mu.Unlock()
	n := 0
	for _, ev := range bus.events {
		if ev.Kind == domain.EventAlayaToolInvoked {
			n++
		}
	}
	return n
}

// On the REAL driver a failure inside the transaction must roll back
// everything the engine already wrote: a relationship to an entity that
// does not exist makes the CREATE's MATCH fail after the entities and
// observations were written — nothing survives, the session is retryable.
func TestApplyDistillationRollsBackOnTheRealDriver(t *testing.T) {
	if os.Getenv("ALAYA_DRIVER") != "ladybug" {
		t.Skip("the real driver's rollback runs under ALAYA_DRIVER=ladybug")
	}
	s := newTestSystem(t)
	ctx := context.Background()
	x := extractionFixture()
	x.Relationships = append(x.Relationships, DistillationRelationship{From: "Alice", To: "ent_does_not_exist", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated})
	batch, _, _, err := s.prepareDistillation(ctx, "sess-real", x, hostFor("sess-real"))
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	batch.Relationships = append(batch.Relationships, domain.Relationship{From: EntityIDForName("alice"), To: "ent_does_not_exist", Type: "uses",
		Confidence: baseConfidence, Provenance: hostFor("sess-real").Provenance(), CreatedAt: time.Now().UTC()})
	if _, err := s.storeSnapshot().ApplyDistillation(ctx, batch); err == nil {
		t.Fatal("a relationship to a missing entity must fail the batch")
	}
	drv := s.storeSnapshot()
	if _, found, _ := drv.ResolveEntity(ctx, "neovim", nil); found {
		t.Fatal("an entity survived the rollback")
	}
	if page, _ := drv.ListRecords(ctx, domain.HistoryRequest{ActiveOnly: true, Limit: 10}); len(page.Items) != 0 {
		t.Fatal("an observation survived the rollback")
	}
	if markers, _ := drv.DistillationMarkers(ctx); len(markers) != 0 {
		t.Fatal("a marker survived the rollback")
	}
	if _, _, found, _ := drv.GetOntologyType(ctx, "entity:editor"); found {
		t.Fatal("a vote survived the rollback")
	}
	if edges, _ := drv.ListRelationships(ctx, 100); len(edges) != 0 {
		t.Fatalf("no edge survived the rollback: %+v", edges)
	}
	// the LEDGER's rollback is proven unfiltered in the driver's own package
	// (ladybug.TestApplyDistillationLedgerRollsBack) — a filtered read here
	// would match nothing and prove nothing (G2b P1-3)
	// and a SUCCESSFUL batch leaves the edge with its unit (the same driver path)
	ok, _, _, err := s.prepareDistillation(ctx, "sess-real-ok", extractionFixture(), hostFor("sess-real-ok"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := drv.ApplyDistillation(ctx, ok); err != nil {
		t.Fatal(err)
	}
	edges, _ := drv.ListRelationships(ctx, 100)
	if len(edges) != 2 {
		t.Fatalf("two edges: %+v", edges)
	}
	units, truncated, _ := drv.ListRelationshipContributions(ctx, edges[0].ID, 100)
	if len(units) != 1 || truncated || len(units[0].RecordIDs) != 1 {
		t.Fatalf("one unit with its record: %+v", units)
	}
}

// The entity-id formula is pinned by a vector shared with the driver's
// test (ladybug/hash_test.go): the batch overlay must name the id the
// driver will assign.
func TestEntityIDForNameVector(t *testing.T) {
	if got, want := EntityIDForName("neovim"), "ent_"+sha256Hex20("neovim"); got != want {
		t.Fatalf("EntityIDForName = %s (want %s)", got, want)
	}
}

func sha256Hex20(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:20]
}

// G2 P1-1: a FAILED attempt (marker attempts > 0) is retryable — the next
// pass's valid extraction commits and the marker becomes success; a
// committed success and a dead-letter stay terminal.
func TestApplyDistillationFailedAttemptIsRetryable(t *testing.T) {
	s, _ := newTestSystemWithBus(t)
	ctx := context.Background()
	_ = s.storeSnapshot().MarkDistilled(ctx, "sess-f", 1, false) // a failed first attempt
	if _, err := s.ApplyDistillation(ctx, "sess-f", extractionFixture(), hostFor("sess-f")); err != nil {
		t.Fatalf("the retry must commit: %v", err)
	}
	markers, _ := s.storeSnapshot().DistillationMarkers(ctx)
	if m := markers["sess-f"]; m.Attempts != 0 || m.DeadLetter {
		t.Fatalf("the marker becomes success: %+v", m)
	}
	_ = s.storeSnapshot().MarkDistilled(ctx, "sess-d", 3, true) // a dead-letter is terminal
	if _, err := s.ApplyDistillation(ctx, "sess-d", extractionFixture(), hostFor("sess-d")); err == nil {
		t.Fatal("a dead-lettered session is not retryable")
	}
}

// G2 P1-2: three votes WITH entities — the third promotes and its own
// entities carry the new type; a fresh mention narrows an entity created
// while the type was pending.
func TestThirdVoteAssignsThePromotedType(t *testing.T) {
	s, _ := newTestSystemWithBus(t)
	ctx := context.Background()
	editor := ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"}
	for i, name := range []string{"Neovim", "Vim", "Emacs"} {
		sess := fmt.Sprintf("sess-%d", i)
		x := DistillationExtraction{ProposedTypes: []ProposedType{editor}, Entities: []DistillationEntity{{Name: name, Type: "editor"}}}
		if _, err := s.ApplyDistillation(ctx, sess, x, hostFor(sess)); err != nil {
			t.Fatalf("%s: %v", sess, err)
		}
	}
	ty := lookup(s, "entity:editor")
	if ty.Status != domain.TypeAccepted || ty.Support != 3 {
		t.Fatalf("promoted on the third vote: %+v", ty)
	}
	for _, name := range []string{"neovim", "vim", "emacs"} {
		e, _, _ := s.storeSnapshot().ResolveEntity(ctx, name, nil)
		want := "tool"
		if name == "emacs" {
			want = "editor" // the crossing batch assigns
		}
		if e.OntologyType != domain.EntityType(want) || e.Type != "tool" {
			t.Fatalf("%s: precise %s (want %s), root %s", name, e.OntologyType, want, e.Type)
		}
	}
	// a fresh mention narrows an entity created while the type was pending
	if _, err := s.ApplyDistillation(ctx, "sess-again", DistillationExtraction{Entities: []DistillationEntity{{Name: "Neovim", Type: "editor"}}}, hostFor("sess-again")); err != nil {
		t.Fatal(err)
	}
	if e, _, _ := s.storeSnapshot().ResolveEntity(ctx, "neovim", nil); e.OntologyType != "editor" {
		t.Fatalf("the fresh mention narrows: %+v", e)
	}
	if ty := lookup(s, "entity:editor"); ty.Usage != 2 { // Emacs (the crossing batch) + Neovim (narrowed); Vim keeps the parent
		t.Fatalf("usage counts every entity on the type: %+v", ty)
	}
	// the precise type survives the neighborhood projection (G2b P2-1) — on both drivers
	if _, err := s.ApplyDistillation(ctx, "sess-rel", DistillationExtraction{Entities: []DistillationEntity{{Name: "Emacs", Type: "editor"}, {Name: "Neovim", Type: "editor"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Emacs borrows Neovim's config"}},
		Relationships: []DistillationRelationship{{From: "Emacs", To: "Neovim", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}, hostFor("sess-rel")); err != nil {
		t.Fatal(err)
	}
	emacs, _, _ := s.storeSnapshot().ResolveEntity(ctx, "emacs", nil)
	sg, err := s.storeSnapshot().Neighborhood(ctx, emacs.ID, 1, nil, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, e := range sg.Nodes {
		if e.ID == emacs.ID {
			continue
		}
		seen = true
		if e.OntologyType != "editor" || e.Type != "tool" {
			t.Fatalf("a neighbor carries its precise type: %+v", e)
		}
	}
	if !seen {
		t.Fatalf("the neighborhood has the neighbor: %+v", sg)
	}
}

// G2 P1-3: the safeguards — a refused proposal with no ancestor omits its
// entities (reported); a mention never re-types an entity whose precise
// type is retired; relation proposals are refused; a skipped relationship
// is reported; a dangling endpoint fails the batch on the real driver only
// when the service let it through (it never does).
func TestApplyDistillationSafeguards(t *testing.T) {
	s, _ := newTestSystemWithBus(t)
	ctx := context.Background()
	// a refused proposal (unknown parent) with no ancestor → the entity is omitted, reported
	x := DistillationExtraction{ProposedTypes: []ProposedType{{Kind: "entity", Name: "widget", Definition: "A widget.", Parent: "software"}},
		Entities: []DistillationEntity{{Name: "Gizmo", Type: "widget"}}, Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses gizmos"}}}
	out, err := s.ApplyDistillation(ctx, "sess-o", x, hostFor("sess-o"))
	if err != nil {
		t.Fatalf("the batch commits without the omitted entity: %v", err)
	}
	if len(out.Entities) != 0 || len(out.Proposals) == 0 || !hasLine(out.Proposals, "entity Gizmo: omitted") || !hasLine(out.Proposals, "widget|entity: parent") {
		t.Fatalf("omitted and reported: %+v", out.Proposals)
	}
	if _, found, _ := s.storeSnapshot().ResolveEntity(ctx, "gizmo", nil); found {
		t.Fatal("the omitted entity must not exist")
	}
	// an entity whose precise type is retired keeps it on a mention
	applyProps(s, "sess-p", ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"})
	_, _ = s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, 1, "test")
	if _, err := s.ApplyDistillation(ctx, "sess-e", DistillationExtraction{Entities: []DistillationEntity{{Name: "Neovim", Type: "editor"}}}, hostFor("sess-e")); err != nil {
		t.Fatal(err)
	}
	_, _ = s.DecideOntologyType(ctx, "entity:editor", domain.DecisionRetire, lookup(s, "entity:editor").Revision, "test")
	// the model now says person (a sibling root) — the stored precise type stays editor, the root stays tool
	x = DistillationExtraction{Entities: []DistillationEntity{{Name: "Neovim", Type: "person"}}}
	out, err = s.ApplyDistillation(ctx, "sess-e2", x, hostFor("sess-e2"))
	if err != nil {
		t.Fatalf("a mention of an entity with a retired precise type commits: %v", err)
	}
	if e, _, _ := s.storeSnapshot().ResolveEntity(ctx, "neovim", nil); e.OntologyType != "editor" || e.Type != "tool" {
		t.Fatalf("preserved: %+v", e)
	}
	// a relation proposal goes through the loop as one vote (distill-relations D-R1)
	out, err = s.ApplyDistillation(ctx, "sess-r", DistillationExtraction{ProposedTypes: []ProposedType{{Kind: "relation", Name: "hangs_out_with", Definition: "X hangs out with Y.", Parent: "related_to"}}}, hostFor("sess-r"))
	if err != nil || out.Votes != 1 {
		t.Fatalf("a relation proposal is one vote: %v %d", err, out.Votes)
	}
	if ty, props, _ := s.GetOntologyType(ctx, "relation:hangs_out_with"); ty.Status != domain.TypeProposed || len(props) != 1 {
		t.Fatalf("pending under related_to: %+v %v", ty, props)
	}
	// skipped relationships are reported
	x = DistillationExtraction{Entities: []DistillationEntity{{Name: "Alice", Type: "person"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice uses tools"}},
		Relationships: []DistillationRelationship{{From: "Alice", To: "Ghost", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}, {From: "Alice", To: "Alice", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}, {From: "Alice", To: "Ghost", Type: "Not A Verb"}}}
	out, err = s.ApplyDistillation(ctx, "sess-s", x, hostFor("sess-s"))
	if err != nil || len(out.Relationships) != 0 {
		t.Fatalf("skipped relationships write nothing: %v %+v", err, out.Relationships)
	}
	for _, want := range []string{"nor a known entity by name or alias", "the same entity", "not a snake_case verb"} {
		if !hasLine(out.Proposals, want) {
			t.Fatalf("every skipped relationship is reported (missing %q): %v", want, out.Proposals)
		}
	}
	// G2b: an omitted entity that ALREADY exists keeps its row and gets no
	// new link from the batch — its mention and relationship are dropped and reported
	if _, err := s.ApplyDistillation(ctx, "sess-g", DistillationExtraction{Entities: []DistillationEntity{{Name: "Gizmo", Type: "tool", Aliases: []string{"giz"}}}}, hostFor("sess-g")); err != nil {
		t.Fatal(err)
	}
	gizmo, _, _ := s.storeSnapshot().ResolveEntity(ctx, "gizmo", nil)
	// a declaration under the omitted entity's ALIAS resolves to that row and is
	// skipped WITH it (B1 v2) — never a batch refusal: on real data the model declared
	// the alias spelling on every retry, and D-R3's refusal killed the batch each time
	x = DistillationExtraction{ProposedTypes: []ProposedType{{Kind: "entity", Name: "widget", Definition: "A widget.", Parent: "software"}},
		Entities: []DistillationEntity{{Name: "Gizmo", Type: "widget"}, {Name: "giz", Type: "tool"}, {Name: "Alice", Type: "person"}}}
	if out, err = s.ApplyDistillation(ctx, "sess-g2a", x, hostFor("sess-g2a")); err != nil { // its own session: this batch now COMMITS, and writes its marker
		t.Fatalf("a declared alias of an omitted entity skips that declaration, not the batch: %v", err)
	}
	if !hasLine(out.Proposals, "entity giz: skipped: it names an entity omitted from this batch") {
		t.Fatalf("the alias spelling is skipped with its omitted owner: %v", out.Proposals)
	}
	// the omitted entity appears under its ALIAS in a RELATIONSHIP and an
	// observation only (not declared): skipped and dropped, reported (G2c P1-3)
	x = DistillationExtraction{ProposedTypes: []ProposedType{{Kind: "entity", Name: "widget", Definition: "A widget.", Parent: "software"}},
		Entities:      []DistillationEntity{{Name: "Gizmo", Type: "widget"}, {Name: "Alice", Type: "person"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice uses the giz", Entities: []string{"giz"}}},
		Relationships: []DistillationRelationship{{From: "Alice", To: "giz", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}
	out, err = s.ApplyDistillation(ctx, "sess-g2", x, hostFor("sess-g2"))
	if err != nil {
		t.Fatalf("the batch commits without the omitted entity's links: %v", err)
	}
	for _, want := range []string{"entity Gizmo: omitted", "an endpoint is omitted", "mention(s) of an entity omitted"} {
		if !hasLine(out.Proposals, want) {
			t.Fatalf("the omitted entity's dropped links are reported (missing %q): %v", want, out.Proposals)
		}
	}
	if len(out.Relationships) != 0 {
		t.Fatalf("no relationship to an omitted entity: %+v", out.Relationships)
	}
	if after, _, _ := s.storeSnapshot().ResolveEntity(ctx, "gizmo", nil); after.MentionCount != gizmo.MentionCount {
		t.Fatalf("the omitted entity's row is untouched: %+v", after)
	}
	rec, _, _, _ := s.storeSnapshot().FindActiveByContent(ctx, "user", domain.MemoryKindFact, "alice uses the giz", domain.RealmUser)
	if rec.ID == "" || slices.Contains(rec.Entities, gizmo.ID) || len(rec.Entities) != 1 { // Alice stays linked; the omitted entity does not
		t.Fatalf("the record links Alice but not the omitted entity: %+v (gizmo %s)", rec, gizmo.ID)
	}
	if after, _, _ := s.storeSnapshot().ResolveEntity(ctx, "gizmo", nil); after.MentionCount != gizmo.MentionCount || after.OntologyType != gizmo.OntologyType {
		t.Fatalf("the alias spelling did not bump or re-type the omitted entity: %+v", after)
	}
}

// G2b: a batch PREPARED before a type's retirement cannot commit with it —
// the driver rechecks every assignment (new rows too) after the batch's
// own promotions; the commit fails and writes nothing.
func TestPreparedBatchRefusedAfterRetirement(t *testing.T) {
	s, _ := newTestSystemWithBus(t)
	ctx := context.Background()
	applyProps(s, "sess-a", ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"})
	if _, err := s.DecideOntologyType(ctx, "entity:editor", domain.DecisionAccept, 1, "test"); err != nil {
		t.Fatal(err)
	}
	batch, _, _, err := s.prepareDistillation(ctx, "sess-b", DistillationExtraction{Entities: []DistillationEntity{{Name: "Vim", Type: "editor"}}}, hostFor("sess-b"))
	if err != nil || len(batch.Entities) != 1 {
		t.Fatalf("prepared: %v %+v", err, batch.Entities)
	}
	// the operator retires the type after preparation — straight on the driver
	if err := s.store.SetOntologyStatus(ctx, "entity:editor", domain.TypeRetired, domain.OriginUser, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.ApplyDistillation(ctx, batch); err == nil {
		t.Fatal("a batch prepared before the retirement must be refused at commit")
	}
	if _, found, _ := s.store.ResolveEntity(ctx, "vim", nil); found {
		t.Fatal("nothing of the refused batch persists")
	}
}

// G2b: the proposal cap is enforced at ONE boundary — the service refuses
// every proposal beyond the third by name, writes no vote for it, and its
// dependents are omitted and reported; the distiller no longer slices.
func TestProposalCapIsEnforcedByTheService(t *testing.T) {
	s, _ := newTestSystemWithBus(t)
	ctx := context.Background()
	x := DistillationExtraction{ProposedTypes: []ProposedType{
		{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"},
		{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"}, // a duplicate: one vote, never counted twice
		{Kind: "entity", Name: "ide", Definition: "An IDE.", Parent: "tool"},
		{Kind: "entity", Name: "terminal", Definition: "A terminal.", Parent: "tool"},
		{Kind: "entity", Name: "fourth_thing", Definition: "One too many.", Parent: "tool"},
		{Kind: "entity", Name: "fifth_thing", Definition: "Also one too many.", Parent: "tool"},
	}, Entities: []DistillationEntity{{Name: "Vim", Type: "editor"}, {Name: "Fourth", Type: "fourth_thing"}}}
	out, err := s.ApplyDistillation(ctx, "sess-c", x, hostFor("sess-c"))
	if err != nil {
		t.Fatalf("the batch commits with the first three: %v", err)
	}
	if !hasLine(out.Proposals, "fourth_thing|entity: beyond the cap of 3 proposals") || !hasLine(out.Proposals, "entity Fourth: omitted") {
		t.Fatalf("the fourth is refused by name and its dependents omitted: %v", out.Proposals)
	}
	if ty, props, _ := s.GetOntologyType(ctx, "entity:fourth_thing"); ty.ID != "" || len(props) != 0 {
		t.Fatalf("no row, no vote for the fourth: %+v %v", ty, props)
	}
	if out.Votes != 3 {
		t.Fatalf("exactly three votes: %d", out.Votes)
	}
	// the aggregate counts the two DISTINCT capped entries — not the raw length (6) nor the duplicate
	if !hasLine(out.Proposals, "proposed_types: 2 dropped (the cap is 3 per session)") {
		t.Fatalf("the aggregate names the distinct entries refused: %v", out.Proposals)
	}
	// a refusal that merely MENTIONS the cap never counts (a parent whose text contains the phrase)
	x = DistillationExtraction{ProposedTypes: []ProposedType{{Kind: "entity", Name: "widget", Definition: "A widget.", Parent: "beyond the cap of 3"}}}
	out, err = s.ApplyDistillation(ctx, "sess-c2", x, hostFor("sess-c2"))
	if err != nil || hasLine(out.Proposals, "dropped (the cap is") {
		t.Fatalf("prose is not a cap verdict: %v %v", err, out.Proposals)
	}
	if _, found, _ := s.store.ResolveEntity(ctx, "vim", nil); !found {
		t.Fatal("the first three proposals' entities commit")
	}
}

// G2b: a failed CROSSING vote leaks nothing — the fake's copy-on-write
// covers the promoted type row too (status, revision, support unchanged).
func TestFailedCrossingVotePreservesTheType(t *testing.T) {
	if os.Getenv("ALAYA_DRIVER") == "ladybug" {
		t.Skip("the step injections need the fake driver")
	}
	s, _ := newTestSystemWithBus(t)
	ctx := context.Background()
	p := ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"}
	applyProps(s, "sess-1", p)
	applyProps(s, "sess-2", p)
	before, props, _ := s.GetOntologyType(ctx, "entity:editor")
	x := DistillationExtraction{ProposedTypes: []ProposedType{p}, Entities: []DistillationEntity{{Name: "Vim", Type: "editor"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Vim is an editor", Entities: []string{"Vim"}}}}
	s.store.(*fakeDriver).failAt = "observations"
	if _, err := s.ApplyDistillation(ctx, "sess-3", x, hostFor("sess-3")); err == nil {
		t.Fatal("the batch must fail at the observation step")
	}
	after, propsAfter, _ := s.GetOntologyType(ctx, "entity:editor")
	if after.Status != before.Status || after.Revision != before.Revision || after.Support != before.Support || len(propsAfter) != len(props) {
		t.Fatalf("the crossing vote's promotion leaked through the rollback: before %+v (%d props) after %+v (%d props)", before, len(props), after, len(propsAfter))
	}
}

// G2 P1-4: the cap block is PERSISTED — once blocked at the accepted cap,
// a later matching vote does not auto-promote even after capacity freed;
// the user accepts.
func TestAcceptedCapBlockIsPersisted(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	drv := s.storeSnapshot()
	editor := ProposedType{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"}
	applyProps(s, "a", editor)
	applyProps(s, "b", editor)
	for i := 0; i < domain.MaxAcceptedTypes; i++ { // fill to exactly the cap
		n, _ := drv.CountOntologyTypes(ctx, domain.TypeAccepted)
		if n >= domain.MaxAcceptedTypes {
			break
		}
		id := "entity:cap" + strings.Repeat("y", i+1)
		_ = drv.InsertProposedType(ctx, domain.OntologyType{ID: id, Kind: domain.KindEntity, Key: "cap" + strings.Repeat("y", i+1), Definition: "c", ParentKey: "tool"})
		_ = drv.SetOntologyStatus(ctx, id, domain.TypeAccepted, domain.OriginUser, "test")
	}
	if o := applyProps(s, "c", editor)["editor|entity"]; len(o.Notes) != 1 || o.Notes[0] != ReasonAcceptedLimit {
		t.Fatalf("blocked at the cap: %+v", o)
	}
	_, props, _ := s.GetOntologyType(ctx, "entity:editor")
	if !BlockedAtAcceptedLimit(props) {
		t.Fatalf("the block is persisted: %+v", props)
	}
	// capacity frees; a later matching vote does NOT promote
	_, _ = s.DecideOntologyType(ctx, "entity:capy", domain.DecisionRetire, lookup(s, "entity:capy").Revision, "test")
	if o := applyProps(s, "d", editor)["editor|entity"]; o.Usable.Key != "tool" || len(o.Notes) != 1 {
		t.Fatalf("still blocked until the user decides: %+v", o)
	}
	if ty := lookup(s, "entity:editor"); ty.Status != domain.TypeProposed {
		t.Fatalf("not auto-promoted: %+v", ty)
	}
}

// G2 P1-5: the fake's rollback restores PRIOR values — an existing
// entity, record and relationship seeded before the batch are unchanged
// after a failure at every step; the event carries the committed ids and
// the provenance.
func TestRollbackPreservesSeededState(t *testing.T) {
	for _, step := range []string{"votes", "entities", "observations", "relationships", "marker"} {
		t.Run(step, func(t *testing.T) {
			if os.Getenv("ALAYA_DRIVER") == "ladybug" {
				t.Skip("the step injections need the fake driver (the real driver's rollback is TestApplyDistillationRollsBackOnTheRealDriver)")
			}
			s, bus := newTestSystemWithBus(t)
			ctx := context.Background()
			// seed: an entity, a record, a relationship
			if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "Alice", Type: "person"}},
				Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice works at Acme", Entities: []string{"Acme"}}},
				Relationships: []DistillationRelationship{{From: "Alice", To: "Acme", Type: "member_of", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}, hostFor("seed")); err != nil {
				t.Fatal(err)
			}
			acme, _, _ := s.storeSnapshot().ResolveEntity(ctx, "acme", nil)
			rec, _, _, _ := s.storeSnapshot().FindActiveByContent(ctx, "user", domain.MemoryKindFact, "alice works at acme", domain.RealmUser)
			n := countToolEvents(bus)
			// the batch mentions Acme (bump), restates the fact (merge), re-connects (converge) — then fails
			x := DistillationExtraction{ProposedTypes: []ProposedType{{Kind: "entity", Name: "editor", Definition: "A text editor.", Parent: "tool"}},
				Entities:      []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "Neovim", Type: "editor"}},
				Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice works at Acme", Entities: []string{"Acme"}}},
				Relationships: []DistillationRelationship{{From: "Alice", To: "Acme", Type: "member_of", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}
			s.store.(*fakeDriver).failAt = step
			if _, err := s.ApplyDistillation(ctx, "sess-x", x, hostFor("sess-x")); err == nil {
				t.Fatalf("%s: the batch must fail", step)
			}
			after, _, _ := s.storeSnapshot().ResolveEntity(ctx, "acme", nil)
			if after.MentionCount != acme.MentionCount || after.OntologyType != acme.OntologyType {
				t.Fatalf("%s: the entity's prior values must survive: %+v", step, after)
			}
			rec2, _, _, _ := s.storeSnapshot().FindActiveByContent(ctx, "user", domain.MemoryKindFact, "alice works at acme", domain.RealmUser)
			if rec2.MentionCount != rec.MentionCount || rec2.Confidence != rec.Confidence {
				t.Fatalf("%s: the record's prior values must survive: %+v vs %+v", step, rec2, rec)
			}
			alice, _, _ := s.storeSnapshot().ResolveEntity(ctx, "alice", nil)
			nb, _ := s.storeSnapshot().Neighborhood(ctx, alice.ID, 1, nil, 10, nil)
			if len(nb.Edges) != 1 || nb.Edges[0].Confidence != domain.BasisConfidence(domain.BasisStated) { // 0.9 by basis (distill-relations D-R5)
				t.Fatalf("%s: the relationship's prior values must survive: %+v", step, nb.Edges)
			}
			if _, found, _ := s.storeSnapshot().ResolveEntity(ctx, "neovim", nil); found {
				t.Fatalf("%s: the new entity must not survive", step)
			}
			// the event: the error outcome, the batch's intent, the provenance
			ev := lastToolEvent(bus)
			if countToolEvents(bus) != n+1 || ev.AlayaToolInvoked.Outcome != "error" || ev.AlayaToolInvoked.Provenance.Source != domain.SourceDistiller || ev.AlayaToolInvoked.Provenance.SessionID != "sess-x" {
				t.Fatalf("%s: one error event with the provenance: %+v", step, ev.AlayaToolInvoked)
			}
			if !containsStr(ev.AlayaToolInvoked.AffectedIDs, "Acme") || !containsStr(ev.AlayaToolInvoked.AffectedIDs, rec.ID) {
				t.Fatalf("%s: the intent's ids: %v", step, ev.AlayaToolInvoked.AffectedIDs)
			}
		})
	}
}

// the success event carries the COMMITTED ids and the provenance.
func TestSuccessEventCarriesCommittedIDs(t *testing.T) {
	s, bus := newTestSystemWithBus(t)
	if _, err := s.ApplyDistillation(context.Background(), "sess-ok", extractionFixture(), hostFor("sess-ok")); err != nil {
		t.Fatal(err)
	}
	ev := lastToolEvent(bus)
	p := ev.AlayaToolInvoked
	if p.Outcome != "success" || p.Tool != "apply_distillation" || p.Provenance.SessionID != "sess-ok" {
		t.Fatalf("payload: %+v", p)
	}
	// the ids are read back from the store independently, not echoed from the outcome
	ctx := context.Background()
	drv := s.storeSnapshot()
	var wantIDs []string
	for _, name := range []string{"neovim", "acme", "alice"} {
		if e, found, err := drv.ResolveEntity(ctx, name, nil); err != nil || !found {
			t.Fatalf("%s committed: %v %v", name, found, err)
		} else {
			wantIDs = append(wantIDs, e.ID)
		}
	}
	for _, c := range []string{"alice uses neovim at acme", "prefers modal editing"} {
		if rec, status, found, err := drv.FindActiveByContent(ctx, "user", domain.MemoryKind(c2kind[c]), c, domain.RealmUser); err != nil || !found {
			t.Fatalf("%q committed: %v %v %v", c, found, status, err)
		} else {
			wantIDs = append(wantIDs, rec.ID)
		}
	}
	alice, _, _ := drv.ResolveEntity(ctx, "alice", nil)
	if sg, err := drv.Neighborhood(ctx, alice.ID, 1, nil, 10, nil); err != nil {
		t.Fatal(err)
	} else {
		for _, e := range sg.Edges {
			wantIDs = append(wantIDs, e.ID) // the committed relationships too
		}
	}
	got := append([]string(nil), p.AffectedIDs...)
	sort.Strings(got)
	sort.Strings(wantIDs)
	if strings.Join(got, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("the event carries exactly the committed record and entity ids:\ngot  %v\nwant %v", got, wantIDs)
	}
}

var c2kind = map[string]domain.MemoryKind{"alice uses neovim at acme": domain.MemoryKindFact, "prefers modal editing": domain.MemoryKindPreference}

func hasLine(lines []string, want string) bool {
	for _, l := range lines {
		if strings.Contains(l, want) {
			return true
		}
	}
	return false
}

func lastToolEvent(bus *fakeBus) domain.TimelineEvent {
	bus.mu.Lock()
	defer bus.mu.Unlock()
	for i := len(bus.events) - 1; i >= 0; i-- {
		if bus.events[i].Kind == domain.EventAlayaToolInvoked {
			return bus.events[i]
		}
	}
	return domain.TimelineEvent{}
}

// A row the model declared under two spellings — its name and its alias as separate
// entities — gets ONE upsert: two with one id made the driver add its mention count
// twice (B4's honest counts). The alias spelling's aliases join the row's upsert.
func TestOneRowDeclaredTwiceCountsItsMentionsOnce(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "s1", DistillationExtraction{Entities: []DistillationEntity{{Name: "NVIDIA", Type: "organization", Aliases: []string{"nvidia corporation"}}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "NVIDIA makes GPUs", Entities: []string{"NVIDIA"}}}}, hostFor("s1")); err != nil {
		t.Fatal(err)
	}
	before, _, _ := s.storeSnapshot().ResolveEntity(ctx, "nvidia", []string{domain.ScopeOperator})
	out, err := s.ApplyDistillation(ctx, "s2", DistillationExtraction{
		Entities: []DistillationEntity{{Name: "NVIDIA", Type: "organization"}, {Name: "NVIDIA Corporation", Type: "organization", Aliases: []string{"the green team"}}},
		Observations: []domain.Observation{
			{Kind: domain.MemoryKindFact, Content: "NVIDIA is in Santa Clara", Entities: []string{"NVIDIA"}},
			{Kind: domain.MemoryKindFact, Content: "NVIDIA Corporation was founded in 1993", Entities: []string{"NVIDIA Corporation"}},
		},
	}, hostFor("s2"))
	if err != nil {
		t.Fatal(err)
	}
	after, _, _ := s.storeSnapshot().ResolveEntity(ctx, "nvidia", []string{domain.ScopeOperator})
	// Two observations list the row; the count grows by two, not by four.
	if got := after.MentionCount - before.MentionCount; got != 2 {
		t.Fatalf("the row's mentions grow by its two observations, counted once: +%d (%+v)", got, out)
	}
	if !containsStr(after.Aliases, "the green team") {
		t.Fatalf("the alias spelling's own alias joined the row: %+v", after)
	}
}
