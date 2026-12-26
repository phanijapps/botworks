# Proposal: rename-khosha-alaya

## Why

The operator settled the memory + knowledge capability's name as **Alaya**
(2026-11-30: "instead of khosha call it alaya … B" — the full rename,
the same scope as rename-chitta-khosha). Khosha was itself the result of
that morning's rename; this change applies the proven pattern once more,
now with TWO legacy names to carry: `chitta` (the original) and `khosha`
(the intermediate).

## What Changes

- **Go**: `backend/khosha` → `backend/alaya` (with `internal/ladybug`,
  `recalleval`); every identifier `Khosha*` → `Alaya*`; importers follow.
- **Contract** (CONTRACT_CHANGE=1): `khosha_tool_invoked` →
  `alaya_tool_invoked`, the payload property and
  `KhoshaToolInvokedPayload` → `AlayaToolInvokedPayload`; all clients
  regenerated. No store migration (nothing persists the kind — bus-only).
- **Config**: the `khosha:` section becomes `alaya:`; both former keys
  (`khosha:`, `chitta:`) are rejected by name.
- **Disk**: `<data-dir>/alaya`; `DataDir` renames the most recent legacy
  directory present (`khosha/`, else `chitta/`); any legacy directory
  left next to `alaya/` is logged neutrally. Graph schema v4: the meta
  table (`KhoshaMeta` at v3, `ChittaMeta` at v2) is renamed to
  `AlayaMeta` FIRST — before any meta read.
- **Tooling**: `setup:alaya`, `test:alaya:ladybug`, `test:alaya:recall`,
  `ALAYA_DRIVER`; `.air.toml`, the gates, `openspec/config.yaml`,
  `.pi/agents` follow.
- **Truth**: the six spec capabilities `khosha*` → `alaya*` (renamed at
  propose time); the constitution's rule 1, the product truth's pillar,
  every AGENTS.md, the dev docs; the dated records' rename note updated
  to the final name. Archives untouched.
- **Gate**: rule 5.7 now guards BOTH retired names.

## Capabilities

- `alaya` (renamed from `khosha`) — the directory rename (two legacy
  names), graph schema v4; `alaya-tools` — the observable event.
- `config-plane` — the section key and the extension directory key.
- Renamed in place, prose and identifiers only: `alaya-recall`,
  `-distillation`, `-contracts`, `-binding`, `chat-modes`,
  `intent-analysis`, `domain-model`, `system-prompt`.

## Impact

- ~95 files (the same set as rename-chitta-khosha, plus its seams).
- Two idempotent migrations (the directory, the meta table) handling
  both legacy generations; the operator's home (at v3, `khosha/`)
  migrates on the first start of the renamed daemon — proven on a copy
  first.
- Not touched: LadybugDB, `~/.lbdb`, the `memory_*` / `knowledge_*` tool
  names, every `zbot*` identifier, the archives, the tracked
  `backend/zbotd` (the operator's call, still open).
