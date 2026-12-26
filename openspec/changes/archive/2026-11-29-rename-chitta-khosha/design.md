# Design: rename-chitta-khosha

## Context

"Chitta" reaches 168 tracked files (~952 mentions outside the archives; six spec capabilities — `chitta`, `-recall`,
`-distillation`, `-contracts`, `-tools`, `-binding` — among them):
the package `backend/chitta` (+ `internal/ladybug`, `recalleval`), the
generated identifiers `ChittaToolInvoked*`, the domain types
`ChittaError`/`ChittaHostContext`/`ChittaErrorCode`, the config section
(`internal/config/config.go:26`, strict `KnownFields(true)` at :293), the
timeline kind (`contracts/openapi.yaml:2835/2872/3021`; web
`timeline.svelte.ts:153`; TUI `render.go:95`), the data root
(`cmd/zbotd/main.go:134` → `<data-dir>/chitta`), the graph meta table
(`schema.cypher` `ChittaMeta`; `db.go` `schemaVersion = "2"`), the task
names and env var, the gates' path lists, five spec capabilities, the
constitution and the product truth. The operator's live home has
`~/.zbot/data/chitta/` (16 MB, memory + distiller markers) and **zero**
timeline rows carrying the old kind.

## Goals

- One name, every layer: code, wire, config, disk, tooling, specs, docs.
- No data left behind: memory, entities, relationships and distiller
  markers survive in place; old timeline rows replay under the new kind.
- No permanent compatibility shim: pre-release, local-first.

## Non-Goals

- Renaming LadybugDB, `~/.lbdb`, the `memory_*`/`knowledge_*` tool names,
  or any `zbot*` identifier (the constitution's compatibility rule).
- Rewriting archived changes or dated decision records (a one-line rename
  note at the top of the latter, not a rewrite).
- The tracked `backend/zbotd` binary (D-K8).

## Decisions (taken as recommended — operator: "go recommended", 2026-11-30)

- **D-K1 Depth — all layers.** A rename that leaves the wire, the config
  or the disk saying "chitta" is not one. Everything listed in the
  proposal; nothing outside it.
- **D-K2 Wire — rename, migrate the rows.** `khosha_tool_invoked` /
  `KhoshaToolInvokedPayload` (CONTRACT_CHANGE=1); all clients
  regenerated. **The conversations store needs no migration**: no code
  path has ever persisted the kind — khosha tool events are published
  on the bus only (live SSE; `khosha/events.go`), and git history shows
  the identifier only in generated types — so no stored row carries the
  old name (the operator's database holds zero). A persister that lands
  later writes the new kind. Clients learn only the new name.
- **D-K3 Disk — a one-time directory rename.** `khosha.DataDir(dataDir)`
  returns `<data-dir>/khosha`; when that path is absent and
  `<data-dir>/chitta` exists it is `os.Rename`d (same filesystem →
  atomic; the daemon is the only process under the home). The old path is
  never re-created. A fresh home creates only `khosha/`.
- **D-K4 Graph schema v3 — rename the table, first.** One `ALTER TABLE
  ChittaMeta RENAME TO KhoshaMeta` (verified on the real driver, G1 P2;
  the engine cannot ALTER a column's TYPE — that is why v1 → v2 rebuilt
  `Memory` — but it renames tables), run BEFORE `schema.cypher` (which
  would pre-create an empty `KhoshaMeta`), before the dimension check
  and before anything reads a marker. The order: legacy-meta probe →
  rename → `schema.cypher` → dimension check → v1 → v2 → indexes →
  `schema_version = 3`. Only when both tables exist (a state released
  code cannot produce) does a copy-and-drop fallback run. Records,
  entities, relationships and the `distilled:*` markers are not touched.
- **D-K5 Config — `khosha:`, no alias.** The typed section is `KhoshaConfig`
  under `yaml:"khosha"`. The strict loader keeps rejecting unknown keys,
  but when the unknown key is `chitta` the error says so by name:
  "`chitta:` was renamed to `khosha:` — update config.yaml". No alias
  path, ever.
- **D-K6 Tooling — the names the team runs.** `setup:khosha`,
  `test:khosha:ladybug`, `test:khosha:recall`, `KHOSHA_DRIVER=ladybug`;
  `.air.toml`, `scripts/backend-gates.sh` (grandfather paths, the
  ctx-ok allowlist, the rule scopes), `openspec/config.yaml`,
  `.pi/agents/zbot-backend.md`. The mechanical rule everywhere:
  `Chitta` → `Khosha`, `chitta` → `khosha`, `CHITTA` → `KHOSHA` on word
  boundaries; the Devanagari gloss goes ("Khosha — local-first memory &
  learning").
- **D-K7 Truth — the capabilities are renamed at propose time.**
  `openspec/specs/chitta{,-recall,-distillation,-contracts,-tools,-binding}`
  move to `khosha*` with the proposal (git mv), so this change's deltas address
  the new names and archive into them; the prose inside is renamed in
  place (a rename is not a behavior delta); the behavioral deltas are
  the database root, the event name, the section key and the extension
  key. The constitution's rule 1, `backend/AGENTS.md`, every package
  AGENTS.md, `product-context.md`, `cli.md`, `go-rules.md` update in the
  same change; `docs/architecture/memory-graph-ladybugdb.md` and the
  other dated records get a one-line note.
- **D-K8 The tracked `backend/zbotd` is NOT rebuilt here.** The standing
  rule is "never commit a rebuild"; the artifact (2026-11-25) therefore
  predates the rename and would emit the old kind. It is flagged to the
  operator in the signoff; the dev stack (air → `tmp/air/zbotd`) and
  `go run` rebuild on their own.

## Risks

- A missed mention renders as the old name somewhere: the gates get a
  one-line check (`rg -i chitta` outside the archives is empty) so it
  cannot come back silently.
- **The daemon has no lock** (no lockfile/pidfile/flock anywhere; the
  only backstop is the TCP bind, long after `DataDir` and `Open`) — G1
  P1. The rename must not race a still-running old process: on
  Linux/macOS its open handles follow the inode (benign), but it could
  re-create files by the old path; on Windows the rename fails with a
  sharing violation (fail-closed). Migration step 1 therefore says:
  stop EVERY daemon — air, `go run`, the tracked binary.
- **The meta table must be renamed before anything reads it** (G1 P0):
  reading `embedding_dim` from an empty `KhoshaMeta` would write the
  configured dimension over the recorded one — the "never a silent
  re-index" guard bypassed — and an empty marker table would
  re-distill every session. The order above is load-bearing and tested
  on a copy of the operator's real database (1,034 records, 83 entities,
  69 relationships, 25 meta rows: identical before and after).
- Both directories present: the old one is left alone and the daemon
  logs it (never a silent orphan).
- A v2 database opened by an OLD binary after the rename: the old binary
  finds no `chitta/` directory and would create an empty one — the
  downgrade story is "do not"; recorded.

## Migration

1. Stop EVERY daemon — the CLI's `daemon stop`, and also air, `go run`
   and the tracked binary (the daemon has no lock).
2. Build/run the renamed daemon once: it renames the directory, runs the
   graph migration, runs the SQLite migration, then opens normally.
3. Update `config.yaml` by hand if it had a `chitta:` section (the
   operator's has none).
4. Existing homes keep their write-once seed prompts as the user wrote
   or received them: `~/.zbot/config/prompts/tools.md` may still head
   its memory section `## memory (chitta)` — user content the daemon
   never overwrites; edit by hand if wanted (the LLM-facing heading is
   cosmetic).

## Open Questions

- None blocking. The tracked `zbotd` artifact (D-K8) is the operator's
  call.
