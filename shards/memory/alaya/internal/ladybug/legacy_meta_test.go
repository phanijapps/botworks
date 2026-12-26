package ladybug

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zbot/zh/domain"
)

// The migration tests need the real driver: opt-in like the alaya E2E
// suite (ALAYA_DRIVER=ladybug, `task test:alaya:ladybug`), and an open
// failure is a FAILURE there — a green run must mean they ran.
func requireLadybug(t *testing.T) {
	t.Helper()
	if os.Getenv("ALAYA_DRIVER") != "ladybug" {
		t.Skip("set ALAYA_DRIVER=ladybug to run the LadybugDB migration tests")
	}
}

const probeRecord = `CREATE (m:Memory {id: '%s', kind: 'fact', content: '%s', normalized_content: '%s', confidence: 0.8, subject: 'user', status: 'active', mention_count: 1, created_at: timestamp('2026-11-21 12:00:00'), updated_at: timestamp('2026-11-21 12:00:00')})`

// reshapeToLegacy turns a fresh database into one from before the
// renames: its meta table takes the given legacy name and version.
func reshapeToLegacy(t *testing.T, d *Driver, table, version string) {
	t.Helper()
	for _, stmt := range []string{
		"CREATE NODE TABLE " + table + "(key STRING PRIMARY KEY, value STRING)",
		"MATCH (m:" + metaTable + ") CREATE (c:" + table + " {key: m.key, value: m.value})",
		"DROP TABLE " + metaTable,
		"MATCH (c:" + table + " {key: 'schema_version'}) SET c.value = '" + version + "'",
	} {
		if err := d.queryDirect(stmt); err != nil {
			t.Fatalf("reshape (%s): %v", stmt, err)
		}
	}
}

// reshapeMemoryToV1 puts the memory table in its version 1 shape: the
// embedding column DOUBLE[] (not FLOAT[E]), no native indexes, no
// Mentions edge table — so the v1 → v2 migration rebuilds a table that
// really has the old type, carrying the record through Go.
func reshapeMemoryToV1(t *testing.T, d *Driver, id, content string) {
	t.Helper()
	for _, stmt := range []string{
		"CALL DROP_VECTOR_INDEX('Memory', 'mem_vec')",
		"CALL DROP_FTS_INDEX('Memory', 'mem_fts')",
		"DROP TABLE Mentions",
		"DROP TABLE Memory",
		"CREATE NODE TABLE Memory(id STRING PRIMARY KEY, kind STRING, content STRING, normalized_content STRING, tags STRING[], confidence DOUBLE, subject STRING, status STRING, supersedes STRING, superseded_by STRING, entities STRING[], mention_count INT64, last_confirmed_at TIMESTAMP, source STRING, session_id STRING, execution_id STRING, agent_id STRING, message_seq INT64, created_at TIMESTAMP, updated_at TIMESTAMP, embedding DOUBLE[384])",
	} {
		if err := d.queryDirect(stmt); err != nil {
			t.Fatalf("reshape to v1 (%s): %v", stmt, err)
		}
	}
	if err := d.exec(context.Background(), fmt.Sprintf(probeRecord, id, content, content), nil); err != nil {
		t.Fatalf("v1 record: %v", err)
	}
}

// v3 → v4 (rename-khosha-alaya D-A4) and the order lock: a database
// whose meta table is still KhoshaMeta opens at v4 with every row in
// AlayaMeta, the old table gone, the record and the marker intact with
// its value, and the RECORDED dimension kept — a different configured
// dimension is refused with the recorded one (the assertion that fails
// when the rename runs after the dimension check).
func TestLegacyMetaIsRenamedOnOpen(t *testing.T) {
	requireLadybug(t)
	for _, tc := range []struct{ table, version string }{
		{"KhoshaMeta", "3"}, // the khosha-era database
		{"ChittaMeta", "2"}, // the chitta-era database
		{"ChittaMeta", "1"}, // a version 1 database: its marker in the legacy table, Memory rebuilt by the v1 → v2 migration
	} {
		t.Run(tc.table, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "alaya")
			d, err := Open(dir, 0)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			ctx := context.Background()
			if err := d.exec(ctx, fmt.Sprintf(probeRecord, "rec-1", "written before the rename", "written before the rename"), nil); err != nil {
				t.Fatalf("record: %v", err)
			}
			if err := d.MarkDistilled(ctx, "sess-1", 1, false); err != nil { // attempts=1: a value the zero marker does not have
				t.Fatalf("mark: %v", err)
			}
			reshapeToLegacy(t, d, tc.table, tc.version)
			if tc.version == "1" {
				reshapeMemoryToV1(t, d, "rec-1", "written before the rename") // the old column type, no indexes, no Mentions
			}
			_ = d.Close()

			// the order is load-bearing: the recorded dimension must be read
			// from the RENAMED table, so 768 is refused with 384
			if _, err := Open(dir, 768); err == nil || !strings.Contains(err.Error(), "created with 384") {
				t.Fatalf("a mismatched dimension must be refused with the RECORDED one (384): %v", err)
			}
			d, err = Open(dir, 0)
			if err != nil {
				t.Fatalf("reopen: %v", err)
			}
			defer func() { _ = d.Close() }()
			if v, ok, err := d.meta("schema_version"); err != nil || !ok || v != schemaVersion {
				t.Fatalf("version = %q ok=%v err=%v (want %s)", v, ok, err, schemaVersion)
			}
			if v, ok, _ := d.meta(embeddingDimKey); !ok || v != "384" {
				t.Fatalf("the recorded dimension must be carried: %q ok=%v", v, ok)
			}
			if rows, err := d.queryRows(ctx, "MATCH (m:"+tc.table+") RETURN m.key", nil); err == nil {
				t.Fatalf("the legacy table must be gone (rows: %d)", len(rows))
			}
			markers, err := d.DistillationMarkers(ctx)
			if err != nil || markers["sess-1"].Attempts != 1 || markers["sess-1"].DeadLetter {
				t.Fatalf("the distilled marker must survive with its value: %v %+v", err, markers)
			}
			if rec, err := d.GetRecord(ctx, "rec-1"); err != nil || rec.Content != "written before the rename" {
				t.Fatalf("the record written before the rename must survive: %+v err=%v", rec, err)
			}
		})
	}
}

// Two legacy tables at once (a state released code cannot produce — a
// crashed earlier carry): the three pairs. The most recent table's values
// win (an existing key is never overwritten), the older table's rows fill
// the gaps, and no legacy table survives.
func TestTwoLegacyTablesFoldIntoOne(t *testing.T) {
	requireLadybug(t)
	// shared: the same key in both tables — the more recent table's value must win
	seed := func(d *Driver, table, version, marker, sharedAttempts string) {
		t.Helper()
		for _, stmt := range []string{
			"CREATE NODE TABLE " + table + "(key STRING PRIMARY KEY, value STRING)",
			`CREATE (c:` + table + ` {key: 'schema_version', value: '` + version + `'})`,
			`CREATE (c:` + table + ` {key: 'distilled:` + marker + `', value: '{"attempts":1,"dead":false}'})`,
			`CREATE (c:` + table + ` {key: 'distilled:shared', value: '{"attempts":` + sharedAttempts + `,"dead":false}'})`,
		} {
			if err := d.queryDirect(stmt); err != nil {
				t.Fatalf("seed %s: %v", table, err)
			}
		}
	}
	for _, tc := range []struct {
		name         string
		alayaPresent bool
	}{
		{"AlayaMeta + KhoshaMeta", true},   // the fallback: AlayaMeta's values win
		{"AlayaMeta + ChittaMeta", true},   // same, older generation
		{"KhoshaMeta + ChittaMeta", false}, // a rename, then the older table folds in: Khosha's values win
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "alaya")
			d, err := Open(dir, 0)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			ctx := context.Background()
			if !tc.alayaPresent {
				if err := d.queryDirect("DROP TABLE " + metaTable); err != nil {
					t.Fatalf("drop current meta: %v", err)
				}
			}
			if tc.alayaPresent {
				if err := d.exec(ctx, `CREATE (c:`+metaTable+` {key: 'distilled:shared', value: '{"attempts":9,"dead":false}'})`, nil); err != nil {
					t.Fatalf("seed the current shared key: %v", err)
				}
			}
			switch tc.name {
			case "AlayaMeta + KhoshaMeta":
				seed(d, "KhoshaMeta", "3", "new", "1")
			case "AlayaMeta + ChittaMeta":
				seed(d, "ChittaMeta", "2", "old", "3")
			default:
				seed(d, "KhoshaMeta", "3", "new", "1")
				seed(d, "ChittaMeta", "2", "old", "3")
			}
			_ = d.Close()
			d, err = Open(dir, 0)
			if err != nil {
				t.Fatalf("reopen: %v", err)
			}
			defer func() { _ = d.Close() }()
			if v, ok, _ := d.meta("schema_version"); !ok || v != schemaVersion { // a renamed table's '3' is then bumped by the normal path
				t.Fatalf("version = %q ok=%v (want %s)", v, ok, schemaVersion)
			}
			for _, table := range legacyTables {
				if rows, err := d.queryRows(ctx, "MATCH (m:"+table+") RETURN m.key", nil); err == nil {
					t.Fatalf("legacy table %s must be gone (rows: %d)", table, len(rows))
				}
			}
			markers, err := d.DistillationMarkers(ctx)
			if err != nil {
				t.Fatalf("markers: %v", err)
			}
			present := map[string][]string{"AlayaMeta + KhoshaMeta": {"new", "shared"}, "AlayaMeta + ChittaMeta": {"old", "shared"}, "KhoshaMeta + ChittaMeta": {"new", "old", "shared"}}[tc.name]
			for _, name := range present {
				if _, ok := markers[name]; !ok {
					t.Fatalf("marker %q must be present after the fold: %+v", name, markers)
				}
			}
			var wantShared int
			switch tc.name {
			case "AlayaMeta + KhoshaMeta", "AlayaMeta + ChittaMeta":
				wantShared = 9 // the current table's value wins over a legacy one
			default:
				wantShared = 1 // Khosha (the renamed, more recent) wins over Chitta
			}
			if markers["shared"].Attempts != wantShared {
				t.Fatalf("the more recent table's value must win for a shared key: attempts=%d want %d", markers["shared"].Attempts, wantShared)
			}
		})
	}
}

// The composed proof: a REAL LadybugDB directory laid out as the
// khosha-era home had it (<home>/khosha/db, v3 meta, a marker, a record)
// is renamed the way alaya.DataDir renames it (os.Rename of the
// directory — DataDir's own unit test covers the decision) and then
// opened: version 4, the marker and the record intact, the WAL sidecar
// moved with the directory.
func TestLegacyDirectoryRenamedThenOpened(t *testing.T) {
	requireLadybug(t)
	home := t.TempDir()
	legacy := filepath.Join(home, "khosha")
	d, err := Open(legacy, 0)
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	ctx := context.Background()
	if err := d.exec(ctx, fmt.Sprintf(probeRecord, "rec-1", "written before the rename", "written before the rename"), nil); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := d.MarkDistilled(ctx, "sess-9", 1, false); err != nil {
		t.Fatalf("mark: %v", err)
	}
	reshapeToLegacy(t, d, "KhoshaMeta", "3")
	_ = d.Close()
	if _, err := os.Stat(filepath.Join(legacy, "db")); err != nil {
		t.Fatalf("the legacy layout: %v", err)
	}
	dir := filepath.Join(home, "alaya") // what alaya.DataDir does
	if err := os.Rename(legacy, dir); err != nil {
		t.Fatalf("rename: %v", err)
	}
	d, err = Open(dir, 0)
	if err != nil {
		t.Fatalf("open after the rename: %v", err)
	}
	defer func() { _ = d.Close() }()
	if v, ok, _ := d.meta("schema_version"); !ok || v != schemaVersion {
		t.Fatalf("version = %q ok=%v", v, ok)
	}
	markers, err := d.DistillationMarkers(ctx)
	if err != nil || markers["sess-9"].Attempts != 1 {
		t.Fatalf("the marker must survive the rename: %v %+v", err, markers)
	}
	if rec, err := d.GetRecord(ctx, "rec-1"); err != nil || rec.Content != "written before the rename" {
		t.Fatalf("the record must survive: %+v err=%v", rec, err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("the legacy directory must be gone: %v", err)
	}
}

// A database from a NEWER daemon keeps its marker under the legacy table
// name: the refusal reads it THERE, before the rename/carry — the table
// and its rows stay untouched, nothing is created (knowledge-ontology
// G2c P1-1).
func TestNewerSchemaUnderALegacyNameIsRefusedUntouched(t *testing.T) {
	requireLadybug(t)
	dir := t.TempDir()
	raw, err := openDriver(dir, 384, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE NODE TABLE KhoshaMeta(key STRING PRIMARY KEY, value STRING)",
		"CREATE (:KhoshaMeta {key: 'schema_version', value: '10'})",
		`CREATE (:KhoshaMeta {key: 'distilled:s1', value: '{"attempts":0,"dead":false}'})`,
	} {
		if err := raw.queryDirect(stmt); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()
	if d, err := Open(dir, 384); err == nil || !strings.Contains(err.Error(), "newer than this daemon's") {
		t.Fatalf("a newer schema under a legacy meta name is refused: %v", err)
	} else {
		_ = d
	}
	raw, err = openDriver(dir, 384, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if n, err := raw.countRaw("MATCH (m:KhoshaMeta) RETURN count(m) AS n"); err != nil || n != 2 {
		t.Fatalf("the legacy table and its rows are untouched: %d %v", n, err)
	}
	if err := raw.queryDirect("MATCH (m:AlayaMeta) RETURN count(m)"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("no rename, no carry before the refusal: %v", err)
	}
	if err := raw.queryDirect("MATCH (m:Memory) RETURN count(m)"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("no schema DDL before the refusal: %v", err)
	}
}

// A STALE legacy marker (5 under the legacy name, 4 in the current table
// — the v4 shape) must not suppress the v4 → v5 step: the highest marker
// refuses newer databases only; the migration follows the marker that
// survives the carry (knowledge-ontology G2d P1-1).
func TestStaleLegacyMarkerDoesNotSkipTheMigration(t *testing.T) {
	requireLadybug(t)
	dir := t.TempDir()
	ctx := context.Background()
	d, err := Open(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.UpsertEntityByName(ctx, "neovim", domain.EntityTool, domain.EntityTool, nil, nil, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{"DROP TABLE TypeProposal", "DROP TABLE OntologyType", "ALTER TABLE Entity DROP ontology_type"} { // the v4 shape
		if err := d.queryDirect(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.setMeta("schema_version", "4"); err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	raw, err := openDriver(dir, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE NODE TABLE KhoshaMeta(key STRING PRIMARY KEY, value STRING)",
		"CREATE (:KhoshaMeta {key: 'schema_version', value: '5'})", // stale: newer than the real shape
		`CREATE (:KhoshaMeta {key: 'distilled:s9', value: '{"attempts":1,"dead":false}'})`,
	} {
		if err := raw.queryDirect(stmt); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()
	d, err = Open(dir, 0)
	if err != nil {
		t.Fatalf("open with a stale legacy marker: %v", err)
	}
	defer func() { _ = d.Close() }()
	// the v4 → v5 step RAN: seeded registry, the column backfilled, the marker carried, stamped 5
	if ty, _, found, _ := d.GetOntologyType(ctx, "entity:tool"); !found || ty.Definition == "" {
		t.Fatalf("the registry was seeded: %+v %v", ty, found)
	}
	rows, err := d.queryRows(ctx, "MATCH (e:Entity {normalized_name: 'neovim'}) RETURN e.ontology_type AS ot", nil)
	if err != nil || len(rows) != 1 || asString(rows[0]["ot"]) != "tool" {
		t.Fatalf("ontology_type backfilled from the root: %v %v", rows, err)
	}
	if v, ok, _ := d.meta("schema_version"); !ok || v != schemaVersion { // stamped with the current version (v7 since realms)
		t.Fatalf("stamped %s: %q %v", schemaVersion, v, ok)
	}
	if m, ok, _ := d.meta("distilled:s9"); !ok || !strings.Contains(m, `"attempts":1`) {
		t.Fatalf("the legacy marker row was carried: %q %v", m, ok)
	}
	if err := d.queryDirect("MATCH (m:KhoshaMeta) RETURN count(m)"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("the legacy table was carried and dropped: %v", err)
	}
}
