# Tasks

Engines out of shards: a path move, a seam-typed slot, rules about engines.
No logic, contract or behaviour change; every existing test passes
unchanged. Per commit: the touched units green; every new guard
plant-falsified (make it fail by breaking the rule it guards, restore — one
"planted:" clause per task).

## 1. The move

- [x] 1.1 **2026-12-07:** worktree `factory/18-engines-out-of-shards` from `main`. Baseline on `main` `8b413a5`: `ok zbot/shard/engine/eino 212.734s`, 410 `--- PASS:`, 0 FAIL (ACCEPTANCE).Worktree `factory/18-engines-out-of-shards` from `main`. Record
  the engine suite's baseline on `main` (`cd shards/engine && go test -race
  -count=1 -v ./eino/`: packages `ok`, `--- PASS:` count) in
  `ACCEPTANCE.md` before touching anything.
- [x] 1.2 **2026-12-07:** with 2.1 in one commit (`d89e4b1`) — a shard may not import an engine, so the move and the seam compile only together. `engines/eino` (module `zbot/engine/eino`, replaces to `../../zh` and `../../shards/engine`), `go.work`, the import path in 19 files. After: 410 = 410 identical names, 0 FAIL; the shard's Eino requires 3 → 0. Planted: the module's `replace` dropped (fails to resolve standalone).`git mv shards/engine/eino engines/eino`; module
  `zbot/engine/eino` with `replace` to `../../zh` and `../../shards/engine`;
  `go.work`; the import path in the five importing directories
  (`daemon/boot`, `daemon/server/steer_handlers_test.go`, the three pieces).
  Measures: the engine's whole suite with `-race` — same packages `ok`, zero
  failures, the baseline `--- PASS:` count. Planted: a dropped `replace`
  (the module must fail to resolve standalone, not by workspace accident).

## 2. The seam

- [x] 2.1 **2026-12-07:** `engines/eino/piece` (package `piece`); both consumer pieces on `*compose.Slot[domain.AgentEngine]`, their tests on a six-method fake; the composer asserts the concrete adapter once in `getEngine`, `intentRecipe`, `recoveryRecipe` — the compiler's whole list. `TestEngineSlotIsTheSeam` ×2, `TestPiecePublishesTheSeam`. Planted: the slot typed back to the concrete adapter (no longer compiles).`git mv shards/engine/enginepiece engines/eino/piece` (imports
  adjusted; it stays the one caller of the constructor). Then the slot's
  type: `intentpiece.Slots.Engine` and `recoverypiece.Slots.Engine` →
  `*compose.Slot[domain.AgentEngine]`, `Live.Engine` → `domain.AgentEngine`;
  the composer creates the seam-typed slot and asserts the concrete adapter
  once per recipe that needs it. Record every edit the compiler forced.
  Measures: `TestEngineSlotIsTheSeam` in both consumer pieces (a
  compile-time assertion on the slot's type plus a published fake engine
  read back through the plate); `TestPiecePublishesTheSeam` in the piece.
  Planted: the slot typed back to the concrete adapter (the assertion test
  fails to compile).

## 3. The rules

- [x] 3.1 **2026-12-07:** 5.1's exception `^engines/`; 6.3/6.4 admit engines; rule 6.6 (`ENFORCED_ENGINES`) — standalone + closure zh/shards/itself (`a9cff55`); `engines/eino/boundary_test.go`. Planted: Eino under `daemon/` (5.1 names the file); `shards/engine/resourceindex` importing the engine (6.2: `reaches outside zh/ and itself: zbot/engine/eino`); the engine importing `zbot/daemon/uiprefs` (6.6 names it; 6.4 too); the boundary test's allowances removed one at a time (names the shard deps / the engine's own packages). Found while planting: the first 6.6 loop sat inside the shards loop's zero-shards branch and never ran; its pattern flagged `go list`'s `pkg [pkg.test]` form.`scripts/gates.sh`: rule 5.1's exception `^engines/`; the shard
  loop refuses `zbot/engine/`; `ENFORCED_ENGINES="eino"` loop (standalone
  resolution + closure `zbot/zh`, `zbot/shard/*`, `zbot/engine/<itself>`);
  `engines/eino/boundary_test.go` (the shard's pattern with the three
  allowances). Measures: `task gates` → `gates: OK`. Planted: an Eino import
  placed under `daemon/` (5.1 fails naming it); `zbot/engine/eino` imported
  from a shard (6.6 fails); each restored.
- [x] 3.2 **2026-12-07:** go-rules 5.1 rewritten (Eino only under `engines/`; no shard imports an engine; every engine standalone), 5.2 names `engines/`; `newtree_dirs` covers `engines/*` so every `gofiles` rule measures them.`docs/development/go-rules.md`: 5.1 rewritten, 6.6 added, each with
  its rationale and enforcement.

## 4. Workspace, tasks, documents

- [x] 4.1 **2026-12-07:** `test:engines`, `lint:engines`, the build/lint loops, `verify`; rule 3.1's list. `task test:engines`: ok 208.4 s + piece; `task lint:engines`: 0 issues. Planted: `-race` dropped from `test:engines` (3.1 names the task).Taskfile: `build`, `test:engines`, `lint:engines` loops over
  `engines/*/`; `verify` includes them. Measures: `task test:engines` green
  on the moved suite. Planted: the engine module's tests skipped by a broken
  loop (the task must fail, not pass silently).
- [x] 4.2 **2026-12-07:** root `AGENTS.md` (the map, DoD #4), `shards/engine/AGENTS.md`, `engines/eino/AGENTS.md`, `engines/eino/piece/AGENTS.md`, `docs/architecture/goal-repository-layout.md` (`e8fe1a7`).Documents: root `AGENTS.md` (Repository Map gains `engines/`;
  the Verification bullet says "only engines import Eino");
  `shards/engine/AGENTS.md` (the engine left; no "the ONLY code that imports
  eino"); `engines/eino/AGENTS.md` (moved, header updated);
  `docs/architecture/goal-repository-layout.md` (the tree, the "intent is in
  the engine shard" note).

## 5. Close

- [x] 5.1 **2026-12-07:** three review rounds: 1 P0 (`scripts/hygiene-gates.sh` not carried — MODULES, deadcode roots, filter; `task hygiene` refused to measure), 2 P1 (the constitution's unit table and verification bullets; go-rules rule 6 had no 6.6), 14 P2 (gates' raw greps, Taskfile `test`/`fmt`/descs, nine stale statements of the old path, two more MODIFIED deltas, AC1's leftover-log hole, the baseline's wording) — every one fixed and re-verified by running: `task hygiene` 0/110 = baselines with the engine measured and a planted unreachable func reported; `task gates: OK`; `daemon/server` names no engine; `task verify` green on `d09c597` (VERIFY_EXIT=0); the HEAD suite 417 PASS, 0 FAIL; the one-shot below.Read-only review; every P0/P1 re-verified by running; `task
  verify`; the one-shot prints `ALL ACS MET`; each AC's FAIL on `main`
  recorded in `ACCEPTANCE.md`.
