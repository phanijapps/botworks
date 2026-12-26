# Signoff — rename-chitta-khosha

## 1. What shipped
- **One name, every layer.** The memory + knowledge capability is
  **Khosha**: the package `backend/khosha` (with `internal/ladybug` and
  `recalleval`), every identifier, the wire (`khosha_tool_invoked`,
  `KhoshaToolInvokedPayload`; all clients regenerated), the `khosha:`
  config section (no alias — the strict loader names the rename when it
  meets `chitta:`), the data root `<data-dir>/khosha` resolved only
  through `khosha.DataDir`, graph schema v3, the task names
  (`setup:khosha`, `test:khosha:ladybug`, `test:khosha:recall`) and
  `KHOSHA_DRIVER`, six spec capabilities, the constitution's rule 1, the
  product truth's pillar, every AGENTS.md, the dev docs.
- **Two idempotent migrations, proven on real data.** The directory:
  one `os.Rename` of `<data-dir>/chitta` when the new path is absent (the
  daemon has no lock — stop every daemon first; both present is logged).
  The graph: `ALTER TABLE ChittaMeta RENAME TO KhoshaMeta` FIRST — before
  anything could read an empty meta table (which would bypass the
  never-a-silent-reindex guard and re-distill every session) — with
  copy-and-drop only as the both-tables fallback. On a copy of the
  operator's database: 25 meta rows, 1,034 records, 83 entities, 69
  relationships, 110 contributions — identical before and after, 23
  distiller markers carried; the operator's real home migrated on the
  first start of the renamed daemon.
- **No conversations-store migration**: no code path has ever persisted
  the tool-event kind (bus-only, live SSE).
- **A gate keeps it**: rule 5.7 — the retired name lives only in the
  rename's own seams (an explicit allow-list; tracked and untracked
  files; proven both ways).

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 1 P0 / 3 P1 / 6 P2 → fixed. The P0 (meta read before the
  rename) and the ALTER finding reshaped the migration; the D-K2 row
  rewrite was dropped (append-only store; nothing persists the kind);
  the race dismissal named a lock that does not exist and now tells the
  truth.
- G2 (implementation): see findings.md.

## 3. Verification
- `task verify` exit 0 after the last edit: gates OK (5.5b, 5.7, 1.1),
  codegen zero drift, lint 0, `go test -race ./...` green, budget
  30.2 s of 32, the conformance suite (apiconformance, cmd/zbot, tui)
  green, svelte-check 0 errors, Playwright 179, the frontend build.
- `task test:khosha:ladybug` (the real driver, now also the driver
  package's migration tests — gated, fatal on an open failure);
  `task test:khosha:recall` nDCG@10 0.829 / MRR@10 0.762.
- The dev stack restarted on the renamed daemon: healthz 200; the real
  home shows `khosha/` and no `chitta/`.

- G2 (implementation): 2 P1 / 9 P2 → fixed. The P1s: the load-bearing
  order is now LOCKED by a test (a different configured dimension is
  refused with the recorded one — the assertion that fails when the
  rename runs after the check); the spec delta describes the shipped
  mechanism, not the superseded one.

## 4. Open
- **The tracked `backend/zbotd` (2026-11-25) predates the rename** and
  emits the old wire kind; it was NOT rebuilt here (the standing rule:
  never commit a rebuild). The operator's call: rebuild and commit it
  once (`cd backend && CGO_ENABLED=1 go build -o zbotd ./cmd/zbotd`), or
  drop the tracked artifact — the dev stack (air) and `go run` build
  their own.
- A v2 database opened by an OLD binary after the rename creates an
  empty `chitta/` next to `khosha/` — do not run old builds against a
  renamed home.
- Existing homes keep their write-once seed prompts as they are: the
  operator's `~/.zbot/config/prompts/tools.md` may still head its memory
  section `## memory (chitta)` — user content the daemon never
  overwrites; edit by hand if wanted (an LLM-facing heading, cosmetic).
