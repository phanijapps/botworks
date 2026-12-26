# Tasks

Deletion with a hundred re-points. Per commit: the touched units green;
the oracles are the module builds, `task verify`, the conformance suites.

## 1. What the new tree still borrowed

- [x] 1.1 Worktree. `third_party/` at the top level: move the vendored
  driver + extensions (`mv backend/third_party/* third_party/`);
  `.gitignore`; `go.work` (`./third_party/go-ladybug` replaces the two
  backend entries); the three `replace`s. Every module builds; the
  memory shard's real-driver suite green.
- [x] 1.2 The vendoring tool → `shards/memory/tools/lbug-setup` (it
  imports the driver — it must live in a module that requires it);
  output → `../../third_party/ladybug-ext`. `task setup:alaya` runs it
  from there, then the daemon recipe's own `--setup` from source (the model).
- [x] 1.3 `golangci.yml` → the repo root; every lint task and the
  hygiene ratchet re-pointed.

## 2. The gates, re-scoped

- [x] 2.1 `scripts/backend-gates.sh` → `scripts/gates.sh`: no `cd
  backend`; the donor-only rows retired (LOC grandfathers, the rename
  seams' backend entries, the donor deadcode count); 1.1/2.2/5.3/5.5/
  5.7/6.x over the new tree; every surviving row plant-falsified once
  more on the new tree.
- [x] 2.2 `scripts/hygiene-gates.sh`: no `cd`; deadcode baseline 8 → 0;
  every row's measurement over the new tree only.

## 3. The deletion

- [x] 3.1 `git rm -r backend`. Taskfile: the donor tasks removed; `fmt`
  and `verify` cover the new tree; codegen's donor apiclient step ends.
  `task verify` green.

## 4. The record

- [x] 4.1 Archive 01–09 (`openspec archive`); the retired-names rule
  green. MODIFIED deltas for the specs naming donor paths;
  `dev-backend-quality` REMOVED (this change's delta).
- [x] 4.2 Docs and tooling: root `AGENTS.md`, the goal doc, go-rules
  (donor-only rules retired, 6.x all enforced), README, `.agents/skills`,
  `.pi/agents`, `.codex`, `openspec/config.yaml`, `docs/*`.
- [x] 4.3 Each AC verified to FAIL first, then pass; one-shot prints
  `ALL ACS MET`. **2026-12-06:** AC1–AC5 each FAIL on `main`@`5cd36d2`
  and PASS on this branch (per-AC scripts, split from the one-shot);
  three amendments from running them (ACCEPTANCE.md). The full one-shot
  printed `ALL ACS MET` (exit 0, 15 min) after the operator raised the
  machine's inotify limit — the environment finding in ACCEPTANCE.md was
  the only thing between the branch and green; a gofmt slip in my own
  last edit was caught by the one-shot's `lint` step and fixed.

## 5. Review and hardening

- [x] 5.1 Read-only `zbot-reviewer` over the change scope; every P0/P1
  fixed, each finding re-verified by running first (2026-12-06):
  **P0** hygiene's deadcode row was fail-open (proven: the tool unable
  to run → `deadcode 0 ok`); now fails when it cannot run AND asserts
  its allowlisted floor line. **P1s:** `setup:alaya` produced neither the
  driver nor the engine (nothing in the repo did — the fresh-clone claim
  was false; the chain is now made and pinned, and `lbug-setup` was
  keying its copy on the wrong version number — vendored nothing);
  hygiene's panics exemption crossed `/`, over_budget listed the tree
  twice, nothing failed on a missing module (all plants now bite);
  `.gitignore`, daemon/agent-jk AGENTS, go-rules, rosters, skills and
  `openspec/config.yaml` still named the donor (`internal/…`,
  `frontend/`, `backend-gates`); seven main specs named what no longer
  exists (deltas added); root `AGENTS.md` misstated the tree in six
  places; two zh/domain comments misstated their code; AC1's grep was
  blind to extension-less files and split literals (widened).
- [x] 5.2 Re-run `task verify` green after the fixes. **2026-12-06:** the
  one-shot printed `ALL ACS MET` (exit 0, 16 min) on `d92636c` — AC1 in
  its widened form, the rewritten hygiene gate, both conformance runs
  against the manifest's re-pointed prose, the UI build with its new copy.
- [x] 5.3 A SECOND read-only reviewer pass over the fix commits (six P1,
  eighteen P2); every P1 fixed and each P2 that was a fail-mode fixed:
  AC1 could not see `/frontend/` or `/internal/…` behind a slash (the
  negated class excluded `/`) nor a donor task NAME (`gates:backend`) —
  two docs and the feature deck slipped; its spec-coverage clause was
  per-FILE (cli passed while two of its requirements named
  `task gates:backend`) and is now per-REQUIREMENT; the hygiene panics row
  would have aborted the whole gate with no output the day the last
  panic was paid (grep exits 1 on zero matches under `set -e` — proven),
  and under-counted a one-file batch (bare count under `awk -F:`);
  `lbug-setup` refused an upgraded machine (a stale `~/.lbdb` version
  directory) — now it globs only the directory the engine named (plants:
  stale dir passes, tampered bytes refuse); the closed-set module check
  was blind outside the four roots (now repo-wide; `desktop/go.mod`
  planted); nine orphaned zh/domain doc lines and a misplaced field
  comment; the retired donor dependency graph still stated as law in two
  rosters; go-rules 1.1 claimed a `*/tools/*` exclusion the gate does not
  have (the clause is gone — tools are measured); six specs' Purpose
  "TBD" filled in.
- [x] 5.4 `task verify` green after the second round's fixes: the one-shot
  printed `ALL ACS MET` (exit 0, 15 min 41 s) on `a262459`.
