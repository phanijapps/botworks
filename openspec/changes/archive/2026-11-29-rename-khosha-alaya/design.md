# Design: rename-khosha-alaya

## Context

The previous change (rename-chitta-khosha, archived
`2026-11-29-rename-chitta-khosha`) renamed the capability to Khosha on
every layer and left in place the seams that carry the ORIGINAL name:
`alaya.DataDir` renames `<data-dir>/chitta`; the graph driver's
`legacy_meta.go` renames `ChittaMeta` (v2 → v3); the config loader names
`chitta:`; gates rule 5.7 allow-lists those seams. This change moves the
name once more and turns each of those seams into a TWO-generation one.
The operator's home is at v3 with `~/.zbot/data/khosha/`.

## Goals

- One name, every layer — again; and the two older names survive only
  inside the migration seams.
- No data left behind, for a home at v2 (chitta-era), at v3 (khosha-era)
  or fresh.
- No permanent compatibility shim.

## Non-Goals

Renaming LadybugDB, `~/.lbdb`, the tool names, any `zbot*` identifier;
rewriting archives; the tracked `backend/zbotd` (D-A8).

## Decisions (taken as recommended — operator: "B", 2026-11-30)

- **D-A1 Depth — all layers** (the same list as the previous rename).
- **D-A2 Wire — rename; no store migration** (nothing persists the kind;
  bus-only, live SSE — established by the previous change's G1).
- **D-A3 Disk — the most recent legacy directory wins.** `DataDir`
  returns `<data-dir>/alaya`; when it is absent, `khosha/` is renamed if
  present, else `chitta/`. Any legacy directory that still exists after
  resolution is left untouched and logged neutrally ("check which holds
  your data"). The daemon has no lock: stop every daemon first.
- **D-A4 Graph schema v4 — rename whichever legacy meta table exists,
  first.** Probe `KhoshaMeta` (v3), else `ChittaMeta` (v2); one
  `ALTER TABLE … RENAME TO AlayaMeta` before `schema.cypher`, before the
  dimension check, before any marker read (the previous G1 P0 — now
  locked by its test). `AlayaMeta` already present → the copy-and-drop
  fallback. A v1 database runs v1 → v2 after the rename. `schema.cypher`
  declares `AlayaMeta` only; `schemaVersion = "4"`.
- **D-A5 Config — `alaya:`; both former keys rejected by name** ("the
  `khosha:` section (formerly `chitta:`) was renamed to `alaya:`").
- **D-A6 Tooling — `setup:alaya`, `test:alaya:ladybug`, `test:alaya:recall`,
  `ALAYA_DRIVER`**; the mechanical rule is a plain substring replace
  (`Khosha`→`Alaya`, `khosha`→`alaya`, `KHOSHA`→`ALAYA`) with the
  rename's own literals EXCLUDED by construction — the explicit list
  (G1 F-1): both renames' archives and this change; `openspec/specs/**`
  (renamed by hand at propose time; `alaya/spec.md` and
  `config-plane/spec.md` carry the legacy names on purpose); the dated
  records, the handoff, the tracked binary, the vendored tree, the
  generated files (codegen); the seams `alaya/open.go`,
  `alaya/internal/ladybug/legacy_meta.go`, `internal/config/config.go`,
  `scripts/backend-gates.sh`, `docs/development/go-rules.md`; the seam
  tests `alaya/datadir_test.go`,
  `alaya/internal/ladybug/legacy_meta_test.go`,
  `internal/config/config_test.go`. After the replace, two checks: the
  previous change's name is intact (`git grep -c rename-chitta-khosha`
  per file unchanged; `rename-chitta-alaya` appears nowhere — rule 5.7's
  second half now enforces this permanently) and rule 5.7 passes. The
  allow-list inventory (G1 F-2): the archives; this change (dead at
  archive, removed with it); `openspec/specs/{alaya,config-plane}/spec.md`;
  `docs/architecture/`, `go-rules.md`, the handoff, the gates script,
  `backend/zbotd`, `backend/AGENTS.md`, `backend/cmd/zbotd/{main.go (the
  archived-change pointer), AGENTS.md}`, `backend/internal/domain/memory.go`, `backend/alaya/{AGENTS.md,
  recallpipe.go, open.go, datadir_test.go}`,
  `backend/alaya/internal/ladybug/{AGENTS.md, db.go, legacy_meta.go,
  legacy_meta_test.go}`, `backend/internal/config/config{,_test}.go`.
- **D-A7 Truth — the six capabilities renamed at propose time**; the
  prose renamed in place; the behavioral deltas are the directory
  rename, graph schema v4, the section key, the extension key, the
  event. The dated records' one-line note becomes "Chitta → Khosha →
  Alaya". The constitution, AGENTS.md files, product truth, dev docs in
  the same change.
- **D-A8 The tracked `backend/zbotd` is still NOT rebuilt** (standing
  rule); it now emits a kind two names old. Flagged again.

## Risks

- A home where BOTH `khosha/` and `chitta/` exist: `khosha/` is the
  newer and is taken; `chitta/` is left and logged with its database
  file's date. The one wrong case — a real `chitta/` copied back beside
  an empty `khosha/` an old binary created — is recovered by hand: stop
  the daemon, move `alaya/` aside, rename `chitta/` → `alaya/`. "Non-empty"
  is not a usable discriminator (an empty leftover carries a full schema
  on disk) and failing closed would block the benign, documented case.
- Two legacy META tables at once (a crashed earlier carry): the most
  recent is renamed, the older folds in (existing keys kept) and both
  are gone — tested for all three pairs.
- A v3 database opened by a khosha-era binary after this rename creates
  an empty `khosha/` next to `alaya/` — do not run older builds against a
  renamed home.
- The blanket replace touching a seam literal: prevented by the file
  exclusions above and caught by the migration tests (a seam renamed by
  accident makes the legacy probe look for the wrong table/dir/key).

## Migration

1. Stop EVERY daemon (the CLI's `daemon stop`, air, `go run`, the
   tracked binary).
2. Start the renamed daemon once: `khosha/` → `alaya/` (or `chitta/` →
   `alaya/`), `KhoshaMeta` → `AlayaMeta` (or `ChittaMeta` → …), version 4.
3. Update `config.yaml` by hand if it had a `khosha:` or `chitta:`
   section (the operator's has neither).
4. Seed prompts are user content and are never overwritten: existing
   homes keep the heading they were seeded with (`## memory (khosha)`, or
   `(chitta)` in older ones) — edit by hand.
