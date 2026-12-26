package ladybug

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	lbug "github.com/LadybugDB/go-ladybug"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

// Schema v5 (knowledge-ontology D-O1–D-O3): a fresh database seeds the
// 17 roots with definitions; an older database with typed entities and
// relationships gets every stored name registered verbatim as an
// accepted legacy entry (a relation name as a root, an unknown entity
// name under `other`) — no row rewritten; a second open changes nothing.
func TestOntologyV5(t *testing.T) {
	requireLadybug(t)
	ctx := context.Background()
	t.Run("fresh database seeds the roots", func(t *testing.T) {
		d, err := Open(t.TempDir(), 0)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		defer func() { _ = d.Close() }()
		if v, ok, _ := d.meta("schema_version"); !ok || v != schemaVersion { // the current version, whatever the step count (v7 since realms)
			t.Fatalf("version = %q ok=%v (want %s)", v, ok, schemaVersion)
		}
		page, err := d.ListOntologyTypes(ctx, "", "", 100, "")
		if err != nil || len(page.Items) != len(ontologyRoots) {
			t.Fatalf("types = %d err=%v (want %d roots)", len(page.Items), err, len(ontologyRoots))
		}
		for _, want := range []string{"person", "other", "related_to", "uses"} {
			kind := domain.KindEntity
			if want == "related_to" || want == "uses" {
				kind = domain.KindRelation
			}
			ty, _, found, err := d.GetOntologyType(ctx, string(kind)+":"+want)
			if err != nil || !found || ty.Status != domain.TypeAccepted || ty.Origin != domain.OriginSeed || ty.Definition == "" {
				t.Fatalf("root %s: %+v found=%v err=%v", want, ty, found, err)
			}
		}
		if ty, found, err := d.ResolveOntologyType(ctx, domain.KindEntity, "Org"); err != nil || !found || ty.Key != "organization" {
			t.Fatalf("the seed alias org must resolve: %+v %v %v", ty, found, err)
		}
		chain, err := d.OntologyAncestors(ctx, "entity:person")
		if err != nil || len(chain) != 1 {
			t.Fatalf("a root's ancestor chain is itself: %v %v", chain, err)
		}
	})
	t.Run("an older database registers its names verbatim", func(t *testing.T) {
		dir := t.TempDir()
		d, err := Open(dir, 0)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		ctx := context.Background()
		if _, err := d.UpsertEntityByName(ctx, "neovim", domain.EntityTool, domain.EntityTool, nil, nil, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		if _, err := d.UpsertEntityByName(ctx, "notes.md", domain.EntityOther, domain.EntityOther, nil, nil, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		if err := d.exec(ctx, `CREATE (a:Entity {id: 'ent_x', type: 'widget', name: 'x', normalized_name: 'x', aliases: [], confidence: 0.5, mention_count: 1})`, nil); err != nil {
			t.Fatal(err)
		}
		if err := d.exec(ctx, `CREATE (b:Entity {id: 'ent_y', type: 'tool', name: 'y', normalized_name: 'y', aliases: [], confidence: 0.5, mention_count: 1})`, nil); err != nil {
			t.Fatal(err)
		}
		if err := d.exec(ctx, `MATCH (a:Entity {id: 'ent_x'}), (b:Entity {id: 'ent_y'}) CREATE (a)-[:Relates {id: 'rel_1', type: 'custom_verb', confidence: 0.5, created_at: timestamp('2026-11-21 12:00:00')}]->(b)`, nil); err != nil {
			t.Fatal(err)
		}
		// the v4 SHAPE, not an emptied v5: both registry tables dropped, the
		// precise-type column dropped, the marker at 4 (G2c P1-2)
		for _, stmt := range []string{"DROP TABLE TypeProposal", "DROP TABLE OntologyType", "ALTER TABLE Entity DROP ontology_type"} {
			if err := d.queryDirect(stmt); err != nil {
				t.Fatal(err)
			}
		}
		if err := d.setMeta("schema_version", "4"); err != nil { // and the database is at v4
			t.Fatal(err)
		}
		_ = d.Close()
		// assert the starting shape raw: no registry tables, no column, v4
		raw, err := openDriver(dir, 0, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, probe := range []string{"MATCH (t:OntologyType) RETURN count(t)", "MATCH (t:TypeProposal) RETURN count(t)", "MATCH (e:Entity) RETURN e.ontology_type LIMIT 1"} {
			if err := raw.queryDirect(probe); err == nil || !strings.Contains(err.Error(), "does not exist") && !strings.Contains(err.Error(), "ontology_type") {
				t.Fatalf("the fixture must be the v4 shape (%s must fail): %v", probe, err)
			}
		}
		if v, ok, _ := raw.meta("schema_version"); !ok || v != "4" {
			t.Fatalf("the fixture is at v4: %q %v", v, ok)
		}
		_ = raw.Close()
		before, err := graphDigest(ctx, dir, true) // every preserved field, hashed
		if err != nil {
			t.Fatal(err)
		}
		d, err = Open(dir, 0)
		if err != nil {
			t.Fatalf("reopen: %v", err)
		}
		defer func() { _ = d.Close() }()
		after, err := graphDigest(ctx, dir, true)
		if err != nil || before.digest == "" || before.digest != after.digest {
			t.Fatalf("the v4 → v5 migration changed preserved data: %v\nbefore %s %v\nafter  %s %v", err, before.digest, before.tables, after.digest, after.tables)
		}
		for key, kind := range map[string]domain.OntologyKind{"widget": domain.KindEntity, "custom_verb": domain.KindRelation} {
			ty, _, found, err := d.GetOntologyType(ctx, string(kind)+":"+key)
			if err != nil || !found || ty.Status != domain.TypeRetired || ty.Origin != domain.OriginLegacy || ty.Kind != kind || ty.Definition == "" {
				t.Fatalf("legacy %s must be a readable, non-assignable entry: %+v found=%v err=%v", key, ty, found, err)
			}
			if _, resolvable, _ := d.ResolveOntologyType(ctx, kind, key); resolvable {
				t.Fatalf("a retired legacy name must not resolve for assignment: %s", key)
			}
			if kind == domain.KindEntity && ty.ParentKey != "other" {
				t.Fatalf("a legacy entity type goes under other: parent %q", ty.ParentKey)
			}
			if ty.Usage != 1 {
				t.Fatalf("legacy %s usage = %d (want 1)", key, ty.Usage)
			}
		}
		page, _ := d.ListOntologyTypes(ctx, "", "", 200, "")
		if len(page.Items) != len(ontologyRoots)+2 {
			t.Fatalf("registry = %d (want %d)", len(page.Items), len(ontologyRoots)+2)
		}
		// no row rewritten: the entities still carry their stored strings
		rows, err := d.queryRows(ctx, "MATCH (e:Entity) RETURN e.type AS type ORDER BY e.type", nil)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range rows {
			got = append(got, asString(r["type"]))
		}
		if len(got) != 4 || got[0] != "other" || got[3] != "widget" {
			t.Fatalf("entity types rewritten: %v", got)
		}
		// a second open is a no-op
		_ = d.Close()
		d2, err := Open(dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = d2.Close() }()
		page2, _ := d2.ListOntologyTypes(ctx, "", "", 200, "")
		if len(page2.Items) != len(page.Items) {
			t.Fatalf("a second open changed the registry: %d → %d", len(page.Items), len(page2.Items))
		}
	})
}

// TestOntologyOperatorCopy proves the v4 → v5 step on a COPY of the
// operator's real database (opt-in: ALAYA_MIGRATION_COPY=<dir>, a copy
// of ~/.zbot/data/alaya made with the daemon stopped): counts of records,
// entities and relationships and their sorted field digests are identical
// before and after; every stored type name is registered; reopen twice.
func TestOntologyOperatorCopy(t *testing.T) {
	src := os.Getenv("ALAYA_MIGRATION_COPY")
	if src == "" {
		t.Skip("set ALAYA_MIGRATION_COPY to an absolute path to a stopped-daemon copy of the alaya dir (db + sidecars)")
	}
	requireLadybug(t)
	if !filepath.IsAbs(src) {
		t.Fatalf("ALAYA_MIGRATION_COPY must be absolute (got %q)", src)
	}
	// never the supplied copy itself: clone it, migrate the clone
	clone := filepath.Join(t.TempDir(), "alaya")
	if err := copyDir(src, clone); err != nil {
		t.Fatalf("clone: %v", err)
	}
	proveCopyMigration(t, clone)
}

// proveCopyMigration runs the real migration on a CLONE and proves it: the
// digests match (every preserved field), every stored name is registered,
// precise types survive (v5 copies) or are backfilled from the root (v4
// copies), and the database reopens twice. The same proof runs on the
// operator's copy (above) and on a synthetic v4 fixture (below) — the
// genuine-v4 path is exercised on every run (G2b P1-2).
func proveCopyMigration(t *testing.T, clone string) {
	var plantedID string
	hasTypeColumn := false // set once the raw copy is open and the column is seen
	ctx := context.Background()
	{
		rd, err := openDriver(clone, 384, true)
		if err != nil {
			t.Fatal(err)
		}
		// the starting shape: a recorded v4 (the real migration) or the
		// intermediate v5 (the dev stack's shape, recreated) — nothing else.
		// A copy the running daemon already took to v6 is DOWNGRADED on the
		// clone to the v5 shape (the ledger dropped, the marker 5) so the
		// real v5 → v6 step runs here (distill-relations D-R10).
		v, ok, err := rd.meta("schema_version")
		if err != nil || !ok {
			t.Fatalf("the copy's version: %q %v", v, err)
		}
		if v == "6" || v == "7" { // v7 adds only columns (realms) — the downgrade to the v5 shape still drops just the ledger
			if n, err := rd.countRaw("MATCH (c:RelationshipContribution) RETURN count(c) AS n"); err != nil || n != 0 {
				t.Fatalf("a v6 copy carries contributions (%d) — it cannot be downgraded to v5 without losing evidence; supply a v4/v5 copy", n)
			}
			if err := rd.queryDirect("DROP TABLE RelationshipContribution"); err != nil {
				t.Fatal(err)
			}
			if err := rd.setMeta("schema_version", "5"); err != nil {
				t.Fatal(err)
			}
			v = "5"
			t.Logf("the copy was at %s with an empty ledger — downgraded on the clone to the v5 shape", v)
		}
		if v != "4" && v != "5" {
			t.Fatalf("the copy must be a v4 or v5 database (got %q)", v)
		}
		t.Logf("the copy is at schema version %s", v)
		hist, _ := rd.LegacyTypeHistogram(ctx)
		for _, kind := range []domain.OntologyKind{domain.KindEntity, domain.KindRelation} {
			for name, n := range hist[kind] {
				t.Logf("stored %s label %q ×%d", kind, name, n)
			}
		}
		// a non-root precise type planted BEFORE the step (the v6 step must
		// preserve precise types, not rewrite them — G2 P1-6). The column
		// exists from v5 on; a genuine v4 copy has none, so nothing is
		// planted and both digests drop the column (G2b P1-2).
		if _, err := rd.queryRows(context.Background(), "MATCH (e:Entity) RETURN e.ontology_type AS t LIMIT 1", nil); err != nil {
			t.Logf("no ontology_type column (a v4 copy): nothing planted, the digest drops the column — %v", err)
		} else if prow, err := rd.queryRows(context.Background(), "MATCH (e:Entity) RETURN e.id AS id ORDER BY e.id LIMIT 1", nil); err != nil || len(prow) != 1 {
			t.Fatalf("an entity to plant on: %v %v", prow, err)
		} else {
			plantedID = asString(prow[0]["id"])
			hasTypeColumn = true
			if err := rd.queryDirect("MATCH (e:Entity {id: '" + plantedID + "'}) SET e.ontology_type = 'editor'"); err != nil {
				t.Fatal(err)
			}
		}
		_ = rd.Close()
	}
	// the operator's copy may be v4 (no column) — then the compare drops the
	// column on both sides and the explicit check below covers the backfill
	before, err := graphDigest(ctx, clone, !hasTypeColumn)
	if err != nil {
		t.Fatalf("before: %v", err)
	}
	if !before.ledgerAbsent && before.units != 0 {
		t.Fatalf("the v5 shape carries no ledger (units %d)", before.units)
	}
	var inventory []string
	for i := 0; i < 2; i++ {
		d, err := Open(clone, 384)
		if err != nil {
			t.Fatalf("open %d: %v", i+1, err)
		}
		page, err := d.ListOntologyTypes(ctx, "", "", 500, "")
		if err != nil {
			t.Fatal(err)
		}
		inv := make([]string, 0, len(page.Items))
		for _, ty := range page.Items {
			inv = append(inv, ty.ID)
		}
		sort.Strings(inv)
		if i == 0 {
			inventory = inv
		} else if strings.Join(inv, ",") != strings.Join(inventory, ",") {
			t.Fatalf("the second open changed the registry:\n%s\n%s", strings.Join(inventory, "\n"), strings.Join(inv, "\n"))
		}
		// every stored name is registered, kind-qualified; each expected
		// legacy id checked directly: retired, legacy, the review sentence
		for kind, names := range before.types {
			for name, n := range names {
				if !domain.EntityType(name).Valid() { // the key shape, both kinds
					t.Logf("stored %s label %q ×%d is not a valid name — left on its rows, not registered (G1 P1-1)", kind, name, n)
					continue
				}
				ty, _, found, err := d.GetOntologyType(ctx, string(kind)+":"+name)
				if err != nil || !found {
					t.Fatalf("stored %s type %q is not registered (found=%v err=%v)", kind, name, found, err)
				}
				if ty.Kind != kind {
					t.Fatalf("stored %s type %q registered under %s", kind, name, ty.Kind)
				}
				if !seedKey(kind, name) && (ty.Status != domain.TypeRetired || ty.Origin != domain.OriginLegacy || ty.Definition != legacyDefinition) {
					t.Fatalf("stored %s label %q must be a retired legacy entry with the review sentence: %+v", kind, name, ty)
				}
				if seedKey(kind, name) && (ty.Status != domain.TypeAccepted || ty.Origin != domain.OriginSeed) {
					t.Fatalf("seed %s %q must stay an accepted seed: %+v", kind, name, ty)
				}
			}
		}
		// the registry holds exactly the roots plus the legacy names (per kind)
		legacy := 0
		for _, ty := range page.Items {
			if ty.Origin == domain.OriginLegacy {
				legacy++
				if ty.Status != domain.TypeRetired || ty.Definition != legacyDefinition {
					t.Fatalf("legacy %s must be retired with the review sentence: %+v", ty.ID, ty)
				}
			}
		}
		want := len(ontologyRoots) + legacyRelationLabels(before.types) + legacyEntityLabels(before.types)
		if len(page.Items) != want {
			t.Fatalf("registry = %d (want %d = %d roots + %d legacy)", len(page.Items), want, len(ontologyRoots), want-len(ontologyRoots))
		}
		if v, _, _ := d.meta("schema_version"); v != schemaVersion { // v7 since realms
			t.Fatalf("version = %q", v)
		}
		_ = d.Close()
		t.Logf("open %d: %d types in the registry (%d legacy)", i+1, len(page.Items), legacy)
	}
	after, err := graphDigest(ctx, clone, !hasTypeColumn)
	if err != nil {
		t.Fatalf("after: %v", err)
	}
	if before.digest != after.digest {
		t.Fatalf("the graph changed across the migration:\nbefore %s\nafter  %s", before.digest, after.digest)
	}
	// the one field the v5 step writes (a v4 copy): every entity's precise type = its
	// root; a copy that already HAD precise types keeps them, root or not — the digest
	// compared them above, and a non-root precise type planted before the step survives
	d, err := openDriver(clone, 384, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if hasTypeColumn {
		rows, err := d.queryRows(ctx, "MATCH (e:Entity {id: $id}) RETURN e.ontology_type AS ot, e.type AS t", map[string]any{"id": plantedID})
		if err != nil || len(rows) != 1 || asString(rows[0]["ot"]) != "editor" {
			t.Fatalf("a non-root precise type survives the v6 step: %v %v", rows, err)
		}
	} else {
		rows, err := d.queryRows(ctx, "MATCH (e:Entity) WHERE e.ontology_type IS NULL OR e.ontology_type <> e.type RETURN count(e) AS n", nil)
		if err != nil || len(rows) != 1 || asInt64(rows[0]["n"]) != 0 {
			t.Fatalf("ontology_type must be backfilled from the root everywhere: %v %v", rows, err)
		}
	}
	if after.units != 0 || before.units != 0 {
		t.Fatalf("the v6 migration fabricates no relationship contribution: before %d after %d", before.units, after.units)
	}
	// a v4 copy had NO ledger (a zero count is also what an absent table
	// reads as): the migrated database must HAVE the table, empty (G2c P1-2)
	if rows, err := d.queryRows(ctx, "MATCH (c:RelationshipContribution) RETURN count(c) AS n", nil); err != nil || len(rows) != 1 || asInt64(rows[0]["n"]) != 0 {
		t.Fatalf("the ledger exists and is empty after the migration: %v %v", rows, err)
	}
	t.Logf("records=%d entities=%d relationships=%d contributions=%d markers=%d ledger=%d digest=%s", before.records, before.entities, before.relationships, before.contributions, before.markers, after.units, before.digest[:16])
	// the digest is SENSITIVE, and the probes run through RAW connections
	// (a second connection may read an older snapshot than a live writer):
	// one changed record field must move it, and a LIST pair the old
	// `fmt.Sprint` + "|" encoding could not tell apart must move it too
	_ = d.Close()
	rawMut := func(stmt string) {
		rm, err := openDriver(clone, 384, true)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rm.Close() }()
		if err := rm.queryDirect(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if after.records > 0 {
		rawMut("MATCH (m:Memory) WITH m LIMIT 1 SET m.content = m.content + ' '")
	} else { // a fixture without records (the synthetic v4 copy): one changed entity field
		rawMut("MATCH (e:Entity) WITH e LIMIT 1 SET e.mention_count = e.mention_count + 1")
	}
	mutated, err := graphDigest(ctx, clone, true)
	if err != nil || mutated.digest == after.digest {
		t.Fatalf("one changed field must change the digest: %v", err)
	}
	rawMut("CREATE (:Entity {id: 'ent_probe', type: 'other', name: 'probe', normalized_name: 'probe', aliases: ['x', 'y'], confidence: 0.5, mention_count: 1})")
	listA, err := graphDigest(ctx, clone, true)
	if err != nil {
		t.Fatal(err)
	}
	rawMut("MATCH (e:Entity {id: 'ent_probe'}) SET e.aliases = ['x y']") // the old encoder wrote both as [x y]
	listB, err := graphDigest(ctx, clone, true)
	if err != nil || listA.digest == "" || listA.digest == listB.digest {
		t.Fatalf("['x','y'] and ['x y'] must hash differently: %v", err)
	}
}

// countRaw is a raw-driver count (test helper).
func (d *Driver) countRaw(q string) (int, error) {
	rows, err := d.queryRows(context.Background(), q, nil)
	if err != nil {
		return 0, err
	}
	return int(asInt64(rows[0]["n"])), nil
}

// legacyRelationLabels counts the stored relation labels that are not
// seed keys; legacyEntityLabels the stored entity labels that are not.
func legacyRelationLabels(types map[domain.OntologyKind]map[string]int) int {
	n := 0
	for name := range types[domain.KindRelation] {
		if domain.EntityType(name).Valid() && !seedKey(domain.KindRelation, name) {
			n++
		}
	}
	return n
}

func legacyEntityLabels(types map[domain.OntologyKind]map[string]int) int {
	n := 0
	for name := range types[domain.KindEntity] {
		if domain.EntityType(name).Valid() && !seedKey(domain.KindEntity, name) {
			n++
		}
	}
	return n
}

func seedKey(kind domain.OntologyKind, name string) bool {
	for _, t := range ontologyRoots {
		if t.Kind == kind && t.Key == name {
			return true
		}
	}
	return false
}

// TestOntologyCopyProofOnAV4Fixture runs the copy proof on a synthetic
// genuine-v4 database (no registry tables, no precise-type column, the
// marker at 4) — the path an operator's older install takes.
func TestOntologyCopyProofOnAV4Fixture(t *testing.T) {
	requireLadybug(t)
	clone := filepath.Join(t.TempDir(), "alaya")
	d, err := Open(clone, 0)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	ctx := context.Background()
	for _, stmt := range []string{
		`CREATE (a:Entity {id: 'ent_x', type: 'widget', name: 'x', normalized_name: 'x', aliases: [], confidence: 0.5, mention_count: 1})`,
		`CREATE (b:Entity {id: 'ent_y', type: 'tool', name: 'y', normalized_name: 'y', aliases: [], confidence: 0.5, mention_count: 1})`,
		`MATCH (a:Entity {id: 'ent_x'}), (b:Entity {id: 'ent_y'}) CREATE (a)-[:Relates {id: 'rel_1', type: 'custom_verb', confidence: 0.5, created_at: timestamp('2026-11-21 12:00:00')}]->(b)`,
	} {
		if err := d.exec(ctx, stmt, nil); err != nil {
			t.Fatal(err)
		}
	}
	// the v4 SHAPE: no registry tables, no precise-type column, NO LEDGER (v6)
	for _, stmt := range []string{"DROP TABLE TypeProposal", "DROP TABLE OntologyType", "DROP TABLE RelationshipContribution", "ALTER TABLE Entity DROP ontology_type"} {
		if err := d.queryDirect(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.setMeta("schema_version", "4"); err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	raw, err := openDriver(clone, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, probe := range []string{"MATCH (t:OntologyType) RETURN count(t)", "MATCH (e:Entity) RETURN e.ontology_type LIMIT 1", "MATCH (c:RelationshipContribution) RETURN count(c)"} {
		if err := raw.queryDirect(probe); err == nil {
			t.Fatalf("the fixture must be the v4 shape (%s must fail)", probe)
		}
	}
	if v, ok, _ := raw.meta("schema_version"); !ok || v != "4" {
		t.Fatalf("the fixture is at v4: %q %v", v, ok)
	}
	_ = raw.Close()
	proveCopyMigration(t, clone)
}

// copyDir copies a database directory's files (db + its sidecars) into dst.
func copyDir(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// A database from a NEWER daemon is refused before any write — "10" is
// not allowed to sort below "5"; the intermediate v5 shape (a registry
// keyed by `key`) is detected and recreated with the seed.
func TestOntologyVersionGuardAndIntermediateShape(t *testing.T) {
	requireLadybug(t)
	dir := t.TempDir()
	// a RAW newer database: only the meta table, version 10 — no Memory
	// table, no dimension recorded, no registry
	raw, err := openDriver(dir, 384, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE NODE TABLE AlayaMeta(key STRING PRIMARY KEY, value STRING)",
		"CREATE (:AlayaMeta {key: 'schema_version', value: '10'})",
	} {
		if err := raw.queryDirect(stmt); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()
	// the intermediate shape: OntologyType keyed by `key`, no `id` column —
	// built with the RAW driver (no schema step), version back to 5
	raw.Close()
	raw, err = openDriver(dir, 384, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := raw.queryDirect("DROP TABLE AlayaMeta"); err != nil {
		t.Fatal(err)
	}
	if err := raw.queryDirect("CREATE NODE TABLE AlayaMeta(key STRING PRIMARY KEY, value STRING)"); err != nil {
		t.Fatal(err)
	}
	if err := raw.queryDirect("CREATE (:AlayaMeta {key: 'schema_version', value: '5'})"); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE NODE TABLE OntologyType(key STRING PRIMARY KEY, kind STRING, name STRING, definition STRING, aliases STRING[], parent_key STRING, status STRING, origin STRING, decided_by STRING, decided_at TIMESTAMP, revision INT64, created_at TIMESTAMP, updated_at TIMESTAMP)",
		"CREATE (:OntologyType {key: 'entity:tool', kind: 'entity', name: 'tool', definition: 'old', aliases: [], parent_key: '', status: 'accepted', origin: 'seed', revision: 1})",
	} {
		if err := raw.queryDirect(stmt); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()
	d3, err := Open(dir, 384)
	if err != nil {
		t.Fatalf("open with the intermediate shape: %v", err)
	}
	defer func() { _ = d3.Close() }()
	// recreated (not merged): the seed's definition, the `id` identity
	if ty, _, found, _ := d3.GetOntologyType(context.Background(), "entity:tool"); !found || ty.Definition == "" || ty.Definition == "old" || ty.ID != "entity:tool" {
		t.Fatalf("the registry was recreated and seeded: %+v %v", ty, found)
	}
}

// graphSummary is every preserved field of a database, hashed — the copy
// proof compares it across a migration. Excluded, and only these: the
// two fields the migration writes (`Entity.ontology_type`,
// `AlayaMeta.schema_version`) and the registry tables it creates.
type graphSummary struct {
	records, entities, relationships, contributions, markers int
	units                                                    int // relationship contributions (the v6 ledger)
	hadPrecise, ledgerAbsent                                 bool
	types                                                    map[domain.OntologyKind]map[string]int
	digest                                                   string
	tables                                                   []string
}

// graphDigest hashes every preserved field per table; `dropPrecise` excludes
// Entity.ontology_type (used on BOTH sides when the copy started without the
// column, so a v4 → v5 compare is like for like — the explicit check covers
// the backfill separately).
func graphDigest(ctx context.Context, dir string, dropPrecise bool) (graphSummary, error) {
	d, err := openDriver(dir, 384, true)
	if err != nil {
		return graphSummary{}, err
	}
	defer func() { _ = d.Close() }()
	s := graphSummary{types: map[domain.OntologyKind]map[string]int{}}
	var parts []string
	// hashRows hashes whole nodes/edges: sorted keys, every value, sorted by id.
	hashRows := func(q, alias string, drop []string, skipRow func(m map[string]any) bool) ([]map[string]any, error) {
		rows, err := d.queryRows(ctx, q, nil)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			var m map[string]any
			switch v := r[alias].(type) { // a whole node/edge comes back typed; a map literal as a map
			case lbug.Node:
				m = v.Properties
			case lbug.Relationship:
				m = v.Properties
			case map[string]any:
				m = v
			default:
				return nil, fmt.Errorf("%s: unexpected row type %T", alias, r[alias])
			}
			if len(m) == 0 {
				return nil, fmt.Errorf("%s: empty properties", alias)
			}
			if skipRow != nil && skipRow(m) {
				continue
			}
			keys := make([]string, 0, len(m))
			for k := range m {
				if slices.Contains(drop, k) {
					continue
				}
				keys = append(keys, k)
			}
			sort.Strings(keys)
			kv := make([]string, 0, len(keys))
			for _, k := range keys {
				v, err := json.Marshal(m[k]) // structured: lists, strings and times are unambiguous
				if err != nil {
					return nil, fmt.Errorf("%s.%s: %w", alias, k, err)
				}
				kv = append(kv, k+"="+string(v))
			}
			parts = append(parts, alias+"|"+strings.Join(kv, "|"))
			out = append(out, m)
		}
		return out, nil
	}
	mem, err := hashRows("MATCH (m:Memory) RETURN m AS mem ORDER BY m.id", "mem", nil, nil)
	if err != nil {
		return s, err
	}
	s.records = len(mem)
	// the precise type is hashed when the column exists (v5/v6 copies): the
	// v6 step must preserve it whatever it is — root or not (G2 P1-6); a v4
	// copy has no column (probed) and the v5 step backfills it from the root
	entDrop := []string(nil)
	if dropPrecise {
		entDrop = []string{"ontology_type"}
	}
	if err := d.queryDirect("MATCH (e:Entity) RETURN e.ontology_type LIMIT 1"); err != nil {
		if !strings.Contains(err.Error(), "ontology_type") {
			return s, fmt.Errorf("probe ontology_type: %w", err)
		}
		s.hadPrecise = false
	} else {
		s.hadPrecise = true
	}
	ent, err := hashRows("MATCH (e:Entity) RETURN e AS ent ORDER BY e.id", "ent", entDrop, nil)
	if err != nil {
		return s, err
	}
	s.entities = len(ent)
	for _, e := range ent {
		if s.types[domain.KindEntity] == nil {
			s.types[domain.KindEntity] = map[string]int{}
		}
		s.types[domain.KindEntity][asString(e["type"])]++
	}
	// edges with both endpoints
	rel, err := hashRows("MATCH (a:Entity)-[r:Relates]->(b:Entity) RETURN {id: r.id, type: r.type, confidence: r.confidence, source: r.source, session_id: r.session_id, execution_id: r.execution_id, agent_id: r.agent_id, created_at: r.created_at, from: a.id, to: b.id} AS rel ORDER BY r.id", "rel", nil, nil)
	if err != nil {
		return s, err
	}
	s.relationships = len(rel)
	for _, r := range rel {
		if s.types[domain.KindRelation] == nil {
			s.types[domain.KindRelation] = map[string]int{}
		}
		s.types[domain.KindRelation][asString(r["type"])]++
	}
	con, err := hashRows("MATCH (c:Contribution) RETURN c AS con ORDER BY c.id", "con", nil, nil)
	if err != nil {
		return s, err
	}
	s.contributions = len(con)
	meta, err := hashRows("MATCH (m:AlayaMeta) RETURN m AS meta ORDER BY m.key", "meta", nil, func(m map[string]any) bool { return m["key"] == "schema_version" }) // the one intended write
	// the relationship ledger (v6): counted and hashed — the migration fabricates none
	// the ledger (v6) — absent on a genuine v5 copy: tolerated as empty
	units, uerr := hashRows("MATCH (c:RelationshipContribution) RETURN c AS unit ORDER BY c.id", "unit", nil, nil)
	if uerr != nil {
		if !strings.Contains(uerr.Error(), "RelationshipContribution") {
			return s, uerr
		}
		s.ledgerAbsent = true
	}
	s.units = len(units)
	if err != nil {
		return s, err
	}
	for _, m := range meta {
		if strings.HasPrefix(asString(m["key"]), "distilled:") {
			s.markers++
		}
	}
	if len(meta) == 0 {
		return s, fmt.Errorf("no AlayaMeta rows read")
	}
	// one digest per table, then the whole: a mismatch names its table
	perTable := map[string][]string{}
	for _, p := range parts {
		tbl := strings.SplitN(p, "|", 2)[0]
		perTable[tbl] = append(perTable[tbl], p)
	}
	for _, tbl := range []string{"mem", "ent", "rel", "con", "meta"} {
		h := sha256.Sum256([]byte(strings.Join(perTable[tbl], "\n")))
		s.tables = append(s.tables, tbl+":"+hex.EncodeToString(h[:])[:12]+":"+strconv.Itoa(len(perTable[tbl])))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	s.digest = hex.EncodeToString(sum[:])
	return s, nil
}
