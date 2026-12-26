// The schema migration of the two renames — rename-chitta-khosha (v2 →
// v3) and rename-khosha-alaya (v3 → v4, D-A4): the meta table's rename,
// run BEFORE anything reads meta (see initSchema).
package ladybug

import (
	"context"
	"strings"

	"zbot/zh/domain"
)

// legacyTables are the meta table's names before the renames, most
// recent first: KhoshaMeta (schema v3), ChittaMeta (schema v2).
var legacyTables = []string{"KhoshaMeta", "ChittaMeta"}

// metaTable is the meta table's current name.
const metaTable = "AlayaMeta"

// legacyMeta reads every row of the pre-rename meta table (the most
// recent one present); nil (and no error) when none exists — a fresh
// database or one already at v4. Returns the table it found.
func (d *Driver) legacyMeta() (string, legacyRows, error) {
	for _, table := range legacyTables {
		rows, err := d.queryRows(context.Background(),
			"MATCH (m:"+table+") RETURN m.key AS k, m.value AS v", nil) // ctx-ok: F-17 schema migration at open
		if err != nil {
			if strings.Contains(err.Error(), "does not exist") {
				continue // absent: try the older generation
			}
			return "", nil, domain.NewAlayaError(domain.ErrUnavailable, "read legacy meta: %v", err)
		}
		if rows == nil {
			rows = legacyRows{} // present but EMPTY is still present: it must be renamed, not orphaned
		}
		return table, rows, nil
	}
	return "", nil, nil
}

type legacyRows = []map[string]any

// renameLegacyMeta is the v2/v3 → v4 migration: one ALTER TABLE … RENAME
// (atomic; verified on the real driver — the engine cannot alter a
// column's type but renames tables). Records, entities, relationships
// and the distilled:* markers are not touched. Only when AlayaMeta
// already exists too (a state released code cannot produce) does the
// copy-and-drop fallback run; any other failure fails the open (a false
// match cannot drop anything: the fallback's MERGE fails first when the
// target is absent).
func (d *Driver) renameLegacyMeta(ctx context.Context, table string, legacy legacyRows) error {
	if err := d.queryDirect("ALTER TABLE " + table + " RENAME TO " + metaTable); err == nil {
		// The renamed table now IS the meta; an older legacy table that
		// also survives (a crashed earlier carry) is folded in below —
		// its rows only fill keys the renamed table lacks.
		return d.carryRemainingLegacy(ctx)
	} else if !strings.Contains(err.Error(), "Table "+metaTable+" already exists") { // the engine's exact words when the target is there too
		return domain.NewAlayaError(domain.ErrUnavailable, "rename legacy meta: %v", err)
	}
	if err := d.carry(ctx, legacy); err != nil {
		return err
	}
	return d.carryRemainingLegacy(ctx)
}

// carryRemainingLegacy folds every OTHER legacy table still present into
// AlayaMeta (existing keys kept) and drops it, most recent first so a
// newer table's values win over an older one's.
func (d *Driver) carryRemainingLegacy(ctx context.Context) error {
	for _, table := range legacyTables {
		rows, err := d.queryRows(ctx, "MATCH (m:"+table+") RETURN m.key AS k, m.value AS v", nil)
		if err != nil {
			if strings.Contains(err.Error(), "does not exist") {
				continue
			}
			return domain.NewAlayaError(domain.ErrUnavailable, "read legacy meta %s: %v", table, err)
		}
		if err := d.carry(ctx, rows); err != nil {
			return err
		}
		if err := d.queryDirect("DROP TABLE " + table); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "drop legacy meta %s: %v", table, err)
		}
	}
	return nil
}

// carry lands legacy rows in AlayaMeta — an existing key is kept — and
// drops the legacy table they came from.
func (d *Driver) carry(ctx context.Context, legacy legacyRows) error {
	for _, row := range legacy {
		key, val := asString(row["k"]), asString(row["v"])
		if key == "" {
			continue
		}
		if err := d.exec(ctx,
			"MERGE (m:"+metaTable+" {key: $k}) ON CREATE SET m.value = $v",
			map[string]any{"k": key, "v": val}); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "carry meta %q: %v", key, err)
		}
	}
	return nil
}
