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
const schemaVersion = "6"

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
	if _, err := d.conn.Query(fmt.Sprintf("CREATE NODE TABLE Memory(id STRING PRIMARY KEY, kind STRING, content STRING, normalized_content STRING, tags STRING[], confidence DOUBLE, subject STRING, status STRING, supersedes STRING, superseded_by STRING, entities STRING[], mention_count INT64, last_confirmed_at TIMESTAMP, source STRING, session_id STRING, execution_id STRING, agent_id STRING, message_seq INT64, created_at TIMESTAMP, updated_at TIMESTAMP, embedding FLOAT[%d])", embeddingDim)); err != nil {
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
	b, _ := json.Marshal(domain.DistillationMarker{Attempts: attempts, DeadLetter: deadLetter, At: time.Now().UTC()})
	return d.setMeta("distilled:"+sessionID, string(b))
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
