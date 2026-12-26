// Package ladybug is the ONLY code that imports go-ladybug: the
// production storage driver for alaya, persisting both domains (memory
// records + knowledge graph) in one LadybugDB database directory.
//
// v1 notes (deliberate, isolated behind the alaya driver seam):
//   - keyword lane: whole-query substring CONTAINS over lowercased
//     content — replaced by the native FTS extension (Okapi BM25) in the
//     add-chitta-recall-quality change (archived);
//   - vector lane: cosine computed in-process over stored DOUBLE[]
//     embeddings — replaced by the native vector index in the same change;
//   - engine extensions (FTS/VECTOR/ALGO) are NOT loaded in v1: nothing
//     queries them yet, and loading must be vendored + offline first;
//   - atomicity: composite mutations run inside engine transactions
//     (withTx: BEGIN...COMMIT/ROLLBACK with the connection lock held);
//     the service layer's System.mu serializes logical decisions.
package ladybug

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	lbug "github.com/LadybugDB/go-ladybug"

	"zbot/zh/domain"
)

//go:embed schema.cypher
var schemaFS embed.FS

// schemaVersion bumps when schema.cypher changes shape.
const schemaVersion = "9"

// embeddingDimKey is the meta key recording the embedding dimension at
// creation (dimension mismatch on open = typed unavailable error).
const embeddingDimKey = "embedding_dim"

// DefaultEmbeddingDim is the dimension fixed at database creation: 384
// matches the decided embedding model (fastembed-go + BAAI/bge-small-en-v1.5).
const DefaultEmbeddingDim = 384

// ExtensionDir overrides the vendored-extension search location — the
// directory that HOLDS the extension files (set by the composition root
// from configuration; empty = the exe-dir entries, then the cwd walk).
var ExtensionDir string

// Driver implements alaya's package-private driver interface over a
// LadybugDB database directory.
type Driver struct {
	mu sync.Mutex // serializes logical write operations
	db *lbug.Database
	// conn is the single connection; Ladybug connections are not safe
	// for concurrent use from multiple goroutines without external
	// locking.
	conn *lbug.Connection
}

// Open opens (creating if needed) the alaya database at dir.
func Open(dir string, embeddingDim int) (*Driver, error) {
	return openDriver(dir, embeddingDim, false)
}

func openDriver(dir string, embeddingDim int, raw bool) (*Driver, error) {
	if embeddingDim <= 0 {
		embeddingDim = DefaultEmbeddingDim
	}
	// The database itself lives at <dir>/db so Ladybug's WAL sidecar
	// (<db>.wal) stays INSIDE the alaya directory — alaya data must
	// never land outside <data-dir>/alaya/.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "create alaya dir %s: %v", dir, err)
	}
	dbPath := filepath.Join(dir, "db")
	// Ladybug requires the database path itself to not exist on first
	// creation (it creates the directory); re-opening an existing
	// database directory works. Normalize the empty-dir case.
	if entries, err := os.ReadDir(dbPath); err == nil && len(entries) == 0 {
		if err := os.Remove(dbPath); err != nil {
			return nil, domain.NewAlayaError(domain.ErrUnavailable, "clear empty db dir %s: %v", dbPath, err)
		}
	}
	db, err := lbug.OpenDatabase(dbPath, lbug.DefaultSystemConfig())
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "open alaya database %s: %v", dir, err)
	}
	conn, err := lbug.OpenConnection(db)
	if err != nil {
		db.Close()
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "connect alaya database: %v", err)
	}
	d := &Driver{db: db, conn: conn}
	if err := d.loadNativeExtensions(); err != nil {
		conn.Close()
		db.Close()
		return nil, err
	}
	if raw {
		return d, nil
	}
	if err := d.initSchema(embeddingDim); err != nil {
		conn.Close()
		db.Close()
		return nil, err
	}
	return d, nil
}

// vendoredExtensions maps the native extensions alaya uses to their
// vendored library files under third_party/ladybug-ext (fetched once by
// `task setup:alaya`; the daemon never downloads at runtime).
var vendoredExtensions = map[string]string{
	"fts":    "libfts.lbug_extension",
	"vector": "libvector.lbug_extension",
}

// loadNativeExtensions pre-dlopens and loads the vendored FTS and
// VECTOR extensions (keyword lane = Okapi BM25; vector lane = native
// index). ALGO (graph algorithms) is NOT loaded — it belongs to the
// graph-accuracy change.
//
// Two facts an operator needs when this fails, learned the hard way:
//
//   - The ENGINE loads an official extension from ~/.lbdb/extension/
//     <dir-version>/<os>_<arch>/<name>/ — the ENGINE's directory version, not
//     CALL db_version() (0.22.0 for engine 0.22.3); lbug-setup discovers it — its own installed cache — and
//     refuses one that is not there ("is an official extension and has
//     not been installed"), no matter that the vendored copy was dlopened
//     and resident. Preloading the vendored file only fixes engine-symbol
//     resolution; it never satisfies the engine's lookup. `task
//     setup:alaya` warms that cache (INSTALL) once per machine and home.
//   - Map iteration order made "which extension failed" vary per run.
//     The order is now fixed so a failure names the same extension every
//     time, and the error names the real cause.
func (d *Driver) loadNativeExtensions() error {
	for _, name := range []string{"fts", "vector"} {
		file := vendoredExtensions[name]
		path := resolveVendored(file)
		if path == "" {
			return domain.NewAlayaError(domain.ErrUnavailable, "%v", errVendoredMissing(file))
		}
		if err := preloadGlobal(path); err != nil {
			return err
		}
		if err := d.exec(context.Background(), "LOAD EXTENSION "+strings.ToUpper(name), nil); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "load %s extension: %v — the engine loads official extensions from ~/.lbdb/extension/<version>/ (its own cache, warmed once by `task setup:alaya`); the vendored copy at %s is preloaded for symbol resolution only and cannot satisfy that lookup", name, err, path)
		}
	}
	return nil
}

// initSchema applies schema.cypher idempotently and checks the recorded
// embedding dimension (never a silent re-index). On a database from
// before the renames the legacy meta table (KhoshaMeta at v3, ChittaMeta
// at v2) is renamed into AlayaMeta FIRST (v2/v3 → v4) — before
// schema.cypher would pre-create
// an empty AlayaMeta, and before the dimension check and the distiller
// markers read it: reading meta from an empty table would write the
// configured dimension over the recorded one and re-distill every
// session (G1 P0).
func (d *Driver) initSchema(embeddingDim int) error {
	// A database from a NEWER daemon is refused HERE — before the legacy meta
	// rename/carry (which merges rows and drops tables), any schema DDL, the
	// dimension write or the ontology step — numerically ("10" must not sort
	// below "5"); for the REFUSAL the marker is read from EVERY meta table
	// that exists and the highest wins (a pre-rename database keeps it under
	// its legacy name); an unparseable marker reads as the oldest (G2 P1-6,
	// G2c P1-1).
	ver, hasVer, err := d.effectiveVersionAtOpen()
	if err != nil {
		return err
	}
	if hasVer && schemaNumber(ver) > schemaNumber(schemaVersion) {
		return domain.NewAlayaError(domain.ErrUnavailable, "database is at schema version %s, newer than this daemon's %s", ver, schemaVersion)
	}
	legacyTable, legacy, err := d.legacyMeta()
	if err != nil {
		return err
	}
	if legacy != nil {
		if err := d.renameLegacyMeta(context.Background(), legacyTable, legacy); err != nil {
			return err
		}
	}
	// The MIGRATION selection reads the marker that SURVIVED the carry (the
	// current table's; the carry keeps existing keys) — never the highest:
	// a stale legacy marker must not skip a required step (G2d P1-1).
	ver, hasVer, err = d.versionAtOpen()
	if err != nil {
		return err
	}
	schema, err := schemaFS.ReadFile("schema.cypher")
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "read schema: %v", err)
	}
	// Strip `--` comments (whole lines and trailing — trailing comments
	// may contain semicolons, so strip BEFORE splitting on `;`).
	var statements []string
	for _, line := range strings.Split(string(schema), "\n") {
		if idx := strings.Index(line, "--"); idx >= 0 {
			line = line[:idx]
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		statements = append(statements, line)
	}
	schemaText := strings.Join(statements, "\n")
	schemaText = strings.ReplaceAll(schemaText, "%EMB_DIM%", fmt.Sprintf("%d", embeddingDim))
	for _, stmt := range strings.Split(schemaText, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		res, err := d.conn.Query(stmt)
		if err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "schema statement failed: %v\n%s", err, stmt)
		}
		res.Close()
	}
	// Schema version + embedding dimension bookkeeping.
	dim, ok, err := d.meta(embeddingDimKey)
	if err != nil {
		return err
	}
	if ok {
		if dim != fmt.Sprintf("%d", embeddingDim) {
			return domain.NewAlayaError(domain.ErrUnavailable,
				"embedding dimension mismatch: database was created with %s, configured %d; rebuild required (never a silent re-index)", dim, embeddingDim)
		}
	} else {
		if err := d.setMeta(embeddingDimKey, fmt.Sprintf("%d", embeddingDim)); err != nil {
			return err
		}
	}
	// v1 → v2 migration: v1 declared embedding DOUBLE[]; v2 fixes
	// FLOAT[E] for the native vector index. The engine cannot ALTER a
	// column's type, so the Memory table is rebuilt (rows copied through
	// Go) — embeddings were never written in v1, so nothing is lost. (A
	// v1 database runs it after the meta rename, so its markers are
	// already in AlayaMeta; the migration writes its version marker
	// there too. v2 and v3 differ only in the meta table's name.)
	// The v1→v2 rebuild copies rows through Go with the current column list,
	// so the realm columns must exist on the OLD table too (idempotent: it
	// runs again after the rebuild for the recreated one — R1).
	if err := d.ensureRealmColumns(context.Background()); err != nil { // ctx-ok: F-17 schema step at open
		return err
	}
	// The validity columns (v8, X3) too: every read names them, so they must
	// exist on the OLD table before any reopen reads it, and on the rebuilt one.
	if err := d.ensureValidityColumns(); err != nil {
		return err
	}
	// The recall clock (v9) for the same reason: every read names it.
	if err := d.ensureRecallColumn(); err != nil {
		return err
	}
	if hasVer && ver == "1" {
		if err := d.migrateV1toV2(embeddingDim); err != nil {
			return err
		}
	}
	// The ontology registry (v5): seed the roots and register every type
	// name already stored — idempotent MERGEs, no row rewritten
	// (knowledge-ontology D-O2/D-O3). A fresh database seeds; an older one
	// seeds and registers; a current one finds everything present.
	recreated, err := d.ensureOntologyShape()
	if err != nil {
		return err
	}
	if recreated || !hasVer || schemaNumber(ver) < 5 {
		// The ontology registry (v5): seed the roots, add Entity.ontology_type
		// and register every type name already stored — idempotent, no
		// existing field rewritten (knowledge-ontology D-O2/D-O3, G1 P1-9).
		if err := d.seedOntology(context.Background()); err != nil { // ctx-ok: F-17 schema step at open
			return err
		}
		if err := d.ensureOntologyTypeColumn(context.Background()); err != nil { // ctx-ok: F-17 schema step at open
			return err
		}
		if err := d.registerLegacyTypes(context.Background()); err != nil { // ctx-ok: F-17 schema step at open
			return err
		}
	}
	// The relationship contribution ledger (v6): the table comes from
	// schema.cypher (IF NOT EXISTS — proven idempotent) and the step has no
	// backfill — legacy edges gain NO fabricated evidence (distill-relations
	// D-R10); the marker is stamped at the end of initSchema.
	//
	// Realms (v7, knowledge-graph R1): Memory.realm, Relates.realm,
	// Entity.realm / visible_in / private — added when absent, empty on
	// every existing row. The boot backfill (the composition root alone may
	// read both stores) assigns them; an unassigned row is the operator's
	// to see and no scope's (domain.ScopeSet.SeesRecord).
	if err := d.ensureRealmColumns(context.Background()); err != nil { // ctx-ok: F-17 schema step at open
		return err
	}
	// Validity (v8, X3): Memory.valid_from / valid_to, nullable, empty on
	// every existing row; a correction's target gets valid_to from now on.
	if err := d.ensureValidityColumns(); err != nil {
		return err
	}
	// Recall clock (v9, F): Memory.last_recalled_at, null until a recall returns
	// the row; every read names it, so it exists before the first read.
	if err := d.ensureRecallColumn(); err != nil {
		return err
	}
	// Mentions (v7, Q2): the read index beside the entities array — written on
	// every create and merge from now on; this one pass fills the rows that
	// predate it (idempotent: a missing edge only).
	if err := d.queryDirect("MATCH (m:Memory), (e:Entity) WHERE e.id IN m.entities AND NOT EXISTS { MATCH (m)-[:Mentions]->(e) } CREATE (m)-[:Mentions {created_at: m.created_at}]->(e)"); err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "backfill mentions: %v", err)
	}
	if err := d.queryDirect(`CALL CREATE_FTS_INDEX('Memory', 'mem_fts', ['normalized_content'], stemmer := 'porter')`); err != nil {
		if !strings.Contains(err.Error(), "already exists") {
			return domain.NewAlayaError(domain.ErrUnavailable, "create FTS index: %v", err)
		}
	}
	if err := d.queryDirect(`CALL CREATE_VECTOR_INDEX('Memory', 'mem_vec', 'embedding')`); err != nil {
		if !strings.Contains(err.Error(), "already exists") {
			return domain.NewAlayaError(domain.ErrUnavailable, "create vector index: %v", err)
		}
	}
	return d.setMeta("schema_version", schemaVersion)
}

func (d *Driver) meta(key string) (string, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	res, err := d.conn.Query(fmt.Sprintf(`MATCH (m:AlayaMeta {key: '%s'}) RETURN m.value AS value`, key))
	if err != nil {
		return "", false, domain.NewAlayaError(domain.ErrUnavailable, "meta read: %v", err)
	}
	defer res.Close()
	if !res.HasNext() {
		return "", false, nil
	}
	tuple, err := res.Next()
	if err != nil {
		return "", false, domain.NewAlayaError(domain.ErrUnavailable, "meta next: %v", err)
	}
	defer tuple.Close()
	v, err := tuple.GetAsMap()
	if err != nil {
		return "", false, domain.NewAlayaError(domain.ErrUnavailable, "meta map: %v", err)
	}
	s, _ := v["value"].(string)
	return s, true, nil
}

func (d *Driver) setMeta(key, value string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	res, err := d.conn.Query(fmt.Sprintf(
		`MERGE (m:AlayaMeta {key: '%s'}) SET m.value = '%s'`, key, value))
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "meta write: %v", err)
	}
	res.Close()
	return nil
}

// withTx runs fn inside one engine transaction on the single
// connection, holding the connection lock for the whole sequence (no
// statement interleaving). Panics roll back via the deferred handler.
func (d *Driver) withTx(ctx context.Context, fn func() error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn == nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "alaya database is closed")
	}
	run := func(stmt string) error {
		res, err := d.conn.Query(stmt)
		if err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "%s: %v", stmt, err)
		}
		res.Close()
		return nil
	}
	if err := run("BEGIN TRANSACTION"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = run("ROLLBACK")
		}
	}()
	// fn must use the *Locked variants only.
	if err := fn(); err != nil {
		return err
	}
	if err := run("COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
}

// Close releases the connection and database.
func (d *Driver) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn != nil {
		d.conn.Close()
		d.conn = nil
	}
	if d.db != nil {
		d.db.Close()
		d.db = nil
	}
	return nil
}

// exec runs one write statement with parameter binding. It takes the
// connection lock: the single cgo connection is unsafe for concurrent
// use, and every driver operation funnels through exec/queryRows.
func (d *Driver) exec(ctx context.Context, cypher string, args map[string]any) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn == nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "alaya database is closed")
	}
	if err := ctx.Err(); err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "cancelled: %v", err)
	}
	stmt, err := d.conn.Prepare(cypher)
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "prepare: %v", err)
	}
	defer stmt.Close()
	res, err := d.conn.Execute(stmt, args)
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "execute: %v", err)
	}
	res.Close()
	return nil
}

// queryRows runs a read query and maps each row via GetAsMap.
func (d *Driver) queryRows(ctx context.Context, cypher string, args map[string]any) ([]map[string]any, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn == nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "alaya database is closed")
	}
	if err := ctx.Err(); err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "cancelled: %v", err)
	}
	var res *lbug.QueryResult
	var err error
	if args == nil {
		res, err = d.conn.Query(cypher)
	} else {
		stmt, perr := d.conn.Prepare(cypher)
		if perr != nil {
			return nil, domain.NewAlayaError(domain.ErrUnavailable, "prepare: %v", perr)
		}
		defer stmt.Close()
		res, err = d.conn.Execute(stmt, args)
	}
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "query: %v", err)
	}
	defer res.Close()
	var rows []map[string]any
	for res.HasNext() {
		tuple, terr := res.Next()
		if terr != nil {
			return nil, domain.NewAlayaError(domain.ErrUnavailable, "row: %v", terr)
		}
		m, merr := tuple.GetAsMap()
		tuple.Close()
		if merr != nil {
			return nil, domain.NewAlayaError(domain.ErrUnavailable, "row map: %v", merr)
		}
		rows = append(rows, m)
	}
	return rows, nil
}

// migrateV1toV2 rebuilds the Memory table at the fixed embedding
// dimension, preserving every record and contribution.
func (d *Driver) migrateV1toV2(embeddingDim int) error {
	rows, err := d.queryRows(context.Background(), "MATCH (m:Memory) RETURN "+memoryColumns, nil)
	if err != nil {
		return err
	}
	records := make([]domain.MemoryRecord, 0, len(rows))
	for _, row := range rows {
		records = append(records, rowToRecord(row))
	}
	contribRows, err := d.queryRows(context.Background(), `
		MATCH (c:Contribution)
		RETURN c.id AS id, c.record_id AS record_id, c.source AS source,
		       c.session_id AS session_id, c.execution_id AS execution_id,
		       c.message_seq AS message_seq, c.content_hash AS content_hash,
		       c.created_at AS created_at`, nil)
	if err != nil {
		return err
	}
	contribs := make([]*domain.MemoryContribution, 0, len(contribRows))
	for _, row := range contribRows {
		c := &domain.MemoryContribution{
			RecordID:    asString(row["record_id"]),
			Source:      domain.MemorySource(asString(row["source"])),
			SessionID:   asString(row["session_id"]),
			ExecutionID: asString(row["execution_id"]),
			ContentHash: asString(row["content_hash"]),
		}
		if seq, ok := row["message_seq"].(int64); ok {
			c.MessageSeq = &seq
		}
		c.CreatedAt, _ = asTime(row["created_at"])
		contribs = append(contribs, c)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	// Index ops require auto-transaction mode; the whole migration is
	// idempotent per statement (IF NOT EXISTS recreations) and guarded by
	// the version marker, so a mid-failure simply leaves the version at 1
	// and the next open retries.
	rollback := true
	defer func() {
		if rollback {
			_, _ = d.conn.Query("ROLLBACK")
		}
	}()
	// Indexes and the Mentions rel reference the Memory table; drop them
	// first (recreated by initSchema after the migration). Best-effort:
	// true v1 databases never had the indexes.
	for _, drop := range []string{
		"CALL DROP_VECTOR_INDEX('Memory', 'mem_vec')",
		"CALL DROP_FTS_INDEX('Memory', 'mem_fts')",
	} {
		if _, err := d.conn.Query(drop); err != nil {
			// A true v1 database never had the indexes, and the engine says so
			// in its own words ("Table Memory doesn't have an index with name
			// mem_vec") — found by the column-faithful v1 fixture
			// (rename-khosha-alaya G2); anything else is a real failure.
			if e := err.Error(); !strings.Contains(e, "does not exist") && !strings.Contains(e, "doesn't have an index") {
				return domain.NewAlayaError(domain.ErrUnavailable, "migrate %s: %v", drop, err)
			}
		}
	}
	if _, err := d.conn.Query("BEGIN TRANSACTION"); err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "migrate begin: %v", err)
	}
	for _, drop := range []string{"DROP TABLE Mentions", "DROP TABLE Memory", "DROP TABLE Contribution"} {
		if _, err := d.conn.Query(drop); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "migrate %s: %v", drop, err)
		}
	}
	if _, err := d.conn.Query(fmt.Sprintf("CREATE NODE TABLE Memory(id STRING PRIMARY KEY, kind STRING, content STRING, normalized_content STRING, tags STRING[], confidence DOUBLE, subject STRING, status STRING, realm STRING DEFAULT '', valid_from TIMESTAMP, valid_to TIMESTAMP, supersedes STRING, superseded_by STRING, entities STRING[], mention_count INT64, last_confirmed_at TIMESTAMP, source STRING, session_id STRING, execution_id STRING, agent_id STRING, message_seq INT64, created_at TIMESTAMP, updated_at TIMESTAMP, embedding FLOAT[%d])", embeddingDim)); err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "migrate create: %v", err)
	}
	if _, err := d.conn.Query("CREATE REL TABLE Mentions(FROM Memory TO Entity, created_at TIMESTAMP)"); err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "migrate mentions: %v", err)
	}
	if _, err := d.conn.Query("CREATE NODE TABLE Contribution(id STRING PRIMARY KEY, record_id STRING, source STRING, session_id STRING, execution_id STRING, message_seq INT64, content_hash STRING, created_at TIMESTAMP)"); err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "migrate contributions: %v", err)
	}
	for i := range records {
		rec := &records[i]
		if err := d.execLocked(context.Background(), createRecordCypher(), recordArgs(rec)); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "migrate record: %v", err)
		}
		if err := d.setRecordListsLocked(context.Background(), rec); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "migrate record lists: %v", err)
		}
	}
	for _, c := range contribs {
		if err := d.putContributionLocked(context.Background(), c); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "migrate contribution: %v", err)
		}
	}
	if _, err := d.conn.Query("COMMIT"); err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "migrate commit: %v", err)
	}
	rollback = false
	// d.mu is held here — set the version directly, not via setMeta
	// (which re-locks; that self-deadlocked).
	res, err := d.conn.Query(`MERGE (m:AlayaMeta {key: 'schema_version'}) SET m.value = '2'`)
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "migrate version marker: %v", err)
	}
	res.Close()
	return nil
}

// exeDir is the directory of the running binary, symlinks resolved —
// the daemon built in place (daemon/bin/zbotd) finds its extensions from
// any working directory. Empty when neither can be determined; the exe
// entries are then skipped (cli-lifecycle D-M5).
var exeDir = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe)
}()

// vendoredDirs lists where the vendored extensions may live, in order:
// the override, then NEXT TO THE BINARY (the binary and its third_party
// are version-coupled, so the exe dir outranks a cwd from another
// checkout), then the working-directory walk of the test and air layouts.
func vendoredDirs(exeDir string) []string {
	var dirs []string
	if ExtensionDir != "" {
		dirs = append(dirs, ExtensionDir)
	}
	if exeDir != "" {
		dirs = append(dirs, filepath.Join(exeDir, "third_party", "ladybug-ext"), filepath.Join(exeDir, "..", "third_party", "ladybug-ext"))
	}
	// Then walk UP from the working directory until a vendored directory is
	// found — depth-independent, so the package can live at any level of
	// the tree (it moved from the donor's alaya/ to shards/memory/alaya)
	// and still find third_party/ in a checkout. Bounded so a
	// runaway walk cannot escape the filesystem root.
	if d := driverModuleVendored(); d != "" {
		dirs = append(dirs, d)
	}
	dirs = append(dirs, ancestorsWithVendored()...)
	return dirs
}

// ancestorsWithVendored lists third_party/ladybug-ext under the working
// directory and each of its ancestors (nearest first), bounded so a
// runaway walk cannot escape the filesystem root. The standalone
// driver module (no ancestors hold the extensions) falls through to
// the module-location walk below.
func ancestorsWithVendored() []string {
	var out []string
	dir, err := os.Getwd()
	if err != nil {
		return nil
	}
	for i := 0; i < 8 && dir != ""; i++ {
		out = append(out, filepath.Join(dir, "third_party", "ladybug-ext"))
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return out
}

// driverModuleVendored resolves the vendored-extension directory beside the
// LadybugDB driver module itself (go list -m), so the walk does not depend
// on where THIS package sits relative to the driver. Empty when the module
// is not resolvable (go list unavailable) — the caller falls through.
//
// Resolved once per process (sync.Once): it execs `go list -m`, which
// is slow and environment-sensitive, and the driver's location does not
// change while the process runs. Empty when the module is not
// resolvable; the caller falls through to the ancestor walk.
var driverModuleVendoredOnce sync.Once
var driverModuleVendoredDir string

func driverModuleVendored() string {
	driverModuleVendoredOnce.Do(func() {
		out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/LadybugDB/go-ladybug").Output()
		if err != nil {
			return
		}
		dir := strings.TrimSpace(string(out))
		if dir == "" {
			return
		}
		driverModuleVendoredDir = filepath.Join(dir, "..", "ladybug-ext")
	})
	return driverModuleVendoredDir
}

// resolveVendoredFrom finds the extension library given the binary's
// directory; resolveVendored is the production caller.
func resolveVendoredFrom(exeDir, file string) string {
	for _, dir := range vendoredDirs(exeDir) {
		p := filepath.Join(dir, file)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// errVendoredMissing names where the extension was looked for, so a
// typo'd alaya.extension_dir is diagnosable.
func errVendoredMissing(file string) error {
	dirs := vendoredDirs(exeDir)
	return fmt.Errorf("vendored extension %s missing — looked in %s (alaya.extension_dir: %q); run `task setup:alaya` for the checkout layout", file, strings.Join(dirs, ", "), ExtensionDir)
}

// resolveVendored finds the extension library (see vendoredDirs).
func resolveVendored(file string) string {
	return resolveVendoredFrom(exeDir, file)
}

// MarkDistilled records the distiller checkpoint in AlayaMeta.
func (d *Driver) MarkDistilled(ctx context.Context, sessionID string, attempts int, deadLetter bool) error {
	return d.writeMarker(ctx, sessionID, domain.DistillationMarker{Attempts: attempts, DeadLetter: deadLetter, At: time.Now().UTC()})
}

// MarkDistillationFailure is MarkDistilled with the failure's reason (A3).
func (d *Driver) MarkDistillationFailure(ctx context.Context, sessionID string, attempts int, deadLetter bool, reason, errorCode string) error {
	return d.writeMarker(ctx, sessionID, domain.DistillationMarker{Attempts: attempts, DeadLetter: deadLetter, At: time.Now().UTC(), Reason: reason, ErrorCode: errorCode})
}

func (d *Driver) writeMarker(ctx context.Context, sessionID string, m domain.DistillationMarker) error {
	b, _ := json.Marshal(m)
	return d.setMeta("distilled:"+sessionID, string(b))
}

// ClearDistillationMarker removes a failed session's marker (the re-queue).
func (d *Driver) ClearDistillationMarker(ctx context.Context, sessionID string) error {
	return d.exec(ctx, `MATCH (m:AlayaMeta {key: $key}) DELETE m`, map[string]any{"key": "distilled:" + sessionID})
}

// DistillationMarkers returns every checkpoint keyed by session id.
func (d *Driver) DistillationMarkers(ctx context.Context) (map[string]domain.DistillationMarker, error) {
	rows, err := d.queryRows(ctx,
		"MATCH (m:AlayaMeta) WHERE m.key STARTS WITH 'distilled:' RETURN m.key AS k, m.value AS v", nil)
	if err != nil {
		return nil, err
	}
	out := map[string]domain.DistillationMarker{}
	for _, row := range rows {
		var m domain.DistillationMarker
		if err := json.Unmarshal([]byte(asString(row["v"])), &m); err != nil {
			continue
		}
		out[strings.TrimPrefix(asString(row["k"]), "distilled:")] = m
	}
	return out, nil
}

// queryDirect runs a parameterless statement via conn.Query (some CALL
// statements reject the prepared path).
func (d *Driver) queryDirect(cypher string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn == nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "alaya database is closed")
	}
	res, err := d.conn.Query(cypher)
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "query: %v", err)
	}
	res.Close()
	return nil
}

// queryRowLocked reads ONE row without taking the connection lock —
// for use only inside withTx (which already holds it).
func (d *Driver) queryRowLocked(ctx context.Context, cypher string, args map[string]any) (map[string]any, error) {
	if d.conn == nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "alaya database is closed")
	}
	stmt, err := d.conn.Prepare(cypher)
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "prepare: %v", err)
	}
	defer stmt.Close()
	res, err := d.conn.Execute(stmt, args)
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "query: %v", err)
	}
	defer res.Close()
	if !res.HasNext() {
		return nil, nil
	}
	tuple, err := res.Next()
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "row: %v", err)
	}
	defer tuple.Close()
	m, err := tuple.GetAsMap()
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "row map: %v", err)
	}
	return m, nil
}

// execLocked runs WITHOUT taking the connection lock — for use only
// inside withTx (which already holds it).
func (d *Driver) execLocked(ctx context.Context, cypher string, args map[string]any) error {
	if d.conn == nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "alaya database is closed")
	}
	stmt, err := d.conn.Prepare(cypher)
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "prepare: %v", err)
	}
	defer stmt.Close()
	res, err := d.conn.Execute(stmt, args)
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "execute: %v", err)
	}
	res.Close()
	return nil
}

// --- scan helpers -----------------------------------------------------------

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asStrings(v any) []string {
	switch arr := v.(type) {
	case []string:
		return arr
	case []any:
		out := make([]string, 0, len(arr))
		for _, x := range arr {
			out = append(out, asString(x))
		}
		return out
	}
	return nil
}

func asFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32: // FLOAT[E] columns come back as float32 — zero before (MMR read all-zero vectors)
		return float64(x)
	case int64:
		return float64(x)
	}
	return 0
}

func asInt64(v any) int64 {
	if i, ok := v.(int64); ok {
		return i
	}
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return 0
}

func asTime(v any) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t.UTC(), true
	case string:
		if parsed, err := time.Parse(time.RFC3339, t); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

// --- cursor (opaque keyset: base64 "unixnano|id") ---------------------------

func encodeCursor(t time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d|%s", t.Truncate(time.Microsecond).UnixNano(), id)))
}

func decodeCursor(c string) (time.Time, string, bool) {
	if c == "" {
		return time.Time{}, "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, "", false
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, "", false
	}
	var ns int64
	if _, err := fmt.Sscanf(parts[0], "%d", &ns); err != nil {
		return time.Time{}, "", false
	}
	return time.Unix(0, ns).UTC(), parts[1], true
}

// DebugQuery exposes raw query access for tests (v1-marker forgery in
// the migration test) and operational maintenance.
func (d *Driver) DebugQuery(cypher string, args map[string]any) ([]map[string]any, error) {
	return d.queryRows(context.Background(), cypher, args)
}

// versionAtOpen reads the CURRENT meta table's marker (after the legacy
// rename/carry); no table means no version (a fresh database).
func (d *Driver) versionAtOpen() (string, bool, error) {
	res, err := d.conn.Query(`MATCH (m:` + metaTable + ` {key: 'schema_version'}) RETURN m.value AS value`)
	if err != nil {
		if strings.Contains(err.Error(), "does not exist") {
			return "", false, nil
		}
		return "", false, domain.NewAlayaError(domain.ErrUnavailable, "version read: %v", err)
	}
	defer res.Close()
	if !res.HasNext() {
		return "", false, nil
	}
	tuple, err := res.Next()
	if err != nil {
		return "", false, domain.NewAlayaError(domain.ErrUnavailable, "version next: %v", err)
	}
	defer tuple.Close()
	v, err := tuple.GetAsMap()
	if err != nil {
		return "", false, domain.NewAlayaError(domain.ErrUnavailable, "version map: %v", err)
	}
	s, _ := v["value"].(string)
	return s, true, nil
}

// effectiveVersionAtOpen reads the recorded schema version before any
// schema step, from the current meta table and every legacy one that
// still exists (the highest wins — a newer daemon's marker is never
// hidden behind an older table); no table means no version (a fresh
// database). Read-only.
func (d *Driver) effectiveVersionAtOpen() (string, bool, error) {
	best, found := "", false
	for _, table := range append([]string{metaTable}, legacyTables...) {
		res, err := d.conn.Query(fmt.Sprintf(`MATCH (m:%s {key: 'schema_version'}) RETURN m.value AS value`, table))
		if err != nil {
			if strings.Contains(err.Error(), "does not exist") {
				continue
			}
			return "", false, domain.NewAlayaError(domain.ErrUnavailable, "version read: %v", err)
		}
		for res.HasNext() {
			tuple, err := res.Next()
			if err != nil {
				res.Close()
				return "", false, domain.NewAlayaError(domain.ErrUnavailable, "version next: %v", err)
			}
			v, err := tuple.GetAsMap()
			tuple.Close()
			if err != nil {
				res.Close()
				return "", false, domain.NewAlayaError(domain.ErrUnavailable, "version map: %v", err)
			}
			s, _ := v["value"].(string)
			if !found || schemaNumber(s) > schemaNumber(best) {
				best, found = s, true
			}
		}
		res.Close()
	}
	return best, found, nil
}

// schemaNumber is the version marker as a number (an unparseable marker
// reads as 0 — the oldest, so every guarded step runs).
func schemaNumber(v string) int {
	n := 0
	for _, r := range v {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// ensureRealmColumns adds the v7 realm columns when absent (R1): probe,
// ALTER ADD — the ontology_type precedent. Existing rows stay empty until
// the boot backfill assigns them; nothing is rewritten here.
func (d *Driver) ensureRealmColumns(ctx context.Context) error {
	for _, step := range []struct {
		probe, alter string
	}{
		{"MATCH (m:Memory) RETURN m.realm AS realm LIMIT 1", "ALTER TABLE Memory ADD realm STRING DEFAULT ''"},
		{"MATCH ()-[r:Relates]->() RETURN r.realm AS realm LIMIT 1", "ALTER TABLE Relates ADD realm STRING DEFAULT ''"},
		{"MATCH (e:Entity) RETURN e.realm AS realm LIMIT 1", "ALTER TABLE Entity ADD realm STRING DEFAULT ''"},
		{"MATCH (e:Entity) RETURN e.visible_in AS v LIMIT 1", "ALTER TABLE Entity ADD visible_in STRING[]"},
		{"MATCH (e:Entity) RETURN e.private AS p LIMIT 1", "ALTER TABLE Entity ADD private BOOLEAN DEFAULT false"},
	} {
		if _, err := d.queryRows(ctx, step.probe, nil); err != nil {
			if !strings.Contains(err.Error(), "Cannot find property") && !strings.Contains(err.Error(), "not found") && !strings.Contains(err.Error(), "does not have") {
				return domain.NewAlayaError(domain.ErrUnavailable, "probe %s: %v", step.alter, err)
			}
			if err := d.queryDirect(step.alter); err != nil {
				return domain.NewAlayaError(domain.ErrUnavailable, "%s: %v", step.alter, err)
			}
		}
	}
	return nil
}

// RealmBackfillRows reports every row with no realm yet (R1): the
// records and edges with their session and references, the entities.
func (d *Driver) RealmBackfillRows(ctx context.Context) (domain.RealmBackfill, error) {
	var b domain.RealmBackfill
	recs, err := d.queryRows(ctx, `MATCH (m:Memory) WHERE m.realm IS NULL OR m.realm = ''
		RETURN m.id AS id, m.session_id AS session_id, m.entities AS entities, m.created_at AS created_at`, nil)
	if err != nil {
		return b, domain.NewAlayaError(domain.ErrUnavailable, "backfill records: %v", err)
	}
	for _, row := range recs {
		r := domain.RealmBackfillRecord{ID: asString(row["id"]), SessionID: asString(row["session_id"]), Entities: asStrings(row["entities"])}
		r.CreatedAt, _ = asTime(row["created_at"])
		b.Records = append(b.Records, r)
	}
	rels, err := d.queryRows(ctx, `MATCH (a:Entity)-[r:Relates]->(b:Entity) WHERE r.realm IS NULL OR r.realm = ''
		RETURN r.id AS id, a.id AS from_id, b.id AS to_id, r.session_id AS session_id, r.created_at AS created_at`, nil)
	if err != nil {
		return b, domain.NewAlayaError(domain.ErrUnavailable, "backfill relationships: %v", err)
	}
	for _, row := range rels {
		e := domain.RealmBackfillEdge{ID: asString(row["id"]), From: asString(row["from_id"]), To: asString(row["to_id"]), SessionID: asString(row["session_id"])}
		e.CreatedAt, _ = asTime(row["created_at"])
		b.Relationships = append(b.Relationships, e)
	}
	ents, err := d.queryRows(ctx, `MATCH (e:Entity) WHERE e.realm IS NULL OR e.realm = '' RETURN e.id AS id`, nil)
	if err != nil {
		return b, domain.NewAlayaError(domain.ErrUnavailable, "backfill entities: %v", err)
	}
	for _, row := range ents {
		b.EntityIDs = append(b.EntityIDs, asString(row["id"]))
	}
	return b, nil
}

// AssignRealms writes the service's decision in UNWIND batches (R1).
func (d *Driver) AssignRealms(ctx context.Context, a domain.RealmAssignment) error {
	// The engine binds a list of MAPS to $rows, never a list of structs.
	batch := func(cypher, kind string, m map[string]domain.MemoryRealm) error {
		rows := make([]map[string]any, 0, len(m))
		for id, r := range m {
			rows = append(rows, map[string]any{"ID": id, "Realm": string(r)})
		}
		for start := 0; start < len(rows); start += 500 {
			end := start + 500
			if end > len(rows) {
				end = len(rows)
			}
			if err := d.exec(ctx, cypher, map[string]any{"rows": rows[start:end]}); err != nil {
				return domain.NewAlayaError(domain.ErrUnavailable, "assign %s realms: %v", kind, err)
			}
		}
		return nil
	}
	if err := batch(`UNWIND $rows AS r MATCH (m:Memory {id: r.ID}) SET m.realm = r.Realm`, "record", a.Records); err != nil {
		return err
	}
	if err := batch(`UNWIND $rows AS r MATCH ()-[e:Relates {id: r.ID}]->() SET e.realm = r.Realm`, "relationship", a.Relationships); err != nil {
		return err
	}
	// The engine cannot bind an EMPTY list (the live backfill failed on an
	// entity with no reference left): every entity's visibility carries at
	// least its own realm — an entity is visible where it was born.
	ents := make([]map[string]any, 0, len(a.Entities))
	for id, e := range a.Entities {
		v := make([]string, 0, len(e.VisibleIn)+1)
		v = append(v, string(e.Realm))
		for _, r := range e.VisibleIn {
			if r != e.Realm {
				v = append(v, string(r))
			}
		}
		ents = append(ents, map[string]any{"ID": id, "Realm": string(e.Realm), "VisibleIn": v})
	}
	for start := 0; start < len(ents); start += 500 {
		end := start + 500
		if end > len(ents) {
			end = len(ents)
		}
		if err := d.exec(ctx, `UNWIND $rows AS r MATCH (e:Entity {id: r.ID}) SET e.realm = r.Realm, e.visible_in = r.VisibleIn`, map[string]any{"rows": ents[start:end]}); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "assign entity realms: %v", err)
		}
	}
	return nil
}

// PruneSupersededResourceRows deletes every superseded resource-index row
// (C2): the boot rewrite supersedes the previous index on every start and
// nothing ever removed the tombstones — nearly all of the table at the
// time, most of every scan. Their history is excluded from every read
// already; the contributions and Mentions go with them. Returns the count.
func (d *Driver) PruneSupersededResourceRows(ctx context.Context) (int, error) {
	var n int
	err := d.withTx(ctx, func() error {
		rows, err := d.queryRowsLocked(ctx, `MATCH (m:Memory) WHERE m.status = 'superseded' AND m.kind IN ['resource_skill', 'resource_agent', 'resource_mcp_tool'] RETURN count(m) AS n`, nil)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		n = int(asInt64(rows[0]["n"]))
		if n == 0 {
			return nil
		}
		const match = `MATCH (m:Memory) WHERE m.status = 'superseded' AND m.kind IN ['resource_skill', 'resource_agent', 'resource_mcp_tool'] `
		if err := d.execLocked(ctx, match+`MATCH (c:Contribution {record_id: m.id}) DELETE c`, nil); err != nil {
			return err
		}
		if err := d.execLocked(ctx, match+`MATCH (m)-[x:Mentions]->() DELETE x`, nil); err != nil {
			return err
		}
		if err := d.execLocked(ctx, match+`DELETE m`, nil); err != nil {
			return err
		}
		return nil
	})
	if err != nil && strings.Contains(err.Error(), "FTS index") { // the live index can be inconsistent after many deletes: rebuild it, then try once more
		if rerr := d.rebuildFTS(ctx); rerr != nil {
			return n, domain.NewAlayaError(domain.ErrUnavailable, "prune: %v (fts rebuild: %v)", err, rerr)
		}
		n, err = d.PruneSupersededResourceRows(ctx)
	}
	return n, err
}

// rebuildFTS drops and recreates the keyword index over the current rows.
// Takes the driver lock itself — called OUTSIDE a transaction.
func (d *Driver) rebuildFTS(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, err := d.conn.Query(`CALL DROP_FTS_INDEX('Memory', 'mem_fts')`); err != nil && !strings.Contains(err.Error(), "does not exist") {
		return err
	}
	_, err := d.conn.Query(`CALL CREATE_FTS_INDEX('Memory', 'mem_fts', ['normalized_content'], stemmer := 'porter')`)
	return err
}

// RecomputeEntityCounts sets every entity's mention_count to the number of
// active records that list it (B4) — the count had counted batches, not
// mentions (an entity's count said far less than the rows naming it). Returns how many
// entities changed.
func (d *Driver) RecomputeEntityCounts(ctx context.Context) (int, error) {
	rows, err := d.queryRows(ctx, `MATCH (e:Entity)
		OPTIONAL MATCH (m:Memory) WHERE m.status = 'active' AND e.id IN m.entities
		WITH e, count(m) AS mentions WHERE e.mention_count <> mentions
		SET e.mention_count = mentions RETURN count(e) AS n`, nil)
	if err != nil {
		return 0, domain.NewAlayaError(domain.ErrUnavailable, "recompute entity counts: %v", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return int(asInt64(rows[0]["n"])), nil
}

// ensureRecallColumn adds the v9 recall clock when absent — the validity
// columns' precedent: probe, ALTER ADD.
func (d *Driver) ensureRecallColumn() error {
	if _, err := d.queryRows(context.Background(), "MATCH (m:Memory) RETURN m.last_recalled_at AS v LIMIT 1", nil); err != nil {
		if err := d.queryDirect("ALTER TABLE Memory ADD last_recalled_at TIMESTAMP"); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "ALTER TABLE Memory ADD last_recalled_at: %v", err)
		}
	}
	return nil
}

// ensureValidityColumns adds the v8 validity columns when absent (X3) —
// the ontology_type precedent: probe, ALTER ADD.
func (d *Driver) ensureValidityColumns() error {
	for _, step := range []struct{ probe, alter string }{
		{"MATCH (m:Memory) RETURN m.valid_from AS v LIMIT 1", "ALTER TABLE Memory ADD valid_from TIMESTAMP"},
		{"MATCH (m:Memory) RETURN m.valid_to AS v LIMIT 1", "ALTER TABLE Memory ADD valid_to TIMESTAMP"},
	} {
		if _, err := d.queryRows(context.Background(), step.probe, nil); err != nil {
			if err := d.queryDirect(step.alter); err != nil {
				return domain.NewAlayaError(domain.ErrUnavailable, "%s: %v", step.alter, err)
			}
		}
	}
	return nil
}

// RecordRealms lists every realm with an active record, sorted — the realms
// a dream can read, whatever realm their entities are filed under.
func (d *Driver) RecordRealms(ctx context.Context) ([]domain.MemoryRealm, error) {
	rows, err := d.queryRows(ctx, `MATCH (m:Memory {status: 'active'}) RETURN DISTINCT m.realm AS realm ORDER BY realm`, nil)
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "record realms: %v", err)
	}
	out := make([]domain.MemoryRealm, 0, len(rows))
	for _, r := range rows {
		if realm := strings.TrimSpace(asString(r["realm"])); realm != "" {
			out = append(out, domain.MemoryRealm(realm))
		}
	}
	return out, nil
}

// RecordCounts is the dream trigger's view of a realm (knowledge-graph F):
// its active records, the distinct sessions they came from, and when the
// newest was created.
func (d *Driver) RecordCounts(ctx context.Context, realm domain.MemoryRealm) (int, int, time.Time, error) {
	rows, err := d.queryRows(ctx, `MATCH (m:Memory {realm: $realm, status: 'active'})
		RETURN count(m) AS records, count(DISTINCT m.session_id) AS sessions, max(m.created_at) AS newest`, map[string]any{"realm": string(realm)})
	if err != nil {
		return 0, 0, time.Time{}, domain.NewAlayaError(domain.ErrUnavailable, "record counts: %v", err)
	}
	if len(rows) == 0 {
		return 0, 0, time.Time{}, nil
	}
	newest, _ := asTime(rows[0]["newest"])
	return int(asInt64(rows[0]["records"])), int(asInt64(rows[0]["sessions"])), newest, nil
}
