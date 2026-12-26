# Signoff — rename-khosha-alaya

## 1. What shipped
- **The capability's final name is Alaya** — on every layer, through the
  proven pattern of rename-chitta-khosha, now with two legacy
  generations carried: the package `backend/alaya` (with
  `internal/ladybug`, `recalleval`), every identifier, the wire
  (`alaya_tool_invoked`, `AlayaToolInvokedPayload`; all clients
  regenerated; no store migration — nothing persists the kind), the
  `alaya:` config section (both former keys, `khosha:` and `chitta:`,
  rejected by name), the data root `<data-dir>/alaya` resolved only
  through `alaya.DataDir` (the most recent legacy directory present —
  `khosha/`, else `chitta/` — is renamed; every leftover is logged with
  its database file's date, never removed), graph schema v4 (the meta
  table — `KhoshaMeta` at v3, `ChittaMeta` at v2 — renamed FIRST, before
  any meta read; a surviving second legacy table folded in and dropped),
  the task names (`setup:alaya`, `test:alaya:ladybug`,
  `test:alaya:recall`) and `ALAYA_DRIVER`, six spec capabilities, the
  constitution's rule 1, the product truth's pillar, every AGENTS.md,
  the dev docs, the dated records' note ("Chitta → Khosha → Alaya").
- **Gates rule 5.7 guards both retired names** (an explicit allow-list
  of both generations' seams; tracked and untracked files; proven both
  ways) and flags the mangled change name a blanket replace leaves
  behind.
- **Proven on real data before the daemon touched it**: a copy of the
  operator's database at v3 — 25 meta rows, 1,049 records, 83 entities,
  69 relationships, 110 contributions identical before and after, 23
  markers carried, version 3 → 4; the operator's home migrated on the
  first start of the renamed daemon.

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 1 P1 / 8 P2 → fixed. The P1 (the exclusion list and the
  pointer check) became a permanent gate check; F-3 (a surviving second
  legacy table) and F-6 (a real v1 database) changed code and tests.
- G2 (implementation): 1 P1 / 7 P2 → fixed. The P1: the daemon never
  consumed `LegacyDirs` (an edit lost in an aborted script) — now every
  leftover is logged with its database's date. The column-faithful v1
  fixture found a LATENT bug predating both renames: the v1 → v2
  migration's index-drop tolerance never matched the engine's words, so a
  true v1 database could never have migrated — fixed and tested.

## 3. Verification
- `task verify` exit 0 after the last edit: gates OK (1.1, 5.3, 5.5,
  5.7 both halves), codegen zero drift, lint 0, `go test -race ./...`
  green, budget 31.3 s of 32, the conformance suite green, svelte-check
  0 errors, Playwright 179, the frontend build.
- `task test:alaya:ladybug` (the real driver; the migration tests gated
  and fatal on an open failure: v3, v2, v1, the three two-table pairs,
  the composed proof); `task test:alaya:recall` nDCG@10 0.829.

## 4. Open
- **The tracked `backend/zbotd` (2026-11-25) is now two names old on the
  wire**; still NOT rebuilt (the standing rule). Rebuild and commit once
  (`cd backend && CGO_ENABLED=1 go build -o zbotd ./cmd/zbotd`), or drop
  the tracked artifact.
- Existing homes keep their write-once seed heading (`## memory (khosha)`
  or `(chitta)`) — user content, never overwritten; edit by hand.
- Do not run khosha-era or chitta-era binaries against a renamed home.
