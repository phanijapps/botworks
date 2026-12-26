package ladybug

// The relationship LEDGER's transactional honesty, proven unfiltered in the
// driver's own package: a batch whose edge fails leaves no unit (and no
// edge, entity or marker) behind; a good batch leaves exactly one unit per
// edge (distill-relations D-R5, D-R9; G2b P1-3).

import (
	"context"
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestApplyDistillationLedgerRollsBack(t *testing.T) {
	requireLadybug(t)
	ctx := context.Background()
	d, err := Open(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = d.Close() }()
	count := func(q string) int {
		rows, err := d.queryRows(ctx, q, nil)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return int(asInt64(rows[0]["n"]))
	}
	now := time.Now().UTC()
	prov := domain.MemoryProvenance{Source: domain.SourceDistiller, SessionID: "s1"}
	// the endpoint rows exist (the service resolves references before the batch)
	var ids []string
	for _, name := range []string{"Alpha", "Beta"} {
		e, err := d.UpsertEntityByName(ctx, name, domain.EntityTool, domain.EntityTool, nil, nil, now)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, e.ID)
	}
	unit := func(to string) domain.RelationshipContribution {
		return domain.RelationshipContribution{ID: "distiller:unit-" + to, RelID: newRelID(ids[0], to, "uses"), Provenance: prov, Basis: domain.BasisStated, AssertedFrom: "Alpha", AssertedTo: to, CreatedAt: now}
	}
	batch := func(to string) domain.DistillationBatch {
		return domain.DistillationBatch{Session: "s1",
			Entities:      []domain.EntityUpsert{{ID: ids[0], Name: "Alpha", Type: domain.EntityTool}, {ID: ids[1], Name: "Beta", Type: domain.EntityTool}},
			Relationships: []domain.Relationship{{From: ids[0], To: to, Type: "uses", Confidence: 0.6, Provenance: prov, CreatedAt: now}},
			Contributions: []domain.RelationshipContribution{unit(to)},
		}
	}
	// ONE batch: a valid edge with its unit, THEN the dangling edge — the
	// first edge's unit is written before the second fails, so the rollback
	// has a ledger row to undo (an edge that fails validation before any
	// write would prove nothing)
	doomed := batch(ids[1])
	doomed.Relationships = append(doomed.Relationships, domain.Relationship{From: ids[1], To: "ent_missing", Type: "uses", Confidence: 0.6, Provenance: prov, CreatedAt: now})
	doomed.Contributions = append(doomed.Contributions, unit("ent_missing"))
	if _, err := d.ApplyDistillation(ctx, doomed); err == nil {
		t.Fatal("a relationship to a missing entity must fail the batch")
	}
	for _, q := range []string{ // unfiltered: the whole ledger, every edge
		"MATCH (c:RelationshipContribution) RETURN count(c) AS n",
		"MATCH ()-[r:Relates]->() RETURN count(r) AS n",
	} {
		if n := count(q); n != 0 {
			t.Fatalf("nothing survives the rollback: %s = %d", q, n)
		}
	}
	// the bumped endpoint rows are restored too (mention_count back to 1 each)
	if n := count("MATCH (e:Entity) WHERE e.mention_count <> 1 RETURN count(e) AS n"); n != 0 {
		t.Fatalf("the entity bumps survive the rollback: %d rows changed", n)
	}
	// no marker either — the SERVICE writes the retryable failed-attempt marker
	// after a failed commit; the driver's own transaction leaves nothing
	if marked, _, _, err := d.DistilledLocked(ctx, "s1"); err != nil || marked {
		t.Fatalf("no marker survives the rollback: marked %v (%v)", marked, err)
	}
	// the same session, corrected: the edge and its ONE unit are written, the marker is success
	if out, err := d.ApplyDistillation(ctx, batch(ids[1])); err != nil || len(out.Relationships) != 1 {
		t.Fatalf("the corrected batch commits: %+v %v", out, err)
	}
	if n := count("MATCH (c:RelationshipContribution) RETURN count(c) AS n"); n != 1 {
		t.Fatalf("exactly one unit per edge: %d", n)
	}
	if n := count("MATCH ()-[r:Relates]->() RETURN count(r) AS n"); n != 1 {
		t.Fatalf("one edge: %d", n)
	}
	if marked, attempts, dead, err := d.DistilledLocked(ctx, "s1"); err != nil || !marked || attempts != 0 || dead {
		t.Fatalf("the marker is a success (attempts reset): marked %v attempts %d dead %v (%v)", marked, attempts, dead, err)
	}
}
