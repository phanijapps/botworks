# alaya/internal/ladybug

The ONLY code that imports go-ladybug: the production storage driver
for alaya, persisting both domains (memory records + knowledge graph)
in one LadybugDB directory. See the package doc in db.go for the
deliberate v1 notes (keyword/vector lane implementation, engine
extensions, transaction discipline).

- Boundaries: imported only by the alaya service layer behind the
  driver seam; imports domain + textutil + the vendored go-ladybug —
  never daemon/server code. (`tools/lbug-setup`, a dev one-shot, also
  imports it.)
- Known debt (ledger): context is not threaded through store methods
  (F-17 — follow-up re-shapes this package, incl. its two grandfathered
  oversized files db.go / memory_store.go).
- `task test:alaya:ladybug` runs the suite against this real driver.
- **Open-time migrations** (`initSchema`, in this order): the legacy
  meta probe (`KhoshaMeta`, else `ChittaMeta`) → the v2/v3 → v4 rename
  (`legacy_meta.go`: one `ALTER TABLE … RENAME TO AlayaMeta`, the
  copy-and-drop fallback only when the target already exists) →
  a second legacy table that also survives is folded in — existing keys
  kept, the more recent table's values win — and dropped) →
  `schema.cypher` → the dimension check → v1 → v2 → the indexes →
  `schema_version = 6` (v5: the ontology registry; v6: the relationship
  contribution ledger — `relationship_store.go`; the v6 step has no
  backfill). The rename runs BEFORE any meta read: an empty
  meta table would bypass the never-a-silent-reindex guard and
  re-distill every session (rename-chitta-khosha G1 P0) —
  `legacy_meta_test.go` locks the order (gated `ALAYA_DRIVER=ladybug`,
  fatal on an open failure). Before ALL of it, `effectiveVersionAtOpen`
  reads the marker from every meta table that exists (the current one and
  the legacy names — read-only) and refuses a database from a newer daemon
  numerically: nothing is renamed, carried, created or written on it
  (`ontology_test.go`, the raw v10 fixtures; knowledge-ontology G2c).
  The HIGHEST marker refuses; the migration step then follows the marker
  that SURVIVED the carry (the current table's) — a stale legacy marker
  must not skip a required step (`TestStaleLegacyMarkerDoesNotSkipTheMigration`).
- **A second connection may read an older snapshot than a live writer**:
  a raw connection opened while another driver holds the database open
  did not see that driver's latest write. Proof and test helpers close
  the writer before reading through another connection (`ontology_test.go`).
- **The vector index ranks by `ORDER BY distance`** (`VectorSearch`):
  `QUERY_VECTOR_INDEX` returns rows in insertion order with correct
  distances — without the sort the vector lane ranked by insertion
  (memory-recall-embeddings; `vector_index_test.go`). `FLOAT[E]` columns
  read back as float32 — `asFloat` converts (zero before: MMR read
  all-zero vectors).

Preloading uses the Unix dynamic loader on macOS/Linux and LoadLibrary on Windows. All platforms load the extension bytes provisioned by the installer.
