# Proposal: rename-chitta-khosha

## Why

The operator renamed the memory + knowledge capability from **Chitta** to
**Khosha** (2026-11-30: "just change the branding of it … call it
'khosha' and go recommended"). The old name is not only a package name: it is on the wire
(`chitta_tool_invoked`), in `config.yaml` (`chitta:`), on disk
(`~/.zbot/data/chitta/`, the `ChittaMeta` table), in the task names and
env vars the team runs, in six spec capabilities (`chitta`, `-recall`,
`-distillation`, `-contracts`, `-tools`, `-binding`), in the
constitution's storage rule and in the product truth's pillar list. A
rename that stops at the Go identifiers leaves the old name everywhere a
user, a client or a config file meets it.

## What Changes

- **Go**: `backend/chitta` → `backend/khosha` (with `internal/ladybug`
  and `internal/recalleval`); every identifier `Chitta*` → `Khosha*`
  (`NewKhoshaError`, `KhoshaHostContext`, `KhoshaConfig`, …); importers
  follow (9 files in `cmd/`, `internal/`, `distiller/`, `tools/`).
- **Contract** (CONTRACT_CHANGE=1): the timeline kind
  `chitta_tool_invoked` → `khosha_tool_invoked`, the payload property
  and the schema `ChittaToolInvokedPayload` → `KhoshaToolInvokedPayload`;
  every generated client regenerated (two Go trees, the TS client); the
  web timeline and the TUI follow. No store migration: no code path has
  ever persisted the kind (bus-only, live SSE).
- **Config**: the `chitta:` section becomes `khosha:` (no alias — the
  strict loader names the rename when it meets the old key).
- **Disk**: `<data-dir>/khosha/`; a one-time rename of `<data-dir>/chitta`
  when the new path is absent and the old one exists; graph schema v3
  renames the `ChittaMeta` table to `KhoshaMeta` — one `ALTER TABLE …
  RENAME` before any meta read; markers carried, the recorded dimension
  kept — never a re-distill, never a silent re-index.
- **Tooling**: `setup:khosha`, `test:khosha:ladybug`, `test:khosha:recall`,
  `KHOSHA_DRIVER`; `.air.toml`, `scripts/backend-gates.sh`,
  `openspec/config.yaml`, `.pi/agents` follow.
- **Truth**: the six spec capabilities `chitta*` → `khosha*` (incl. `chitta-binding`); the
  constitution's storage rule, `docs/product/product-context.md`'s pillar
  ("Khosha — local-first memory & learning"), every AGENTS.md, the
  development docs. Archived changes keep their historical names.

## Capabilities

- `khosha` (renamed from `chitta`) — the database root and the legacy
  rename; `khosha-tools` — the observable event.
- `config-plane` — the section key and the extension directory key.
- Renamed in place, prose and identifiers only (no delta — a rename is
  not a behavior change): `khosha-recall`, `-distillation`, `-contracts`,
  `-binding`, `chat-modes`, `intent-analysis`, `domain-model`,
  `system-prompt`. Four config keys in that prose take the new section
  name with everything else (`khosha.recall.weights`, `khosha.recall.rerank`,
  `khosha.embedding.model`, `khosha.embedding.dim`), as does the task name
  `setup:khosha`; recorded here so the archive summary says so.

## Impact

- Code: ~952 mentions in ~94 non-archive files; `git mv` keeps history.
- Contract: `contracts/openapi.yaml` + `task codegen` (zero drift).
- Data: one idempotent migration (the LadybugDB meta table) and one
  directory rename; the operator's database carries memory and markers
  forward untouched.
- Not touched: LadybugDB, `~/.lbdb`, the `memory_*` / `knowledge_*` tool
  names, every `zbot*` identifier, the archived changes.
