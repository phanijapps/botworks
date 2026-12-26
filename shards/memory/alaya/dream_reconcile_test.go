package alaya

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"zbot/shard/memory/alaya/internal/ladybug"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// The reconcile tests (the dream's second phase). Every one fails on its plant:
// the stale rule without the recall stamp, a contradiction proposed twice, a
// duplicate pass that never merges.

// scriptedReader answers the contradiction pass with canned replies, in order;
// past the last, an empty list.
type scriptedReader struct {
	replies []string
	calls   int
	users   []string
}

func (r *scriptedReader) Complete(_ context.Context, _, user string) (string, error) {
	r.calls++
	r.users = append(r.users, user)
	if r.calls > len(r.replies) {
		return `{"contradictions":[]}`, nil
	}
	return r.replies[r.calls-1], nil
}

// keyedEmbedder embeds a text by its FIRST letter, so a test can set the
// cosine between two records by construction: A·B = 0.99, A·C = 0.85, A·D = 0.
type keyedEmbedder struct{}

func keyVec(s string) []float64 {
	switch first(s) {
	case 'A':
		return []float64{1, 0}
	case 'B':
		return []float64{0.99, 0.141067} // unit vector, cos(A,B) = 0.99
	case 'C':
		return []float64{0.85, 0.526783} // unit vector, cos(A,C) = 0.85
	default:
		return []float64{0, 1}
	}
}

func first(s string) byte {
	if s == "" {
		return 0
	}
	return s[0]
}

func (keyedEmbedder) EmbedQuery(_ context.Context, q string) ([]float64, error) {
	return keyVec(q), nil
}
func (keyedEmbedder) EmbedPassages(_ context.Context, texts []string) ([][]float64, error) {
	out := make([][]float64, 0, len(texts))
	for _, t := range texts {
		out = append(out, keyVec(t))
	}
	return out, nil
}
func (keyedEmbedder) Close() error { return nil }

// reconcileSystem is the system under test on the driver the environment
// selects — the fake, or the real engine under ALAYA_DRIVER=ladybug, so the
// pass's Cypher (the merge, the stamp, the tags) is proven on both.
func reconcileSystem(t *testing.T) (*System, *eventbus.Bus) {
	t.Helper()
	bus := eventbus.New()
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

// setCreated_at ages one record on whichever driver is under test: the fake's
// field, or the engine's row through DebugQuery.
func setCreatedAt(t *testing.T, s *System, id string, when time.Time) {
	t.Helper()
	if f, ok := s.storeSnapshot().(*fakeDriver); ok {
		f.mu.Lock()
		f.records[id].CreatedAt = when
		f.mu.Unlock()
		return
	}
	// The parameter is `$at`, never `$when`: the engine's lexer reads `when` as
	// the CASE keyword and the statement fails to parse at the SET.
	if _, err := s.storeSnapshot().(*ladybug.Driver).DebugQuery(`MATCH (m:Memory) WHERE m.id = $id WITH m SET m.created_at = $at`, map[string]any{"id": id, "at": when}); err != nil {
		t.Fatalf("age %s: %v", id, err)
	}
}

// ageFirstHand ages every first-hand record (the fake's fields, the engine's rows).
func ageFirstHand(t *testing.T, s *System, to time.Time) {
	t.Helper()
	if f, ok := s.storeSnapshot().(*fakeDriver); ok {
		f.mu.Lock()
		for _, r := range f.records {
			if r.Provenance.Source != domain.SourceDream {
				r.CreatedAt = to
			}
		}
		f.mu.Unlock()
		return
	}
	if _, err := s.storeSnapshot().(*ladybug.Driver).DebugQuery(`MATCH (m:Memory) WHERE m.source <> 'dream' WITH m SET m.created_at = $to`, map[string]any{"to": to}); err != nil {
		t.Fatalf("age first-hand records: %v", err)
	}
}

// moveToLegacy files every first-hand record under the legacy realm and drops
// its tags — the realm nothing recalls by design.
func moveToLegacy(t *testing.T, s *System) {
	t.Helper()
	if f, ok := s.storeSnapshot().(*fakeDriver); ok {
		f.mu.Lock()
		for _, r := range f.records {
			if r.Provenance.Source != domain.SourceDream {
				r.Realm, r.Tags = domain.RealmLegacy, []string{}
			}
		}
		f.mu.Unlock()
		return
	}
	if _, err := s.storeSnapshot().(*ladybug.Driver).DebugQuery(`MATCH (m:Memory) WHERE m.source <> 'dream' WITH m SET m.realm = 'legacy', m.tags = []`, nil); err != nil {
		t.Fatalf("move to legacy: %v", err)
	}
}

func recordOf(t *testing.T, s *System, id string) domain.MemoryRecord {
	t.Helper()
	rec, err := s.storeSnapshot().GetRecord(context.Background(), id)
	if err != nil {
		t.Fatalf("record %s: %v", id, err)
	}
	return rec
}

func byContent(t *testing.T, s *System, content string) domain.MemoryRecord {
	t.Helper()
	page, err := s.storeSnapshot().ListRecords(context.Background(), domain.HistoryRequest{Scopes: []string{domain.ScopeOperator}, Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range page.Items {
		if r.Content == content {
			return r
		}
	}
	t.Fatalf("no record %q", content)
	return domain.MemoryRecord{}
}

// The stale rule: a record no recall ever returned is flagged; one a recall
// returned is not; the dream's own records never are; the legacy realm is skipped.
func TestReconcileFlagsOnlyWhatNoRecallEverReturned(t *testing.T) {
	s, bus := reconcileSystem(t)
	ctx := context.Background()
	for _, c := range []string{"India manufactures solar modules", "India safeguarded agriculture in the trade deal", "India applies a 17% tariff on eligible goods"} {
		if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: c, Entities: []string{"India"}}}, hostFor("old")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{}); err != nil {
		t.Fatal(err)
	}
	// Every first-hand record is 100 days old and was never recalled.
	ageFirstHand(t, s, time.Now().Add(-100*24*time.Hour))
	// One recall returns one first-hand record (the tariff one — the briefing
	// quotes it too, and is a dream record).
	page, err := s.Recall(ctx, domain.RecallRequest{Query: "tariff", Scopes: []string{string(domain.RealmUser)}}, agentHost())
	if err != nil {
		t.Fatal(err)
	}
	returned := map[string]bool{}
	firstHandReturned := 0
	for _, h := range page.Items {
		returned[h.Record.ID] = true
		if h.Record.Provenance.Source != domain.SourceDream {
			firstHandReturned++
		}
	}
	if firstHandReturned != 1 {
		t.Fatalf("the recall returns exactly one first-hand record: %d", firstHandReturned)
	}
	sub := bus.Subscribe(ctx, "dream:user")
	out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if out.Stale != 2 {
		t.Fatalf("the two records no recall returned are stale: %+v", out)
	}
	for _, c := range []string{"India manufactures solar modules", "India applies a 17% tariff on eligible goods"} {
		r := byContent(t, s, c)
		if got := containsStr(r.Tags, TagStale); got == returned[r.ID] {
			t.Fatalf("%s (%s): stale=%v but returned by a recall=%v (returned: %v)", c, r.ID, got, returned[r.ID], returned)
		}
	}
	all, err := s.storeSnapshot().ListRecords(ctx, domain.HistoryRequest{Scopes: []string{domain.ScopeOperator}, Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range all.Items {
		if r.Provenance.Source == domain.SourceDream && containsStr(r.Tags, TagStale) {
			t.Fatal("the dream's own records are never flagged")
		}
	}
	select {
	case ev := <-sub.Events():
		p := ev.AlayaToolInvoked
		if p == nil || p.Tool != ToolDreamReconcile || len(p.AffectedIDs) != 2 {
			t.Fatalf("one reconcile event naming the two flagged records: %+v", p)
		}
	default:
		t.Fatal("the reconcile emits")
	}
	// The next pass never re-counts yesterday's flags: the two stay flagged,
	// the tally is zero.
	if out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{}); err != nil || out.Stale != 0 {
		t.Fatalf("already-flagged records are not counted again: %+v %v", out, err)
	}
	if r := byContent(t, s, "India manufactures solar modules"); !containsStr(r.Tags, TagStale) {
		t.Fatalf("still flagged: %v", r.Tags)
	}
	// A recall lifts the flag for every record it returns — and the graph lane
	// returns the whole entity's neighbourhood with a keyword hit.
	if _, err := s.Recall(ctx, domain.RecallRequest{Query: "solar", Scopes: []string{string(domain.RealmUser)}}, agentHost()); err != nil {
		t.Fatal(err)
	}
	recalled := 0
	for _, c := range []string{"India manufactures solar modules", "India safeguarded agriculture in the trade deal", "India applies a 17% tariff on eligible goods"} {
		r := byContent(t, s, c)
		if r.LastRecalledAt != nil {
			recalled++
			if containsStr(r.Tags, TagStale) {
				t.Fatalf("%s: recalled, so not stale: %v", c, r.Tags)
			}
		}
	}
	if recalled == 0 {
		t.Fatal("the recall returned something")
	}
	if out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{}); err != nil || out.Stale != 0 {
		t.Fatalf("nothing never-recalled remains: %+v %v", out, err)
	}
	// The legacy realm: nothing recalls it by design — never flagged.
	moveToLegacy(t, s)
	if out, err := s.Dream(ctx, domain.RealmLegacy, DreamRunOptions{}); err != nil || out.Stale != 0 {
		t.Fatalf("the legacy realm is never flagged: %+v %v", out, err)
	}
}

// Contradictions: the model's reply is decoded strictly (one corrective retry),
// a pair is proposed ONCE as a candidate that supersedes nothing, and a model
// that cannot answer never fails the dream.
func TestReconcileProposesContradictionsOnceAndNeverAppliesThem(t *testing.T) {
	s, bus := reconcileSystem(t)
	ctx := context.Background()
	// The distiller creates the entity (Remember only binds to one that exists).
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "Ada", Type: "person"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Ada lives in Berlin", Entities: []string{"Ada"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Ada lives in Paris", Entities: []string{"Ada"}}}, hostFor("c")); err != nil {
		t.Fatal(err)
	}
	berlin := byContent(t, s, "Ada lives in Berlin")
	setCreatedAt(t, s, berlin.ID, time.Now().Add(-48*time.Hour))

	reader := &scriptedReader{replies: []string{
		"not json at all", // the first answer: the retry
		`{"contradictions":[{"a":0,"b":1,"correction":"I live in Paris now.","because":"moved"},
			{"a":0,"b":0,"correction":"self","because":"x"},
			{"a":5,"b":1,"correction":"out of range","because":"x"},
			{"a":1,"b":0,"correction":"I live in Paris now.","because":"the same pair again"}]}`,
	}}
	out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{Reader: reader})
	if err != nil {
		t.Fatal(err)
	}
	if reader.calls != 2 || out.Contradictions != 1 || out.ReconcileFailed {
		t.Fatalf("one retry, one candidate, nothing failed: calls=%d %+v", reader.calls, out)
	}
	if !strings.Contains(reader.users[1], "not the JSON object required") {
		t.Fatalf("the retry says what was wrong: %q", reader.users[1])
	}
	cand := byContent(t, s, "I live in Paris now.")
	if cand.Kind != domain.MemoryKindCorrection || cand.Status != domain.MemoryStatusActive || cand.Supersedes != "" || cand.Confidence != 0.5 {
		t.Fatalf("a candidate: a correction, active, superseding nothing, at 0.5: %+v", cand)
	}
	ev := evidenceOf(&cand)
	paris := byContent(t, s, "Ada lives in Paris")
	if !containsStr(cand.Tags, TagDreamCorrection) || len(ev) != 2 || !ev[berlin.ID] || !ev[paris.ID] {
		t.Fatalf("tagged as the dream's, citing both sides: %v %v", cand.Tags, ev)
	}
	if r := recordOf(t, s, berlin.ID); r.Status != domain.MemoryStatusActive {
		t.Fatal("the dream applies nothing: the older statement stands until the operator decides")
	}
	// The next dream answers the SAME pair in other words: nothing new — a pair
	// is proposed once, whatever the wording (the exact-content merge would not
	// catch a rewording; the evidence pair does).
	reworded := &scriptedReader{replies: []string{`{"contradictions":[{"a":0,"b":1,"correction":"I have moved to Paris.","because":"moved"}]}`}}
	out, err = s.Dream(ctx, domain.RealmUser, DreamRunOptions{Reader: reworded})
	if err != nil || out.Contradictions != 0 {
		t.Fatalf("the pair is already proposed: %+v %v", out, err)
	}
	// A model that cannot answer twice: the dream still succeeds (its briefing
	// stands) and the failed pass is said.
	sub := bus.Subscribe(ctx, "dream:ward:x")
	if _, err := s.ApplyDistillation(ctx, "seed2", DistillationExtraction{Entities: []DistillationEntity{{Name: "Bo", Type: "person"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Bo runs nightly", Entities: []string{"Bo"}}}}, wardHost("w", "x")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Bo sleeps at dawn", Entities: []string{"Bo"}}}, wardHost("w2", "x")); err != nil {
		t.Fatal(err)
	}
	deaf := &scriptedReader{replies: []string{"nope", "still nope"}}
	out, err = s.Dream(ctx, domain.RealmForWard("x"), DreamRunOptions{Reader: deaf})
	if err != nil || out.Briefings != 1 || out.Contradictions != 0 || deaf.calls != 2 || !out.ReconcileFailed {
		t.Fatalf("the briefing is written, the pass is dropped after one retry — and said: %+v %v calls=%d", out, err, deaf.calls)
	}
	select {
	case ev := <-sub.Events():
		p := ev.AlayaToolInvoked
		if p == nil || p.Tool != ToolDreamReconcile || p.Outcome != "error" {
			t.Fatalf("the failed pass is said: %+v", p)
		}
	default:
		t.Fatal("the failure emits")
	}
}

// Realm-wide X1: the dream MERGES NOTHING. A near-verbatim pair and a pair in
// the band below both become proposals — the newer record tagged, naming the
// older — for the operator to merge or dismiss; an unrelated record is
// untouched; and two records with near-verbatim text about DIFFERENT
// entities are not a pair (aboutTheSameThing: a proposal pass that reads
// text alone would pair "Ada keeps a cat" with "Amy keeps a cat").
func TestReconcileFlagsNearVerbatimPairsAndTheBandBelow(t *testing.T) {
	s, _ := reconcileSystem(t)
	s.SetEmbedder(keyedEmbedder{})
	ctx := context.Background()
	texts := []string{"Alpha prefers tea", "Beta note: Alpha prefers tea, generally", "Coffee: Alpha drinks it at dawn", "Delta lives in Oslo"}
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "Alpha", Type: "person"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: texts[0], Entities: []string{"Alpha"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	for _, c := range texts[1:] {
		if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: c, Entities: []string{"Alpha"}}}, hostFor("d")); err != nil {
			t.Fatal(err)
		}
	}
	// Two other entities, the same text to the embedder ('A').
	for i, who := range []string{"Ada", "Amy"} {
		if _, err := s.ApplyDistillation(ctx, fmt.Sprintf("seed%d", i+2), DistillationExtraction{Entities: []DistillationEntity{{Name: who, Type: "person"}},
			Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: who + " keeps a cat", Entities: []string{who}}}}, hostFor(fmt.Sprintf("seed%d", i+2))); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	for i, c := range texts {
		setCreatedAt(t, s, byContent(t, s, c).ID, now.Add(-time.Duration(len(texts)-i)*time.Hour))
	}
	a, b, c, d := byContent(t, s, texts[0]), byContent(t, s, texts[1]), byContent(t, s, texts[2]), byContent(t, s, texts[3])
	catA, catB := byContent(t, s, "Ada keeps a cat"), byContent(t, s, "Amy keeps a cat")
	setCreatedAt(t, s, catA.ID, now.Add(-2*time.Hour))
	setCreatedAt(t, s, catB.ID, now.Add(-time.Hour))
	if cosine(keyVec("A"), keyVec("B")) < SemanticMergeAbove || cosine(keyVec("A"), keyVec("C")) < SemanticNearAbove || cosine(keyVec("A"), keyVec("C")) >= SemanticMergeAbove || cosine(keyVec("A"), keyVec("D")) >= SemanticNearAbove || cosine(keyVec(catA.Content), keyVec(catB.Content)) < SemanticMergeAbove {
		t.Fatal("the fixture's cosines straddle the thresholds")
	}
	out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// B (near-verbatim with A) and C (the band with A) are proposals; D and the
	// cat pair are not.
	if out.MergeCandidates != 2 {
		t.Fatalf("two merge proposals, nothing merged: %+v", out)
	}
	for _, r := range []domain.MemoryRecord{recordOf(t, s, a.ID), recordOf(t, s, b.ID), recordOf(t, s, c.ID)} {
		if r.Status != domain.MemoryStatusActive || r.MentionCount != 1 {
			t.Fatalf("the dream supersedes and confirms nothing: %+v", r)
		}
	}
	for _, x := range []struct {
		rec  domain.MemoryRecord
		want string
	}{{recordOf(t, s, b.ID), a.ID}, {recordOf(t, s, c.ID), a.ID}} {
		if !containsStr(x.rec.Tags, TagMergeCandidate) || !containsStr(x.rec.Tags, TagDuplicateOfPrefix+x.want) {
			t.Fatalf("tagged for the operator, naming the older: %v", x.rec.Tags)
		}
	}
	if unrelated := recordOf(t, s, d.ID); unrelated.Status != domain.MemoryStatusActive || len(unrelated.Tags) != 0 {
		t.Fatalf("an unrelated record is untouched: %+v", unrelated)
	}
	for _, r := range []domain.MemoryRecord{recordOf(t, s, catA.ID), recordOf(t, s, catB.ID)} {
		if containsStr(r.Tags, TagMergeCandidate) {
			t.Fatalf("near-verbatim text about two entities is not one statement said twice: %+v", r)
		}
	}
	// The next dream: nothing left to tag.
	if out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{}); err != nil || out.MergeCandidates != 0 {
		t.Fatalf("idempotent: %+v %v", out, err)
	}
}

// The operator's half: apply a correction candidate (it supersedes the OLDER
// statement, the newer stands), dismiss one (forgotten), apply a merge
// candidate (the pair merges, the tags go), dismiss one (the tags go, both
// stand); anything else is refused.
func TestProposalApplyAndDismiss(t *testing.T) {
	s, bus := reconcileSystem(t)
	s.SetEmbedder(keyedEmbedder{})
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "Ada", Type: "person"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Ada lives in Berlin", Entities: []string{"Ada"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Paris is where Ada lives", Entities: []string{"Ada"}}}, hostFor("p")); err != nil {
		t.Fatal(err)
	}
	// A second entity carries the merge story: its two records sit in the band.
	if _, err := s.ApplyDistillation(ctx, "seed2", DistillationExtraction{Entities: []DistillationEntity{{Name: "Rex", Type: "person"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alpha: Rex barks", Entities: []string{"Rex"}}}}, hostFor("seed2")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Coffee: Rex barks at the mail", Entities: []string{"Rex"}}}, hostFor("p2")); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for c, ago := range map[string]time.Duration{"Ada lives in Berlin": 3 * time.Hour, "Paris is where Ada lives": time.Hour, "Alpha: Rex barks": 3 * time.Hour, "Coffee: Rex barks at the mail": time.Hour} {
		setCreatedAt(t, s, byContent(t, s, c).ID, now.Add(-ago))
	}
	paris, coffee := byContent(t, s, "Paris is where Ada lives"), byContent(t, s, "Coffee: Rex barks at the mail")
	reader := &scriptedReader{replies: []string{`{"contradictions":[{"a":0,"b":1,"correction":"I live in Paris now.","because":"moved"}]}`}}
	if _, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{Reader: reader}); err != nil {
		t.Fatal(err)
	}
	cand := byContent(t, s, "I live in Paris now.")
	berlin := recordOf(t, s, evidenceIDs(&cand)[0])
	if berlin.Content != "Ada lives in Berlin" { // sorted ids need not follow time
		berlin = recordOf(t, s, evidenceIDs(&cand)[1])
	}
	// The listing: the correction with its evidence oldest first, the merge with
	// its duplicate.
	list, err := s.ListProposals(ctx)
	if err != nil || len(list.Corrections) != 1 || len(list.Merges) != 1 {
		t.Fatalf("one of each: %+v %v", list, err)
	}
	if lc := list.Corrections[0]; lc.Record.ID != cand.ID || len(lc.Evidence) != 2 || lc.Evidence[0].Content != "Ada lives in Berlin" || !lc.Evidence[1].CreatedAt.After(lc.Evidence[0].CreatedAt) {
		t.Fatalf("the correction's evidence, oldest first: %+v", lc)
	}
	if lm := list.Merges[0]; lm.Record.ID != coffee.ID || lm.DuplicateOf.Content != "Alpha: Rex barks" {
		t.Fatalf("the merge names its duplicate: %+v", lm)
	}
	// APPLY the correction: the older statement's validity ends, the newer stands.
	sub := bus.Subscribe(ctx, "operator")
	applied, err := s.DecideProposal(ctx, cand.ID, true)
	if err != nil || applied == nil {
		t.Fatalf("apply: %+v %v", applied, err)
	}
	if applied.Kind != domain.MemoryKindCorrection || applied.Supersedes != berlin.ID || applied.Confidence != OperatorConfidence {
		t.Fatalf("the correction names the older statement at the operator's confidence: %+v", applied)
	}
	if !containsStr(applied.Tags, TagOperatorApplied) || containsStr(applied.Tags, TagUntargetedCorrection) || containsStr(applied.Tags, TagDreamCorrection) {
		t.Fatalf("tagged applied; no longer a proposal: %v", applied.Tags)
	}
	if older := recordOf(t, s, berlin.ID); older.Status != domain.MemoryStatusSuperseded || older.SupersededBy != cand.ID || older.ValidTo == nil {
		t.Fatalf("the older statement is superseded and ended: %+v", older)
	}
	if newer := recordOf(t, s, paris.ID); newer.Status != domain.MemoryStatusActive || newer.ValidTo != nil {
		t.Fatalf("the newer statement stands: %+v", newer)
	}
	select {
	case ev := <-sub.Events():
		if p := ev.AlayaToolInvoked; p == nil || p.Tool != ToolProposalApply || len(p.AffectedIDs) != 2 {
			t.Fatalf("one proposal_apply event naming both: %+v", p)
		}
	default:
		t.Fatal("the apply emits")
	}
	// Not a proposal any more — and not listed any more.
	if _, err := s.DecideProposal(ctx, cand.ID, true); err == nil {
		t.Fatal("an applied correction is not a proposal")
	}
	if list, err := s.ListProposals(ctx); err != nil || len(list.Corrections) != 0 || len(list.Merges) != 1 {
		t.Fatalf("the applied correction left the listing; the merge remains: %+v %v", list, err)
	}
	// A plain record is not a proposal; unknown id is not found.
	if _, err := s.DecideProposal(ctx, paris.ID, true); err == nil {
		t.Fatal("a plain record is not a proposal")
	}
	// APPLY the merge candidate: the older folds into the newer, the tags go —
	// and another candidate that named the folded record names the survivor.
	if !containsStr(recordOf(t, s, coffee.ID).Tags, TagMergeCandidate) {
		t.Fatalf("the fixture: coffee is a merge candidate: %v", recordOf(t, s, coffee.ID).Tags)
	}
	alpha := byContent(t, s, "Alpha: Rex barks")
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Echo: Rex naps", Entities: []string{"Rex"}}}, hostFor("e")); err != nil {
		t.Fatal(err)
	}
	echo := byContent(t, s, "Echo: Rex naps")
	if err := s.storeSnapshot().AddTags(ctx, []string{echo.ID}, TagMergeCandidate, TagDuplicateOfPrefix+alpha.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideProposal(ctx, coffee.ID, true); err != nil {
		t.Fatal(err)
	}
	if r := recordOf(t, s, echo.ID); !containsStr(r.Tags, TagDuplicateOfPrefix+coffee.ID) || containsStr(r.Tags, TagDuplicateOfPrefix+alpha.ID) {
		t.Fatalf("re-pointed to the survivor: %v", r.Tags)
	}
	if list, err := s.ListProposals(ctx); err != nil || len(list.Merges) != 1 || list.Merges[0].DuplicateOf.ID != coffee.ID {
		t.Fatalf("still a decidable pair: %+v %v", list.Merges, err)
	}
	// A merged-away record is history: never merged again (conflict), and
	// nothing merges into itself.
	if err := s.storeSnapshot().MergeRecords(ctx, alpha.ID, echo.ID, now); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("a superseded record cannot merge again: %v", err)
	}
	if err := s.storeSnapshot().MergeRecords(ctx, echo.ID, echo.ID, now); err == nil {
		t.Fatal("a record cannot merge into itself")
	}
	survivor := recordOf(t, s, coffee.ID)
	if survivor.Status != domain.MemoryStatusActive || containsStr(survivor.Tags, TagMergeCandidate) || len(proposalTagsOf(survivor.Tags)) != 0 || survivor.MentionCount != 2 {
		t.Fatalf("the survivor, confirmed, untagged: %+v", survivor)
	}
	if contribs, _ := s.storeSnapshot().ListContributions(ctx, coffee.ID); len(contribs) != 2 {
		t.Fatalf("the survivor keeps both contributions: %d", len(contribs))
	}
	select {
	case ev := <-sub.Events():
		if p := ev.AlayaToolInvoked; p == nil || p.Tool != ToolProposalApply {
			t.Fatalf("the merge applies: %+v", p)
		}
	default:
		t.Fatal("the merge emits")
	}
	// DISMISS a merge candidate: the tags go, both records stand. (A candidate
	// by hand — the dream's own pairs were consumed above.)
	if err := s.storeSnapshot().AddTags(ctx, []string{paris.ID}, TagMergeCandidate, TagDuplicateOfPrefix+coffee.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideProposal(ctx, paris.ID, false); err != nil {
		t.Fatal(err)
	}
	if r := recordOf(t, s, paris.ID); r.Status != domain.MemoryStatusActive || len(proposalTagsOf(r.Tags)) != 0 || recordOf(t, s, coffee.ID).Status != domain.MemoryStatusActive {
		t.Fatalf("dismissed: the tags go, both stand: %+v", r)
	}
	select {
	case ev := <-sub.Events():
		if p := ev.AlayaToolInvoked; p == nil || p.Tool != ToolProposalDismiss {
			t.Fatalf("the dismiss emits: %+v", p)
		}
	default:
		t.Fatal("the dismiss emits")
	}
	// DISMISS a correction candidate: forgotten. A fresh contradiction for a
	// fresh entity (the earlier pair is covered by the applied correction).
	if _, err := s.ApplyDistillation(ctx, "seed3", DistillationExtraction{Entities: []DistillationEntity{{Name: "Cy", Type: "person"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Cy works at night", Entities: []string{"Cy"}}}}, hostFor("seed3")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Daylight: Cy works by day", Entities: []string{"Cy"}}}, hostFor("c3")); err != nil {
		t.Fatal(err)
	}
	setCreatedAt(t, s, byContent(t, s, "Cy works at night").ID, now.Add(-2*time.Hour))
	reworded := &scriptedReader{replies: []string{`{"contradictions":[{"a":0,"b":1,"correction":"I work by day now.","because":"changed jobs"}]}`}}
	if out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{Reader: reworded}); err != nil || out.Contradictions != 1 {
		t.Fatalf("a fresh candidate: %+v %v", out, err)
	}
	victim := byContent(t, s, "I work by day now.")
	if out, err := s.DecideProposal(ctx, victim.ID, false); err != nil || out != nil {
		t.Fatalf("dismissed: nothing remains: %+v %v", out, err)
	}
	if _, err := s.storeSnapshot().GetRecord(ctx, victim.ID); err == nil {
		t.Fatal("a dismissed candidate is forgotten")
	}
	if r := recordOf(t, s, byContent(t, s, "Cy works at night").ID); r.Status != domain.MemoryStatusActive {
		t.Fatalf("a dismissed candidate supersedes nothing: %+v", r)
	}
}

// The consolidated flag — memory that has become long-term knowledge: the
// dream tags a record that backs a relationship OTHER records back too, and
// never the sole witness of an edge. A recall lifts it. The flagged list
// names it; the operator keeps (unflag) or deletes (forget) it; the edge
// keeps its remaining evidence either way.
func TestConsolidatedFlagIsRaisedForRedundantEvidenceOnly(t *testing.T) {
	s, _ := reconcileSystem(t)
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{
		Entities: []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "pnpm", Type: "tool"}, {Name: "Vim", Type: "tool"}, {Name: "Git", Type: "tool"}},
		Observations: []domain.Observation{
			{Kind: domain.MemoryKindFact, Content: "Acme uses pnpm", Entities: []string{"Acme", "pnpm"}},
			{Kind: domain.MemoryKindFact, Content: "Acme depends on pnpm", Entities: []string{"Acme", "pnpm"}},
			{Kind: domain.MemoryKindFact, Content: "Vim pairs with Git", Entities: []string{"Vim", "Git"}},
			{Kind: domain.MemoryKindFact, Content: "Acme is large", Entities: []string{"Acme"}},
		},
		Relationships: []DistillationRelationship{
			{From: "Acme", To: "pnpm", Type: "uses", EvidenceSlots: []int{0, 1}, Basis: domain.BasisStated},
			{From: "Vim", To: "Git", Type: "related_to", EvidenceSlots: []int{2}, Basis: domain.BasisStated},
		},
	}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	uses := byContent(t, s, "Acme uses pnpm")
	depends := byContent(t, s, "Acme depends on pnpm")
	sole := byContent(t, s, "Vim pairs with Git")
	none := byContent(t, s, "Acme is large")

	out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{})
	if err != nil || out.ConsolidatedRecords != 2 {
		t.Fatalf("the two records behind the shared edge are flagged: %+v %v", out, err)
	}
	for _, r := range []domain.MemoryRecord{recordOf(t, s, uses.ID), recordOf(t, s, depends.ID)} {
		if !containsStr(r.Tags, TagConsolidated) {
			t.Fatalf("%q is redundant evidence and flagged: %v", r.Content, r.Tags)
		}
	}
	if r := recordOf(t, s, sole.ID); containsStr(r.Tags, TagConsolidated) {
		t.Fatal("the sole witness of an edge is never flagged — forgetting it would strip the edge's evidence")
	}
	if r := recordOf(t, s, none.ID); containsStr(r.Tags, TagConsolidated) {
		t.Fatal("a record that backs nothing is not flagged")
	}
	// Flagged once is enough.
	if out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{}); err != nil || out.ConsolidatedRecords != 0 {
		t.Fatalf("idempotent: %+v %v", out, err)
	}
	// The flagged list names them, oldest first, with the count over everything flagged.
	list, err := s.ListFlagged(ctx)
	if err != nil || list.Counts["consolidated"] != 2 || len(list.Items) != 2 {
		t.Fatalf("two flagged: %+v %v", list, err)
	}
	// Keep: the flag goes, the record stays.
	unflagged, unknown, err := s.UnflagRecords(ctx, []string{uses.ID, "mem_nope"}, FlagConsolidated)
	if err != nil || unflagged != 1 || unknown != 1 {
		t.Fatalf("one kept, one unknown: %d %d %v", unflagged, unknown, err)
	}
	if r := recordOf(t, s, uses.ID); containsStr(r.Tags, TagConsolidated) || r.Status != domain.MemoryStatusActive {
		t.Fatalf("kept: unflagged and active: %+v", r)
	}
	// A recall lifts the other one.
	if _, err := s.Recall(ctx, domain.RecallRequest{Query: "depends", Scopes: []string{string(domain.RealmUser)}}, agentHost()); err != nil {
		t.Fatal(err)
	}
	if r := recordOf(t, s, depends.ID); containsStr(r.Tags, TagConsolidated) {
		t.Fatalf("a recall lifts the flag: %v", r.Tags)
	}
	// A correction is decided, not kept.
	if _, _, err := s.UnflagRecords(ctx, []string{uses.ID}, FlagCorrection); err == nil {
		t.Fatal("a correction cannot be kept")
	}
	// Delete: the flagged record goes, its edge keeps its other evidence.
	if err := s.TagRecords(ctx, []string{uses.ID}, TagConsolidated); err != nil {
		t.Fatal(err)
	}
	batch, err := s.ForgetRecords(ctx, []string{uses.ID, "mem_nope"})
	if err != nil || batch.Forgotten != 1 || batch.Unknown != 1 || batch.Counts.Records != 1 {
		t.Fatalf("one forgotten, one unknown: %+v %v", batch, err)
	}
	if list, err := s.ListFlagged(ctx); err != nil || list.Counts["consolidated"] != 0 {
		t.Fatalf("nothing left flagged: %+v %v", list, err)
	}
	rels, err := s.GraphView(ctx, 0, false, []string{domain.ScopeOperator})
	if err != nil {
		t.Fatal(err)
	}
	var kept *domain.Relationship
	for i := range rels.Relationships {
		if rels.Relationships[i].Type == "uses" {
			kept = &rels.Relationships[i]
		}
	}
	if kept == nil || kept.Basis[domain.BasisStated] != 1 {
		t.Fatalf("the edge stands on its remaining evidence: %+v", kept)
	}
}

// A proposal nobody can decide is no proposal. When one of the two records a
// correction candidate cites is gone, neither listing shows the candidate,
// and the dream withdraws it — its own record, forgotten as a dismissed one
// is. A first-hand record is never touched.
func TestMootCorrectionProposalsAreWithdrawn(t *testing.T) {
	s, _ := reconcileSystem(t)
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "Cy", Type: "person"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Cy works at night", Entities: []string{"Cy"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Daylight: Cy works by day", Entities: []string{"Cy"}}}, hostFor("c")); err != nil {
		t.Fatal(err)
	}
	reader := &scriptedReader{replies: []string{`{"contradictions":[{"a":0,"b":1,"correction":"I work by day now.","because":"changed jobs"}]}`}}
	if out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{Reader: reader}); err != nil || out.Contradictions != 1 {
		t.Fatalf("a candidate: %+v %v", out, err)
	}
	cand := byContent(t, s, "I work by day now.")
	if p, err := s.ListProposals(ctx); err != nil || len(p.Corrections) != 1 {
		t.Fatalf("listed as a proposal: %+v %v", p, err)
	}
	if l, err := s.ListFlagged(ctx); err != nil || l.Counts["correction"] != 1 {
		t.Fatalf("listed as flagged: %+v %v", l, err)
	}
	// The operator forgets one of the two cited records: the candidate is moot.
	night := byContent(t, s, "Cy works at night")
	if _, err := s.ForgetRecord(ctx, night.ID); err != nil {
		t.Fatal(err)
	}
	if p, err := s.ListProposals(ctx); err != nil || len(p.Corrections) != 0 {
		t.Fatalf("moot, so no proposal: %+v %v", p, err)
	}
	if l, err := s.ListFlagged(ctx); err != nil || l.Counts["correction"] != 0 {
		t.Fatalf("moot, so not flagged — the tab would send the operator to a decision that does not exist: %+v %v", l, err)
	}
	if _, err := s.storeSnapshot().GetRecord(ctx, cand.ID); err != nil {
		t.Fatalf("still in the store until the dream withdraws it: %v", err)
	}
	// The next dream withdraws it; the one after has nothing to withdraw.
	if out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{}); err != nil || out.ProposalsWithdrawn != 1 {
		t.Fatalf("withdrawn: %+v %v", out, err)
	}
	if _, err := s.storeSnapshot().GetRecord(ctx, cand.ID); err == nil {
		t.Fatal("the moot candidate is gone")
	}
	if r := recordOf(t, s, byContent(t, s, "Daylight: Cy works by day").ID); r.Status != domain.MemoryStatusActive {
		t.Fatalf("a first-hand record is never touched: %+v", r)
	}
	if out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{}); err != nil || out.ProposalsWithdrawn != 0 {
		t.Fatalf("idempotent: %+v %v", out, err)
	}
}
