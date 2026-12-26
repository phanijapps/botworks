# Tasks

The build-time switch: one tagged wiring file per engine in the composer,
two builds of the product and the headless daemon, the oracle on both. No
engine changes, no contract change, no UI change. Per commit: the touched
units green; every guard plant-falsified (one "planted:" clause per task).

## 1. The wiring

- [x] 23.1 **2026-12-07:** worktree `factory/23-engine-switch` from `main`; the baseline in `ACCEPTANCE.md` (both binaries build; the product carries no einohand code — strings → 0).Worktree `factory/23-engine-switch` from `main`. Baseline: both
  binaries build today (`build:agent-jk`, `build:daemon`); the product
  carries no einohand code (strings). Recorded in `ACCEPTANCE.md`.
- [x] 23.2 **2026-12-07:** `engine_eino.go` + the three tagged files carry every eino line; `engine_mount.go` holds the shared glue (`engineKit`, `restoreCatalog`, `mountTools`, `wireCatalogReports` — the binding and effort reports describe providers, not an engine, so every build runs them); the shared recipe names no engine. Tests split or moved behind the tag; `TestDefaultBuildMountsEino` pins the default kit whole. Planted: an eino import in `boot.go` (AC2 names it) (`8a249f1`).`daemon/boot/engine_eino.go` (`//go:build !einohand`): every
  line that names `einoengine.*` moves here verbatim — the mount and
  Configure callback, the catalog and routing restore, the session-state
  and compactor wiring, the evidence reviewer, the model-proposal
  validator — behind one function the shared recipe calls
  (`(*mounts).mountEngine`) and the fields of `engineKit` (one of them,
  `progressiveSkills`, read by the intent recipe). Measures: the
  default build is byte-for-byte today's behaviour (`test:daemon`,
  `test:conformance:product`); `grep` finds no engine name outside the
  two wiring files. Planted: an `einoengine.` reference left in a shared
  file (the AC2 grep names it).
- [x] 23.3 **2026-12-07:** `engine_einohand.go` mounts einohand on the seam with the inputs it takes and nil eino-only members; `TestHandBuildMountsEinohand`. Measured: vet under both tags clean; the hand product builds with 11 einohand strings and no eino compaction notice. Planted: the tag inverted (`mountEngine already declared`) (`78f0dc1`).`daemon/boot/engine_einohand.go` (`//go:build einohand`):
  `einohand.New(Deps{…})` mounted on the seam slot; nil extras; the
  eino-only recipes skipped; the routes that need them keep their
  contract (`unavailable`); `engine_loop` ignored with a boot notice.
  Measures: `go vet -tags einohand ./...` clean; a boot test under the
  tag: `Name()` is `einohand` on the slot and the product serves a goal
  run through it with exactly one tool definition. Planted: the tag
  inverted on the einohand file (the two files collide → the build fails).

## 2. The builds and the oracle

- [x] 23.4 **2026-12-07:** the `-hand` build targets, `check:daemon-hand` (vet, lint, tests under the tag + the hand engine test by name), `test:conformance:product-hand`; `verify` runs them; gates compile the daemon under the tag. Planted: the tag dropped from the name check (exit 201) (`eebcd59`).Taskfile: `build:agent-jk-hand`, `build:daemon-hand`
  (`-tags einohand`); `check:daemon-hand` (vet + lint + tests under the
  tag); `test:conformance:product-hand`; `gates` vets the daemon under
  both tags; `verify` includes them. Measures: `task check:daemon-hand`
  green; `task gates` OK. Planted: the hand tag dropped from
  `check:daemon-hand` (it then measures the default build twice — the
  task's own `Name()` assertion fails).
- [x] 23.5 **2026-12-07:** the fixture's `product-hand` target; `research.one-schema-run` against a scripted loopback model — passes on both products (the hand build: exactly one definition per request, the help round a tool row). Planted: a second definition offered (`4d7b261`).The conformance scenario for the one-schema run: a
  deterministic fake-model research path on the product fixture asserting
  on the hand build exactly one tool definition per request and
  the `karta help` round as a tool row; on the eino build a completed run.
  (The raw command never reaching the transcript is 24's contract field.) Planted: the
  fake model offering a second tool definition under the hand build (the
  one-definition assertion fails).

## 3. Documents and close

- [x] 23.6 **2026-12-07:** `daemon/boot/AGENTS.md` (the switch), the root map and Verification bullets, `product-context.md` (two builds) (`5e8135d`).`daemon/boot/AGENTS.md` (the two wiring files and what each
  carries); the root `AGENTS.md` (the map's engines lines say how each is
  built; the Verification section names the `-hand` targets and
  `check:daemon-hand`); `docs/product/product-context.md`: the product
  ships as two builds, the window launches the eino build until the
  owner switches.
- [x] 23.7 **2026-12-07:** two read-only rounds: round 1 — 3 P1 (a manifest entry with no client half, which the UI's coverage test would have failed; AC4 grepping output the tasks never print; ward deletion `unavailable` on the hand product but undeclared) + 8 P2; round 2 — 0 P0/P1, 7 P2, the real one being the hand product sending the unfilled roster marker to the model. Every P0/P1 fixed and re-verified by running; each new guard planted (an untagged einohand import → the closure gate names it; the eino file tagged out → the hand closure reaches eino; a failed `go list` → the gate fails closed; einohand told it renders the roster → the hand test fails). `task verify` green on `3edbe1e` (VERIFY_EXIT=0: 271 Playwright, both parity tests, gates + hygiene OK, `check:daemon-hand` OK, both conformance runs ok); the one-shot prints `ALL ACS MET`.Read-only review; every P0/P1 re-verified by running; `task
  verify` green (both builds); the one-shot prints `ALL ACS MET`; each
  AC's FAIL on `main` recorded.
