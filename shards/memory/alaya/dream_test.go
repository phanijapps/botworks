package alaya

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

func node(id, name string, typ domain.EntityType, records, degIn, degOut int) GraphNode {
	return GraphNode{Entity: domain.Entity{ID: id, Name: name, Type: typ, NormalizedName: name, Confidence: 0.5}, Records: records, DegreeIn: degIn, DegreeOut: degOut}
}

func rec(id, content string, conf float64) domain.MemoryRecord {
	return domain.MemoryRecord{ID: id, Kind: domain.MemoryKindFact, Subject: "user", Content: content, Confidence: conf, Status: domain.MemoryStatusActive, MentionCount: 1, CreatedAt: time.Now()}
}

// The planner: focal points are what memory knows a lot about but hasn't connected.
func TestDreamPlanner(t *testing.T) {
	nodes := []GraphNode{
		node("hub", "Hub", domain.EntityConcept, 50, 10, 10),  // well connected: not a question
		node("iso", "Isolated", domain.EntityPerson, 3, 0, 0), // 3 records, no edges: the purest question
		node("thin", "Thin", domain.EntityTool, 1, 0, 1),      // one record, one edge
		node("none", "Nothing", domain.EntityPlace, 0, 0, 0),  // no records: never focal
	}
	plan := PlanDream(domain.RealmUser, nodes, 0)
	if len(plan.FocalPoints) != 3 {
		t.Fatalf("three focal points (the record-less entity is never focal): %+v", plan.FocalPoints)
	}
	// iso (3 records, 0 edges) leads by a wide margin; thin (1, 1) and hub (50, 20) are both
	// fully woven in (shortfall 0) and tie at zero — the ordering between them is the name.
	if plan.FocalPoints[0].Entity.ID != "iso" || plan.FocalPoints[0].Score < plan.FocalPoints[1].Score || plan.FocalPoints[1].Score != 0 || plan.FocalPoints[2].Score != 0 {
		t.Fatalf("the isolated entity leads; the woven-in ones score zero: %+v", plan.FocalPoints)
	}
	if focalScore(3, 0) <= focalScore(50, 20) {
		t.Fatal("isolation outweighs raw record count")
	}
	if got := PlanFocalPoints(nodes, 2); len(got) != 2 {
		t.Fatalf("the bound holds: %d", len(got))
	}
}

// The briefing: confident and recent first, bounded, every line its record.
func TestDreamBriefing(t *testing.T) {
	fp := FocalPoint{Entity: domain.Entity{ID: "e", Name: "India", Type: domain.EntityPlace}}
	recs := []domain.MemoryRecord{
		rec("a", "India manufactures solar modules", 0.5),
		rec("b", "India safeguarded agriculture", 0.9),
		rec("c", "superseded note", 0.99),
		rec("d", strings.Repeat("a", 300), 0.7),
	}
	recs[2].Status = domain.MemoryStatusSuperseded
	b := PlanBriefing(fp, recs, 3)
	if len(b.RecordIDs) != 3 {
		t.Fatalf("three records, the superseded one dropped before the cap: %+v", b)
	}
	if b.RecordIDs[0] != "b" || b.RecordIDs[1] != "d" || b.RecordIDs[2] != "a" { // 0.9, 0.7, 0.5; superseded (0.99) dropped
		t.Fatalf("confidence ranks: %+v", b.RecordIDs)
	}
	for _, l := range b.Lines {
		if len([]rune(l)) > 220 {
			t.Fatalf("lines are bounded: %d", len([]rune(l)))
		}
	}
	c := BriefingContent(b)
	if !stringsContains(c, "India (place): ") {
		t.Fatalf("the content names the entity and its type: %q", c)
	}
}

// The trigger: enough new material, by sessions or records.
func TestDreamTrigger(t *testing.T) {
	tr := DreamTrigger{MinSessions: 3, MinRecords: 30}
	if tr.Due(0, 0) || tr.Due(2, 29) {
		t.Fatal("not due before either bound")
	}
	if !tr.Due(3, 0) || !tr.Due(0, 30) {
		t.Fatal("due once either bound is met")
	}

	if (DreamTrigger{}).Due(100, 100) {
		t.Fatal("a disabled trigger is never due")
	}
}

// The dream itself: a briefing per focal point, derived (source dream), citing
// its evidence, a candidate until corroborated — and idempotent.
func TestDreamWritesIdempotentBriefings(t *testing.T) {
	bus := eventbus.New()
	s := &System{store: newFakeDriver(), bus: bus}
	ctx := context.Background()
	// An isolated entity (born through a batch) with three records: the purest focal point.
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "India", Type: "place"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "India is a country", Entities: []string{"India"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{
		{Kind: domain.MemoryKindFact, Content: "India manufactures solar modules", Entities: []string{"India"}, Confidence: f(0.9)},
		{Kind: domain.MemoryKindFact, Content: "India safeguarded agriculture in the trade deal", Entities: []string{"India"}},
		{Kind: domain.MemoryKindFact, Content: "India applies a 17% tariff on eligible goods", Entities: []string{"India"}, Confidence: f(0.7)},
	}, hostFor("d1")); err != nil {
		t.Fatal(err)
	}
	india, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "india", []string{domain.ScopeOperator})
	if !ok {
		t.Fatal("the entity exists")
	}
	// Upfront: it has three records mentioning it and no briefing. The dream's event
	// rides the realm's dream topic ("dream:<realm>", stable — the map can listen).
	sub := bus.Subscribe(ctx, "dream:user")
	out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{})
	if err != nil || out.Briefings != 1 || out.FocalPoints != 1 || out.Records != 4 { // the seed record plus the three
		t.Fatalf("one briefing over three records: %+v %v", out, err)
	}
	page, _ := s.storeSnapshot().RecordsMentioning(ctx, india.ID, 10, "", []string{domain.ScopeOperator})
	var briefing *domain.MemoryRecord
	n := 0
	for i := range page.Items {
		r := &page.Items[i]
		if r.Provenance.Source == domain.SourceDream {
			briefing = r
		}
		n++
	}
	if n != 5 || briefing == nil {
		t.Fatalf("the four originals plus one briefing: %d", n)
	}
	if briefing.Provenance.Source != domain.SourceDream || briefing.Provenance.AgentID != "dream" || briefing.Realm != domain.RealmUser || briefing.Confidence != 0.5 {
		t.Fatalf("derived: dream source, the realm, the base confidence: %+v", briefing.Provenance)
	}
	cited := 0
	for _, r := range page.Items {
		if r.ID != briefing.ID && containsStr(briefing.Tags, "evidence:"+r.ID) {
			cited++
		}
	}
	if !containsStr(briefing.Tags, "dream:briefing") || cited != 4 {
		t.Fatalf("tagged as a briefing, citing all four originals (%d): %v", cited, briefing.Tags)
	}
	select {
	case ev := <-sub.Events():
		p := ev.AlayaToolInvoked
		if p == nil || p.Tool != "dream" || len(p.AffectedIDs) != 1 || p.AffectedIDs[0] != "user" || p.Provenance == nil || p.Provenance.Source != domain.SourceDream {
			t.Fatalf("one dream event on the realm's topic, naming the realm, with the dream provenance: %+v", p)
		}
	default:
		t.Fatal("the dream emits its event on the realm's topic")
	}
	if briefing.Provenance.ExecutionID == "" {
		t.Fatal("each run's execution id is unique and recorded on the record")
	}
	// Idempotent: the realm did not change — nothing written.
	out, err = s.Dream(ctx, domain.RealmUser, DreamRunOptions{})
	if err != nil || out.Briefings != 0 {
		t.Fatalf("a re-run on an unchanged realm writes nothing: %+v %v", out, err)
	}
	// A new record changes the briefing: written again (the old one stays — derived records are never deleted).
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "India is the largest democracy", Entities: []string{"India"}, Confidence: f(0.95)}}, hostFor("d2")); err != nil {
		t.Fatal(err)
	}
	out, _ = s.Dream(ctx, domain.RealmUser, DreamRunOptions{})
	if out.Briefings != 1 {
		t.Fatalf("a changed realm writes a new briefing: %+v", out)
	}
	// Another realm is untouched by this dream.
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "A ward-only note", Entities: []string{"Codename"}}}, wardHost("d3", "market-watcher")); err != nil {
		t.Fatal(err)
	}
	out, _ = s.Dream(ctx, domain.RealmForWard("market-watcher"), DreamRunOptions{})
	if out.Briefings != 0 {
		t.Fatalf("no entity node exists for Codename (Remember resolves, it does not create): nothing to rehearse: %+v", out)
	}
}

func f(v float64) *float64 { return &v }

func stringsContains(s, sub string) bool { return strings.Contains(s, sub) }

// The trigger and the per-realm entry: due on new material, the daily cap,
// the marker recording what the dream saw.
func TestDreamRealmTriggerAndCap(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	pol := DefaultDreamPolicy
	pol.DailyCap = 1
	now := time.Now().UTC()
	// An empty realm is never due.
	if due, why := s.DreamDue(ctx, domain.RealmUser, pol, now); due || why != "empty realm" {
		t.Fatalf("empty: %v %q", due, why)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses pnpm", Entities: []string{"pnpm"}}}, hostFor("t1")); err != nil {
		t.Fatal(err)
	}
	if due, why := s.DreamDue(ctx, domain.RealmUser, pol, now); !due || why != "first dream" {
		t.Fatalf("a realm with a record is due for its first dream: %v %q", due, why)
	}
	out, why, err := s.DreamRealm(ctx, domain.RealmUser, pol, now)
	if err != nil || !strings.Contains(why, "dreamed") || out.Realm != domain.RealmUser {
		t.Fatalf("the first dream runs: %+v %q %v", out, why, err)
	}
	markers, _ := s.DistillationMarkers(ctx)
	m := markers["dream:user"]
	if m.Attempts != 1 || !strings.Contains(m.Reason, "records ·") || m.DeadLetter {
		t.Fatalf("the marker records the dream (today's count, the counts it saw): %+v", m)
	}
	// Not due again: nothing new, and the cap is reached for the day anyway.
	if due, why := s.DreamDue(ctx, domain.RealmUser, pol, now); due {
		t.Fatalf("nothing new: %v %q", due, why)
	}
	if _, why, _ := s.DreamRealm(ctx, domain.RealmUser, pol, now); !strings.Contains(why, "cap") && why != "nothing new" {
		t.Fatalf("not dreamed: %q", why)
	}
	// New material below the trigger: still not due.
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses vim", Entities: []string{"vim"}}}, hostFor("t2")); err != nil {
		t.Fatal(err)
	}
	if due, _ := s.DreamDue(ctx, domain.RealmUser, pol, now); due {
		t.Fatal("one new record is below the trigger")
	}
	// Enough new records: due — but the cap holds today; tomorrow it lifts.
	for i := 0; i < 30; i++ {
		if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: fmt.Sprintf("note %d", i)}}, hostFor("t3")); err != nil {
			t.Fatal(err)
		}
	}
	if due, why := s.DreamDue(ctx, domain.RealmUser, pol, now); due || why != "daily cap reached" {
		t.Fatalf("the cap holds within the day: %v %q", due, why)
	}
	tomorrow := now.Add(24 * time.Hour)
	if due, why := s.DreamDue(ctx, domain.RealmUser, pol, tomorrow); !due || why != "new material" {
		t.Fatalf("tomorrow the new material is due: %v %q", due, why)
	}
	if r, ss := parseDreamCounts("7 records · 3 sessions"); r != 7 || ss != 3 {
		t.Fatalf("the counts parse back: %d %d", r, ss)
	}
}

// The worker: a pass dreams every due realm once, and the realms come from
// the graph's by_realm stats.
func TestDreamWorkerPass(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	// A ward realm with a focal point (an isolated entity with records).
	if _, err := s.ApplyDistillation(ctx, "w1", DistillationExtraction{Entities: []DistillationEntity{{Name: "Codename", Type: "project"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "The codename project ships in March", Entities: []string{"Codename"}}}}, wardHost("w1", "market-watcher")); err != nil {
		t.Fatal(err)
	}
	var lines []string
	w := NewDreamWorker(s, DreamPolicy{Trigger: DefaultDreamTrigger, DailyCap: 3}, func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) })
	realms, err := w.Realms(ctx)
	if err != nil || len(realms) != 1 || realms[0] != string(domain.RealmForWard("market-watcher")) {
		t.Fatalf("one realm with records: %v %v", realms, err)
	}
	w.Pass(ctx)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "dream: ward:market-watcher: dreamed: 1 focal points, 1 briefings") || !strings.Contains(joined, "pass complete: 1 realm(s) dreamed") {
		t.Fatalf("the pass dreamed the due realm and said so: %s", joined)
	}
	w.Pass(ctx) // nothing new: silent
	if strings.Count(strings.Join(lines, "\n"), "pass complete") != 1 {
		t.Fatal("a pass with nothing due is quiet")
	}
}

// Rule 4: a dream that fails is work too, and it says so on the realm's topic.
// The failure here is a briefing write refused by the store; the emit runs on
// a context that outlives the request, so a caller that went away mid-dream
// (the route's r.Context()) cannot silence it either.
func TestFailedDreamEmitsItsFailure(t *testing.T) {
	bus := eventbus.New()
	s := &System{store: newFakeDriver(), bus: bus}
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "India", Type: "place"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "India is a country", Entities: []string{"India"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{
		{Kind: domain.MemoryKindFact, Content: "India manufactures solar modules", Entities: []string{"India"}},
		{Kind: domain.MemoryKindFact, Content: "India safeguarded agriculture in the trade deal", Entities: []string{"India"}},
		{Kind: domain.MemoryKindFact, Content: "India applies a 17% tariff on eligible goods", Entities: []string{"India"}},
	}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	sub := bus.Subscribe(ctx, "dream:user")
	s.store.(*fakeDriver).failNextWrite = true // the briefing's write is refused
	if _, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{}); err == nil {
		t.Fatal("a refused write fails the dream")
	}
	select {
	case ev := <-sub.Events():
		p := ev.AlayaToolInvoked
		if p == nil || p.Tool != "dream" || p.Outcome != "error" || len(p.AffectedIDs) != 1 || p.AffectedIDs[0] != "user" || p.Provenance == nil || p.Provenance.Source != domain.SourceDream {
			t.Fatalf("the failure is emitted on the realm's topic: %+v", p)
		}
	default:
		t.Fatal("a failed dream must not be silent")
	}
}

// The dream's idempotency is by EVIDENCE, not by text (a real store held one entity
// briefed twice from the identical eight records, 0.9997 alike): the same evidence is a
// repeat, and new evidence EXTENDS the entity's one briefing — a revision, the old one
// superseded, so an entity carries one current briefing and its history.
func TestDreamBriefingIsIdempotentByEvidenceAndExtendsWithNewEvidence(t *testing.T) {
	bus := eventbus.New()
	s := &System{store: newFakeDriver(), bus: bus}
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "India", Type: "place"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "India is a country", Entities: []string{"India"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	remember := func(content string) {
		t.Helper()
		if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: content, Entities: []string{"India"}}}, hostFor("seed")); err != nil {
			t.Fatal(err)
		}
	}
	remember("India manufactures solar modules")
	remember("India safeguarded agriculture in the trade deal")
	remember("India applies a 17% tariff on eligible goods")
	briefings := func() (active, superseded int, cites int) {
		page, _ := s.storeSnapshot().RecordsMentioning(ctx, EntityIDForName("india"), 100, "", []string{domain.ScopeOperator})
		for _, r := range page.Items {
			if r.Provenance.Source != domain.SourceDream {
				continue
			}
			if r.Status == domain.MemoryStatusActive {
				active++
				for _, tag := range r.Tags {
					if strings.HasPrefix(tag, "evidence:") {
						cites++
					}
				}
			} else {
				superseded++
			}
		}
		return
	}
	first, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{})
	if err != nil || first.Briefings != 1 {
		t.Fatalf("the first dream briefs India once: %+v %v", first, err)
	}
	if a, _, c := briefings(); a != 1 || c != 4 {
		t.Fatalf("one active briefing citing the four records: active=%d cites=%d", a, c)
	}
	page, _ := s.storeSnapshot().RecordsMentioning(ctx, EntityIDForName("india"), 100, "", []string{domain.ScopeOperator})
	var firstID string
	for _, r := range page.Items {
		if r.Provenance.Source == domain.SourceDream && r.Status == domain.MemoryStatusActive {
			firstID = r.ID
		}
	}
	// New evidence: the briefing is extended, not duplicated.
	remember("India builds the world's largest renewable park in Gujarat")
	second, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{})
	if err != nil || second.Briefings != 1 {
		t.Fatalf("the second dream extends the briefing: %+v %v", second, err)
	}
	if a, _, c := briefings(); a != 1 || c != 5 {
		t.Fatalf("one current briefing citing five: active=%d cites=%d", a, c)
	}
	if old, err := s.storeSnapshot().GetRecord(ctx, firstID); err != nil || old.Status != domain.MemoryStatusSuperseded {
		t.Fatalf("the first briefing is superseded, kept: %+v %v", old, err)
	}
	// Nothing new: nothing written, nothing revised.
	third, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{})
	if err != nil || third.Briefings != 0 {
		t.Fatalf("an unchanged realm writes nothing: %+v %v", third, err)
	}
	if a, _, c := briefings(); a != 1 || c != 5 {
		t.Fatalf("unchanged: active=%d cites=%d", a, c)
	}
}

// The store as the old text comparison left it: ONE entity with TWO active briefings from
// the same evidence (a real store had dozens, 0.9997 alike). The dream folds them — the
// newest is revised to the current evidence, the others are removed (never a record the
// user or the distiller wrote), one event names them, and the outcome counts them.
func TestDreamFoldsTheDuplicateBriefingsItWroteBefore(t *testing.T) {
	bus := eventbus.New()
	s := &System{store: newFakeDriver(), bus: bus}
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "India", Type: "place"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "India is a country", Entities: []string{"India"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"India manufactures solar modules", "India safeguarded agriculture in the trade deal"} {
		if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: c, Entities: []string{"India"}}}, hostFor("seed")); err != nil {
			t.Fatal(err)
		}
	}
	dream := domain.AlayaHostContext{Source: domain.SourceDream, AgentID: "dream", Realm: domain.RealmUser, SessionID: "dream:user", ExecutionID: "e1"}
	if _, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{}); err != nil {
		t.Fatal(err)
	}
	india := EntityIDForName("india")
	page, _ := s.storeSnapshot().RecordsMentioning(ctx, india, 100, "", []string{domain.ScopeOperator})
	var first domain.MemoryRecord
	for _, r := range page.Items {
		if r.Provenance.Source == domain.SourceDream && r.Status == domain.MemoryStatusActive {
			first = r
		}
	}
	if first.ID == "" {
		t.Fatal("the first dream briefed India")
	}
	// The duplicate, as the old path wrote it: the same evidence, a hair different in text.
	twin := strings.Replace(first.Content, "India", "Bharat", 1) // a different wording, the same evidence
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindObservation, Subject: "user", Content: twin, Tags: first.Tags, Entities: []string{india}}}, dream); err != nil {
		t.Fatal(err)
	}
	if got := s.briefingsFor(ctx, india); len(got) != 2 {
		t.Fatalf("the pre-fix state: two active briefings, got %d", len(got))
	}
	sub := bus.Subscribe(ctx, "dream:user")
	out, err := s.Dream(ctx, domain.RealmUser, DreamRunOptions{})
	if err != nil || out.Briefings != 1 || out.Consolidated != 1 {
		t.Fatalf("the dream folds the duplicate into one briefing: %+v %v", out, err)
	}
	got := s.briefingsFor(ctx, india)
	if len(got) != 1 || got[0].ID == first.ID {
		t.Fatalf("one current briefing, a revision: %+v", got)
	}
	if !covers(evidenceOf(&got[0]), []string{first.Tags[2][len("evidence:"):], first.Tags[3][len("evidence:"):], first.Tags[4][len("evidence:"):]}) {
		t.Fatalf("the revision cites the evidence: %v", got[0].Tags)
	}
	if _, err := s.storeSnapshot().GetRecord(ctx, first.ID); err == nil {
		t.Fatal("the duplicate is removed, not left active")
	}
	select {
	case ev := <-sub.Events():
		if p := ev.AlayaToolInvoked; p == nil || p.Tool != ToolDreamConsolidate || len(p.AffectedIDs) != 1 || p.AffectedIDs[0] != first.ID {
			t.Fatalf("one dream_consolidate event naming the removed briefing: %+v", p)
		}
	default:
		t.Fatal("the fold emits its event")
	}
	// The user's and the distiller's records are untouched.
	recs, _ := s.storeSnapshot().ListRecords(ctx, domain.HistoryRequest{Limit: 50, Scopes: []string{domain.ScopeOperator}})
	active := 0
	for _, r := range recs.Items {
		if r.Status == domain.MemoryStatusActive && r.Provenance.Source != domain.SourceDream {
			active++
		}
	}
	if active != 3 {
		t.Fatalf("the three first-hand records are all still active: %d", active)
	}
}

// The worker asks every realm that holds a RECORD — what a dream reads — not only
// realms with an entity of their own. Before the realm migration every entity was
// `legacy`, so two live realms with records and no entity (ward:deep-researcher,
// ward:project-notes) were due for a first dream forever and never asked.
func TestDreamWorkerAsksARealmWithRecordsButNoEntityOfItsOwn(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	quiet := domain.RealmForWard("quiet")
	// Records in a ward realm that names no entity: the records' realm is the ward's.
	host := domain.AlayaHostContext{Source: domain.SourceDistiller, SessionID: "q1", AgentID: "distiller", Realm: quiet}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "The quiet ward keeps its notes in NOTES.md"}}, host); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "The quiet ward reviews its notes every Friday"}}, host); err != nil {
		t.Fatal(err)
	}
	g, _ := s.GraphView(ctx, 0, false, []string{domain.ScopeOperator})
	if _, hasEntity := g.Stats.ByRealm[string(quiet)]; hasEntity {
		t.Fatal("fixture: the realm has no entity of its own")
	}
	var lines []string
	w := NewDreamWorker(s, DreamPolicy{Trigger: DefaultDreamTrigger, DailyCap: 3}, func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) })
	realms, err := w.Realms(ctx)
	if err != nil || len(realms) != 1 || realms[0] != string(quiet) {
		t.Fatalf("the realm with records is asked, entity or not: %v %v", realms, err)
	}
	w.Pass(ctx)
	if joined := strings.Join(lines, "\n"); !strings.Contains(joined, "dream: ward:quiet: dreamed") {
		t.Fatalf("its first dream runs: %s", joined)
	}
	markers, _ := s.DistillationMarkers(ctx)
	if m, ok := markers["dream:ward:quiet"]; !ok || m.Attempts != 1 {
		t.Fatalf("the dream is marked, so it is not dreamed again today: %+v %v", m, ok)
	}
}
