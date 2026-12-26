package alaya

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"zbot/zh/domain"
)

// BrowseRecall is the agent's recall for the same args and limit — minus
// the resource-index kinds the tool path drops too (memory-browse D-MB2).
func TestBrowseRecallMatchesTheToolMinusResourceKinds(t *testing.T) {
	if os.Getenv("ALAYA_DRIVER") == "ladybug" {
		t.Skip("the resource-index record is planted in the fake's store (the daemon's index writes it through its own path)")
	}
	s := newTestSystem(t)
	ctx := context.Background()
	host := hostFor("sess-r")
	if _, err := s.ApplyDistillation(ctx, "sess-r", DistillationExtraction{
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses pnpm as the package manager", Tags: []string{"user.tooling"}}}}, host); err != nil {
		t.Fatal(err)
	}
	// a resource-index record, as the daemon's index writes it
	f := s.store.(*fakeDriver)
	f.mu.Lock()
	f.records["mem_res"] = &domain.MemoryRecord{ID: "mem_res", Realm: domain.RealmUser, Kind: domain.MemoryKindResourceSkill, Subject: "resource", Content: "pnpm package manager skill", Status: domain.MemoryStatusActive, Provenance: domain.MemoryProvenance{Source: domain.SourceAgent}}
	f.mu.Unlock()

	// a graph-lane candidate: a record linked to an entity, found through the entity filter
	if _, err := s.ApplyDistillation(ctx, "sess-r2", DistillationExtraction{
		Entities:     []DistillationEntity{{Name: "Acme", Type: "organization"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme standardised on one package manager", Entities: []string{"Acme"}}}}, host); err != nil {
		t.Fatal(err)
	}
	// the graph lane is "entities named in the query" (recallpipe Lane 3): the query names Acme
	for _, req := range []domain.RecallRequest{{Query: "package manager", Limit: 10}, {Query: "Acme standardised", Limit: 10}} {
		toolPage, err := s.Recall(ctx, req, host)
		if err != nil {
			t.Fatal(err)
		}
		toolPage.Items = dropResourceHits(toolPage.Items) // the agent's Dispatch drops them too
		browsePage, err := s.BrowseRecall(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if len(browsePage.Items) == 0 || len(browsePage.Items) != len(toolPage.Items) {
			t.Fatalf("browse and tool agree on count for %+v: %d vs %d", req, len(browsePage.Items), len(toolPage.Items))
		}
		sawGraph := false
		for i := range toolPage.Items {
			if toolPage.Items[i].Record.ID != browsePage.Items[i].Record.ID || toolPage.Items[i].Score != browsePage.Items[i].Score {
				t.Fatalf("browse and tool agree on ranking for %+v: %+v vs %+v", req, toolPage.Items[i], browsePage.Items[i])
			}
			for _, l := range browsePage.Items[i].Lanes {
				if l == domain.LaneGraph {
					sawGraph = true
				}
			}
		}
		if req.Query == "Acme standardised" && !sawGraph {
			t.Fatalf("the entity filter finds its record through the graph lane: %+v", browsePage.Items)
		}
	}
	req := domain.RecallRequest{Query: "package manager", Limit: 10}
	toolPage, err := s.Recall(ctx, req, host)
	if err != nil {
		t.Fatal(err)
	}
	// the raw recall sees the resource record too; the browse read drops it (as the tool's Dispatch does)
	rawHas := false
	factID := ""
	for _, h := range toolPage.Items {
		if h.Record.ID == "mem_res" {
			rawHas = true
		} else if factID == "" {
			factID = h.Record.ID // the first non-resource hit
		}
	}
	browse, err := s.BrowseRecall(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !rawHas || len(browse.Items) != len(toolPage.Items)-1 || len(browse.Items) == 0 || browse.Items[0].Record.ID != factID {
		t.Fatalf("browse = tool minus resource kinds: %d vs %d (raw has resource: %v); first %s vs %s", len(browse.Items), len(toolPage.Items), rawHas, browse.Items[0].Record.ID, factID)
	}
	for _, h := range browse.Items {
		if h.Record.Kind.IsResourceKind() {
			t.Fatalf("a resource-index record surfaced: %+v", h.Record)
		}
	}
}

// BrowseHistory walks the chain both ways from any revision, oldest first,
// bounds at BrowseHistoryMax, and reads a reserved anchor as unknown.
func TestBrowseHistoryWalksBothWays(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	host := hostFor("sess-h")
	res, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses npm"}}, host)
	if err != nil || len(res) != 1 {
		t.Fatalf("remember: %v %+v", err, res)
	}
	first := res[0].Record.ID
	cur := first
	for i := 0; i < 2; i++ {
		rec, err := s.Revise(ctx, domain.ReviseRequest{Supersedes: cur, Content: fmt.Sprintf("Uses pnpm (revision %d)", i+1)}, host)
		if err != nil {
			t.Fatal(err)
		}
		cur = rec.ID
	}
	chain, truncated, found, err := s.BrowseHistory(ctx, cur) // from the latest
	if err != nil || !found || truncated || len(chain) != 3 {
		t.Fatalf("from the latest: %v %v %v %+v", truncated, found, err, chain)
	}
	if chain[0].ID != first || chain[2].ID != cur || chain[1].Supersedes != first || chain[1].SupersededBy != cur {
		t.Fatalf("oldest first with both pointers: %+v", chain)
	}
	// from the middle revision: the same chain
	chainM, _, foundM, err := s.BrowseHistory(ctx, chain[1].ID)
	if err != nil || !foundM || len(chainM) != 3 || chainM[0].ID != first {
		t.Fatalf("from the middle: %v %v %v %+v", foundM, err, truncated, chainM)
	}
	// unknown and reserved anchors
	if _, _, found, err := s.BrowseHistory(ctx, "mem_nope"); err != nil || found {
		t.Fatalf("unknown anchor reads as unknown: %v %v", found, err)
	}
	if f, ok := s.store.(*fakeDriver); ok { // a reserved anchor, planted in the fake's store
		f.mu.Lock()
		f.records["mem_res"] = &domain.MemoryRecord{ID: "mem_res", Realm: domain.RealmUser, Kind: domain.MemoryKindResourceSkill, Subject: "resource", Content: "x", Status: domain.MemoryStatusActive, Provenance: domain.MemoryProvenance{Source: domain.SourceAgent}}
		f.mu.Unlock()
		if _, _, found, _ := s.BrowseHistory(ctx, "mem_res"); found {
			t.Fatal("a reserved anchor reads as unknown")
		}
	}
	// the bound: exactly BrowseHistoryMax links fit whole (not truncated); one more
	// is cut and says so — from the oldest, the middle and the newest anchor alike
	res2, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses yarn"}}, host)
	if err != nil || len(res2) != 1 {
		t.Fatalf("remember: %v %+v", err, res2)
	}
	first2 := res2[0].Record.ID
	ids := []string{first2}
	for i := 0; i < BrowseHistoryMax-1; i++ { // exactly 20 records in the chain
		rec, err := s.Revise(ctx, domain.ReviseRequest{Supersedes: ids[len(ids)-1], Content: fmt.Sprintf("revision %d", i)}, host)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, rec.ID)
	}
	for _, anchor := range []string{ids[0], ids[BrowseHistoryMax/2], ids[len(ids)-1]} {
		chain, truncated, found, err := s.BrowseHistory(ctx, anchor)
		if err != nil || !found || truncated || len(chain) != BrowseHistoryMax || chain[0].ID != ids[0] || chain[len(chain)-1].ID != ids[len(ids)-1] {
			t.Fatalf("exactly %d from %s: %d items truncated=%v err=%v", BrowseHistoryMax, anchor[:8], len(chain), truncated, err)
		}
	}
	// one more correction: the chain is 21 — every anchor sees 20 and `truncated`
	rec, err := s.Revise(ctx, domain.ReviseRequest{Supersedes: ids[len(ids)-1], Content: "one too many"}, host)
	if err != nil {
		t.Fatal(err)
	}
	tip := rec.ID
	for _, anchor := range []string{ids[0], ids[9], ids[19], tip} { // #1, #10, #20 (a full backward walk — the forward end AT the anchor), #21
		chain, truncated, found, err := s.BrowseHistory(ctx, anchor)
		if err != nil || !found || !truncated || len(chain) != BrowseHistoryMax {
			t.Fatalf("over the bound from %s: %d items truncated=%v err=%v", anchor[:8], len(chain), truncated, err)
		}
	}
}

// BrowseAbout drops the resource-index kinds from the dossier's records.
func TestBrowseAboutDropsResourceKinds(t *testing.T) {
	if os.Getenv("ALAYA_DRIVER") == "ladybug" {
		t.Skip("the resource-index record is planted in the fake's store")
	}
	s := newTestSystem(t)
	ctx := context.Background()
	host := hostFor("sess-a")
	if _, err := s.ApplyDistillation(ctx, "sess-a", DistillationExtraction{
		Entities:     []DistillationEntity{{Name: "pnpm", Type: "tool"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses pnpm", Entities: []string{"pnpm"}}}}, host); err != nil {
		t.Fatal(err)
	}
	e, _, _ := s.store.ResolveEntity(ctx, "pnpm", nil)
	f := s.store.(*fakeDriver)
	f.mu.Lock()
	f.records["mem_res2"] = &domain.MemoryRecord{ID: "mem_res2", Realm: domain.RealmUser, Kind: domain.MemoryKindResourceMCPTool, Subject: "resource", Content: "pnpm", Status: domain.MemoryStatusActive, Entities: []string{e.ID}, Provenance: domain.MemoryProvenance{Source: domain.SourceAgent}, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	f.mu.Unlock()
	d, err := s.BrowseAbout(ctx, domain.ExploreRequest{Target: "pnpm", Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if d.Entity == nil || d.Entity.ID != e.ID {
		t.Fatalf("the anchor resolves: %+v", d.Entity)
	}
	for _, r := range d.Records.Items {
		if r.Kind.IsResourceKind() {
			t.Fatalf("a resource-index record surfaced in the dossier: %+v", r)
		}
	}
	if len(d.Records.Items) != 1 {
		t.Fatalf("the distilled fact remains: %+v", d.Records.Items)
	}
}
