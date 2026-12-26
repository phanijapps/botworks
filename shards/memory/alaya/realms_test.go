package alaya

import (
	"context"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

// R1 — realms. Every test here runs against the fake driver AND, under
// ALAYA_DRIVER=ladybug, the real one (newTestSystem picks).

func wardHost(session, ward string) domain.AlayaHostContext {
	h := hostFor(session)
	h.Realm = domain.RealmForWard(ward)
	return h
}

func contentsOf(page domain.Page[domain.RecallHit]) string {
	out := make([]string, 0, len(page.Items))
	for _, h := range page.Items {
		out = append(out, h.Record.Content)
	}
	return strings.Join(out, "|")
}

func TestRealmsVectorRecall(t *testing.T) {
	s := newTestSystem(t)
	ctx := t.Context()
	saved, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "ward-only fact"}}, wardHost("private", "markets"))
	if err != nil {
		t.Fatal(err)
	}
	vector := make([]float64, 384)
	vector[0] = 1
	if err := s.SetRecordEmbeddings(ctx, []domain.RecordEmbedding{{RecordID: saved[0].Record.ID, Embedding: vector}}); err != nil {
		t.Fatal(err)
	}
	host := domain.AlayaHostContext{QueryEmbedding: vector}
	req := domain.RecallRequest{Query: "unrelated text", Limit: 6}
	page, err := s.Recall(ctx, req, host)
	if err != nil || len(page.Items) != 0 {
		t.Fatal("vector escaped its realm", err)
	}
	req.Scopes = []string{string(saved[0].Record.Realm)}
	page, err = s.Recall(ctx, req, host)
	if err != nil || len(page.Items) != 1 {
		t.Fatal("authorized vector unavailable", err)
	}
}

func TestRealmsScopeEveryRead(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	user := wardHost("s-user", "")
	wardA := wardHost("s-a", "market-watcher")
	wardB := wardHost("s-b", "pixelforge")
	legacy := wardHost("s-old", "")
	legacy.Realm = domain.RealmLegacy
	for _, w := range []struct {
		host domain.AlayaHostContext
		text string
	}{{user, "Prefers concise answers"}, {wardA, "Ridge regression weights the season forecast"}, {wardB, "Image models are tuned locally on one GPU"}, {legacy, "Module pricing under the new scheme"}} {
		if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: w.text}}, w.host); err != nil {
			t.Fatal(err)
		}
	}
	// One query per realm's record (the fake's keyword lane is whole-query
	// containment): a scope sees the ones it may and no others.
	sees := func(scopes []string, needle string) bool {
		page, err := s.Recall(ctx, domain.RecallRequest{Query: needle, Limit: 20, Scopes: scopes}, domain.AlayaHostContext{})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(contentsOf(page), needle)
	}
	for _, tc := range []struct {
		scopes                         []string
		user, forecast, image, pricing bool
	}{{nil, true, false, false, false}, {domain.ScopesForWard("market-watcher"), true, true, false, false},
		{domain.ScopesForWard("pixelforge"), true, false, true, false}, {[]string{domain.ScopeOperator}, true, true, true, true}} {
		if got := []bool{sees(tc.scopes, "concise answers"), sees(tc.scopes, "season forecast"), sees(tc.scopes, "tuned locally"), sees(tc.scopes, "new scheme")}; got[0] != tc.user || got[1] != tc.forecast || got[2] != tc.image || got[3] != tc.pricing {
			t.Fatalf("scopes %v: user=%v forecast=%v image=%v pricing=%v (want %v %v %v %v)", tc.scopes, got[0], got[1], got[2], got[3], tc.user, tc.forecast, tc.image, tc.pricing)
		}
	}
	// History honours the same rule.
	h, _ := s.History(ctx, domain.HistoryRequest{Limit: 50})
	if strings.Contains(recordContents(h.Items), "season forecast") {
		t.Fatal("history with no scope reads the user's model only")
	}
	h, _ = s.History(ctx, domain.HistoryRequest{Limit: 50, Scopes: []string{domain.ScopeOperator}})
	if len(h.Items) != 4 {
		t.Fatalf("the operator's history sees all four: %d", len(h.Items))
	}
}

func recordContents(recs []domain.MemoryRecord) string {
	out := make([]string, 0, len(recs))
	for _, r := range recs {
		out = append(out, r.Content)
	}
	return strings.Join(out, "|")
}

func TestRealmsDedupIsPerRealmAndSubjectIsClosed(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	obs := []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses pnpm as the package manager"}}
	if _, err := s.Remember(ctx, obs, wardHost("u1", "")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, obs, wardHost("a1", "market-watcher")); err != nil {
		t.Fatal(err)
	} // the same words in another realm are a NEW record
	res, err := s.Remember(ctx, obs, wardHost("u2", ""))
	if err != nil || len(res) != 1 || res[0].Disposition != domain.DispositionMerged {
		t.Fatalf("the same words in the SAME realm converge: %+v %v", res, err)
	}
	page, _ := s.History(ctx, domain.HistoryRequest{Limit: 50, Scopes: []string{domain.ScopeOperator}})
	n := 0
	for _, r := range page.Items {
		if r.Content == "Uses pnpm as the package manager" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("one record per realm: %d", n)
	}
	// A free-text subject is a topic, not a subject (R1).
	r, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Subject: "Oil bonds", Content: "Oil bonds were issued 2015"}}, wardHost("u3", ""))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := s.storeSnapshot().GetRecord(ctx, r[0].Record.ID)
	if err != nil || rec.Subject != "user" || !containsStr(rec.Tags, "topic:Oil bonds") {
		t.Fatalf("subject closed, the topic kept as a tag: %+v %v", rec, err)
	}
}

func TestRealmsEntitiesAreVocabularyUnlessPrivate(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	// Ward A asserts NVIDIA; ward B asserts it too — ONE entity, visible in both.
	for _, w := range []string{"market-watcher", "pixelforge"} {
		if _, err := s.ApplyDistillation(ctx, "s-"+w, DistillationExtraction{
			Entities:     []DistillationEntity{{Name: "NVIDIA", Type: "organization"}},
			Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "NVIDIA makes GPUs (" + w + ")", Entities: []string{"NVIDIA"}}},
		}, wardHost("s-"+w, w)); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.FindEntities(ctx, domain.EntitySearchRequest{Prefix: "nvidia", Scopes: []string{domain.ScopeOperator}})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("one NVIDIA: %+v %v", page, err)
	}
	nv := page.Items[0]
	if len(nv.VisibleIn) != 2 || !containsR(nv.VisibleIn, "ward:market-watcher") || !containsR(nv.VisibleIn, "ward:pixelforge") {
		t.Fatalf("visible in every realm that asserted it: %+v", nv)
	}
	// Both wards resolve it by name — and so does chat.
	for _, host := range []domain.AlayaHostContext{wardHost("x", "market-watcher"), wardHost("x", "pixelforge"), wardHost("x", "")} {
		if e, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "nvidia", domain.ReadScopes(host)); !ok || e.ID != nv.ID {
			t.Fatalf("vocabulary resolves everywhere: %v %v", e, ok)
		}
	}
	// Made private: only its realms see it.
	fake, isFake := s.storeSnapshot().(*fakeDriver)
	if !isFake {
		t.Skip("the private flag is set through the fake store here; the clause itself is proven by the domain tests and the Ladybug suite's scope test")
	}
	fake.mu.Lock()
	fake.entities[nv.ID].Private = true
	fake.mu.Unlock()
	if _, ok, _ := fake.ResolveEntity(ctx, "nvidia", domain.ReadScopes(wardHost("x", ""))); ok {
		t.Fatal("a private entity is invisible to chat")
	}
	if e, ok, _ := fake.ResolveEntity(ctx, "nvidia", domain.ReadScopes(wardHost("x", "pixelforge"))); !ok || e.ID != nv.ID {
		t.Fatal("a private entity is visible in a realm it is visible in")
	}
	// The graph reads: About and the neighbourhood honour the scopes.
	d, err := s.About(ctx, domain.ExploreRequest{Target: "nvidia", Scopes: domain.ReadScopes(wardHost("x", ""))})
	if err != nil || d.Entity != nil {
		t.Fatalf("chat's About does not find a private entity: %+v %v", d, err)
	}
	d, err = s.About(ctx, domain.ExploreRequest{Target: "nvidia", Scopes: domain.ReadScopes(wardHost("x", "pixelforge"))})
	if err != nil || d.Entity == nil || len(d.Records.Items) != 1 || !strings.Contains(d.Records.Items[0].Content, "pixelforge") {
		t.Fatalf("ward B's About sees the entity and only its realm's records: %+v %v", d, err)
	}
}

func containsR(xs []domain.MemoryRealm, x domain.MemoryRealm) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// An agent cannot choose its own scope: the read tools stamp the run's.
func TestRealmsAgentCannotChooseScopes(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Legacy pricing detail"}}, wardHost("old", "")); err != nil {
		t.Fatal(err)
	}
	// A row in the legacy realm, invisible to every default scope.
	fake, isFake := s.storeSnapshot().(*fakeDriver)
	if !isFake {
		t.Skip("moves a row into the legacy realm through the fake store")
	}
	for _, r := range fake.records {
		r.Realm = domain.RealmLegacy
	}
	wardA := wardHost("run-1", "market-watcher")
	out, err := s.Dispatch(ctx, ToolRecall, []byte(`{"query": "Legacy pricing", "scopes": ["operator"]}`), wardA)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "Legacy") {
		t.Fatalf("an agent passing scopes cannot escalate: %s", out)
	}
}

// The backfill rule (fake driver: rows seeded with no realm).
func TestBackfillRealmsRule(t *testing.T) {
	s := newTestSystem(t)
	if _, ok := s.storeSnapshot().(*fakeDriver); !ok {
		t.Skip("seeds pre-realm rows directly into the fake store")
	}
	fake := s.storeSnapshot().(*fakeDriver)
	ctx := context.Background()
	// A ward session the root knows, one it does not, a no-session row.
	base := time.Now().Add(-2 * time.Hour)
	seed := func(id, session string, ents []string, age time.Duration) {
		fake.records[id] = &domain.MemoryRecord{ID: id, Kind: domain.MemoryKindFact, Status: domain.MemoryStatusActive, Content: id, CreatedAt: base.Add(age),
			Provenance: domain.MemoryProvenance{Source: domain.SourceDistiller, SessionID: session}, Entities: ents}
	}
	seed("rec-ward", "s-known", []string{"ent_x"}, 0) // the EARLIEST reference decides the birth realm
	seed("rec-gone", "s-gone", []string{"ent_x", "ent_y"}, time.Hour)
	seed("rec-index", "", nil, time.Minute)
	seed("rec-old", "s-known-2", []string{"ent_y"}, 2*time.Hour)
	fake.entities["ent_x"] = &domain.Entity{ID: "ent_x", Name: "x", NormalizedName: "x"}
	fake.entities["ent_y"] = &domain.Entity{ID: "ent_y", Name: "y", NormalizedName: "y"}
	fake.entities["ent_lone"] = &domain.Entity{ID: "ent_lone", Name: "lone", NormalizedName: "lone"}
	fake.relationships["r1"] = &domain.Relationship{ID: "r1", From: "ent_x", To: "ent_y", Type: "uses", Provenance: domain.MemoryProvenance{SessionID: "s-gone"}, CreatedAt: base.Add(90 * time.Minute)}
	counts, err := s.BackfillRealms(ctx, func(sessionID string) (string, bool) {
		switch sessionID {
		case "s-known", "s-known-2":
			return "market-watcher", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	if counts.Records != 4 || counts.Relationships != 1 || counts.Entities != 3 {
		t.Fatalf("counts: %+v", counts)
	}
	got := func(id string) domain.MemoryRealm { return fake.records[id].Realm }
	if got("rec-ward") != "ward:market-watcher" || got("rec-gone") != domain.RealmLegacy || got("rec-index") != domain.RealmUser || got("rec-old") != "ward:market-watcher" {
		t.Fatalf("records: %q %q %q %q", got("rec-ward"), got("rec-gone"), got("rec-index"), got("rec-old"))
	}
	if fake.relationships["r1"].Realm != domain.RealmLegacy {
		t.Fatalf("an edge from a gone session is legacy: %q", fake.relationships["r1"].Realm)
	}
	// ent_x: referenced by rec-ward (first) and rec-gone → born in the ward, visible in ward + legacy.
	if e := fake.entities["ent_x"]; e.Realm != "ward:market-watcher" || !containsR(e.VisibleIn, domain.RealmLegacy) || len(e.VisibleIn) != 2 {
		t.Fatalf("ent_x: %+v", e)
	}
	if e := fake.entities["ent_lone"]; e.Realm != domain.RealmLegacy {
		t.Fatalf("an entity with no reference left is legacy: %+v", e)
	}
	// Idempotent.
	again, err := s.BackfillRealms(ctx, func(string) (string, bool) { return "", false })
	if err != nil || again.Records+again.Relationships+again.Entities != 0 {
		t.Fatalf("a second run finds nothing: %+v %v", again, err)
	}
}
