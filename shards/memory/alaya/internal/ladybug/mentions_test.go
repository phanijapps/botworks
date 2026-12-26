package ladybug

import (
	"context"
	"testing"
	"time"

	"zbot/zh/domain"
)

// Q2 + C2 on the real driver: Mentions are written beside the array and
// backfilled at open for rows that predate them; the read walks the index;
// the index tombstones are pruned with their contributions.
func TestMentionsWrittenBackfilledAndTombstonesPruned(t *testing.T) {
	requireLadybug(t)
	dir := t.TempDir()
	d, err := Open(dir, 384)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	if _, err := d.UpsertEntityByName(ctx, "pnpm", domain.EntityTool, domain.EntityTool, nil, nil, now); err != nil {
		t.Fatal(err)
	}
	p, _, _ := d.ResolveEntity(ctx, "pnpm", nil)
	mk := func(id, kind string, status domain.MemoryStatus, ents []string) {
		rec := &domain.MemoryRecord{ID: id, Kind: domain.MemoryKind(kind), Subject: "user", Content: id, Status: status, Confidence: 0.5, Entities: ents, Provenance: domain.MemoryProvenance{Source: domain.SourceAgent}, MentionCount: 1, CreatedAt: now, UpdatedAt: now}
		if err := d.ApplyObservations(ctx, []domain.ObservationOp{{Create: rec, Contribution: &domain.MemoryContribution{RecordID: id, Source: domain.SourceAgent, ContentHash: "h-" + id, CreatedAt: now}}}); err != nil {
			t.Fatal(err)
		}
	}
	mk("r1", "fact", domain.MemoryStatusActive, []string{p.ID})
	if page, err := d.RecordsMentioning(ctx, p.ID, 10, "", nil); err != nil || len(page.Items) != 1 {
		t.Fatalf("the read walks the Mentions index: %+v %v", page, err)
	}
	// A superseded index row (the boot rewrite's tombstone) with its contribution and mention.
	mk("idx-old", "resource_skill", domain.MemoryStatusSuperseded, []string{p.ID})
	// A superseded NON-index row stays (history is the operator's).
	mk("fact-old", "fact", domain.MemoryStatusSuperseded, nil)
	// Simulate a row that predates Mentions: the edge is removed; the next open backfills it.
	if err := d.exec(ctx, `MATCH (m:Memory {id: 'r1'})-[x:Mentions]->() DELETE x`, nil); err != nil {
		t.Fatal(err)
	}
	if page, _ := d.RecordsMentioning(ctx, p.ID, 10, "", nil); len(page.Items) != 0 { // r1's edge is gone; the superseded row never shows (active only)
		t.Fatalf("r1's edge is gone: %d", len(page.Items))
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d, err = Open(dir, 384)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if page, err := d.RecordsMentioning(ctx, p.ID, 10, "", nil); err != nil || len(page.Items) != 1 || page.Items[0].ID != "r1" {
		t.Fatalf("the open backfilled the missing edge: %+v %v", page, err)
	}
	// The prune: tombstones go with their contributions; the superseded fact stays.
	n, err := d.PruneSupersededResourceRows(ctx)
	if err != nil || n != 1 {
		t.Fatalf("one tombstone pruned: %d %v", n, err)
	}
	if _, err := d.GetRecord(ctx, "idx-old"); err == nil {
		t.Fatal("the tombstone is gone")
	}
	if _, err := d.GetRecord(ctx, "fact-old"); err != nil {
		t.Fatalf("the superseded fact stays: %v", err)
	}
	if rows, err := d.queryRows(ctx, `MATCH (c:Contribution {record_id: 'idx-old'}) RETURN c.id`, nil); err != nil || len(rows) != 0 {
		t.Fatalf("its contribution went too: %v %v", rows, err)
	}
	if page, _ := d.RecordsMentioning(ctx, p.ID, 10, "", nil); len(page.Items) != 1 {
		t.Fatalf("its mention went too: %d", len(page.Items))
	}
}
