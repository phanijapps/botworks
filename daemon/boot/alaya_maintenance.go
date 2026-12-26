package boot

// alayaMaintenance runs the memory store's once-per-boot reconciliations,
// now that both stores are open. Each is idempotent; a failure is logged
// and leaves the rows visible to the operator only — never a boot failure.

import (
	"context"
	"log"

	"zbot/shard/memory/alaya"

	zbotstore "zbot/engine/einohand/lib/store"
)

func alayaMaintenance(ctx context.Context, sys *alaya.System, db *zbotstore.Store, name string) {
	counts, err := sys.BackfillRealms(ctx, func(sessionID string) (string, bool) {
		ward, exists, err := db.SessionWard(sessionID)
		return ward, err == nil && exists
	})
	switch {
	case err != nil:
		log.Printf("%s: realm backfill: %v (unassigned rows stay out of every scope)", name, err)
	case counts.Records+counts.Relationships+counts.Entities > 0:
		log.Printf("%s: realm backfill: %d records, %d relationships, %d entities assigned — %v", name, counts.Records, counts.Relationships, counts.Entities, counts.ByRealm)
	}
	// B4: every entity's mention_count is what the active records say — once
	// (it had counted batches, not records: an entity's count said far less than the rows naming it).
	if n, err := sys.RecomputeEntityCounts(ctx); err != nil {
		log.Printf("%s: entity mention counts: %v", name, err)
	} else if n > 0 {
		log.Printf("%s: entity mention counts recomputed for %d entit(ies)", name, n)
	}
	// The resource index's tombstones (C2): every boot rewrite superseded the
	// previous index and nothing removed them. Pruned once here, and after
	// every rewrite by the index itself.
	if n, err := sys.PruneSupersededResourceRows(ctx); err != nil {
		log.Printf("%s: resource index prune: %v", name, err)
	} else if n > 0 {
		log.Printf("%s: resource index prune: %d superseded index row(s) removed", name, n)
	}
}
