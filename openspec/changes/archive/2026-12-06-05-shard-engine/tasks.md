# Tasks

> All delivered (05, with its review round). Reconciled 2026-12-05 before archiving — the boxes were never ticked; the deviations are the change's own dated amendments: the kernel (store, providers, registry, config, noclobber) lives in the ENGINE shard, not zh (the constitution decision — zh is stdlib-only); the pieces take tools/memory as VALUES behind contracts, not slot needs (AC P1-5 amendment); the ward coupling became the `domain.WardHost` seam (not a `*wards.Vault` parameter); the any-combination test is `TestAnyCombinationWards` + `TestEngineComposesAnEmptyProvider`; 6.2 enforced for engine, deadcode at the named-allowlist floor.

Copy by reference. Per commit: `go build && go test -race` green in the
shard and in `zh`. The engine suite (`shards/engine/eino`) runs
unchanged against copied code — it is the behavior oracle.

## 1. The kernel the engine drags in (copied because the engine names it)

- [x] 1.1 `zh/store` — the research/session store the engine and
  recovery use, by reference (not all 10,671 lines: only the symbols the
  engine, intent and recovery code call). `zh/registry` and
  `zh/config` likewise. `zh` purity + deadcode 0 per commit.
- [x] 1.2 `zh/providers` (the provider plane the engine's model routing
  needs) and `zh/progress` — same rule.

## 2. The engine shard

- [x] 2.1 `shards/engine/go.mod`, `compaction/` + `hooks/` + `seams/`
  copied (the engine's policy, whole), `AGENTS.md`, `boundary_test.go`.
- [x] 2.2 `eino/` copied — the adapter, with the **ward coupling
  replaced by the `WardHost` slot** (`SetWardVault` → a slot read; the
  `wardtools_bridge` becomes optional on the slot being bound). The
  engine suite passes unchanged.
- [x] 2.3 `enginepiece/`: Needs tools + memory, publishes `*Adapter` on
  `"engine"`; the root's Configure recipe stays a recipe. Tests: dormant
  until both slots; activates and offers the slotted tools.

## 3. Intent, recovery, policy

- [x] 3.1 `intent/` + `intentpiece/` (Needs engine + memory + a
  `"registry"` slot); `modelrouting/` + `resourceindex/` + `sysprompt/`
  copied as the policy the recipes call.
- [x] 3.2 `synthesis/` + `recoverypiece/` (Needs engine + memory +
  registry; Off = `Shutdown`, proven by `Closing()`).
- [x] 3.3 The **any-combination test**: a test plate mounts tools +
  memory + engine **without wards**; a goal run completes (fake model)
  and no ward tool is offered. Then with a `WardHost` stub on the slot,
  the ward tools appear.

## 4. Seal

- [x] 4.1 6.2 enforced for `shards/engine`; `deadcode` 0 for shard and
  `zh`. Reviewer read-only; fix P0/P1; record P2s.
