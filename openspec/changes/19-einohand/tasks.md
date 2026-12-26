# Tasks

einohand's seam, change 19 of five (`plan.md` §10, v3 numbering): the module,
one `bash` schema, `karta` mediated at the first token, verbs under inner
names, durable-first rows and events, the engine-contract suite. Nothing is
selectable yet. Per commit: the touched units green; every guard
plant-falsified (make it fail by breaking the rule it guards, restore — one
"planted:" clause per task). The first engine is read, never imported.

## 1. The module and the schema

- [x] 19.1 **2026-12-07:** `engines/einohand` (module `zbot/engine/einohand`; replaces to `../../zh`, `../../shards/engine`), `go.work`, `AGENTS.md`; the `bash` schema; the lean driver's round over a scripted fake. `TestEinohandEngineSeam` — 8 cases. Planted: a second schema mounted (fails). With 19.2 in `a926011`. The superseded branch is gone.Worktree `factory/19-einohand` from `main`; the superseded
  `factory/18-einohand` branch and worktree removed (its plan lives on here,
  amended). `engines/einohand` as
  its own module (`zbot/engine/einohand`; replaces to `../../zh` and
  `../../shards/engine`), `go.work`, `ENFORCED_ENGINES="eino einohand"`,
  `AGENTS.md`. Then the package skeleton: constructor and dependency
  contracts, `Name`, `Cancel`, `IsLive`, `Steer`, `Resume` parity, the
  `bash` schema (`bash_schema.go`), and the lean driver's first round over a
  fake Eino model. Measures: `TestEinohandEngineSeam` — the seam answers,
  cancellation is idempotent, exactly one definition on every request.
  Planted: a second schema mounted.
- [x] 19.2 **2026-12-07:** `run_records.go`: append → publish → stream through two seams; a failed durable write is counted, named in a step and fails the run (no nolint marker: the ratchet caught +5 and was right). `TestEinohandDurableEvents` + the loss subtest. Planted: publish before append — the seam check names 2 events (`a926011`).Durable-first records (`run_records.go`): the intent row before
  execution, the result row after, `agent_step` / `tool_call` /
  `hook_decision` / `session` appended before publication, the run's
  attribution, usage, safe call descriptors. Measures:
  `TestEinohandDurableEvents` (real SQLite, fake model, fake bus). Planted:
  publishing before the append; a swapped row ID.

## 2. The command and the seam

- [x] 19.3 **2026-12-07:** `karta_command.go`; `TestEinohandCommandRouting` — the token rule (9 mediated, 16 shell), the strict parse (6 good, 8 refused), per call id through the engine. Five parser defects the first run of the test found: two-word verbs, JSON captured verbatim, option-like verbs, arity at parse time. Planted: both control-character checks removed → call a then reads not_available instead of invalid_input (`2ce3410`).`karta_command.go`: the exact-token rule, one strict parse (fixed
  words, quoted atoms, `--json` objects, `--` task text, the 16 KiB command
  cap, the 48 KiB result cap), the verb registry and `help`. Measures:
  `TestEinohandCommandRouting` — mediated, invalid-after-`karta` refuses and
  never falls back, pipes / `sudo` / `$(…)` / `env` / `nohup` / `exec` /
  backticks / quoted `karta` / `kartax` are not mediated. Planted: an invalid
  leading `karta` routed to the shell path.
- [x] 19.4 **2026-12-07:** `capability_dispatch.go`; `TestEinohandInnerPolicy` — 4 cases. Planted: hooks under the wire name; a denied approval run (`6ca1cb8`).`capability_dispatch.go`: the per-run inventory, inner-name
  execution with PreToolUse / PostToolUse, the allowlist, local-only and
  depth rules, typed approvals, the stable result codes. Measures:
  `TestEinohandInnerPolicy` — a hook blocks under the inner name, an
  allowlisted-out verb is refused, a denied approval never runs, the record
  carries the inner name while the assistant row carries `bash`. Planted:
  hooks applied under `bash`; a denied approval run.

## 3. Proof and close

- [x] 19.5 **2026-12-07:** `TestEinohandContractSuite`: ten groups pass under `-race`. Planted: the completion frame dropped (`0acb97c`).The engine-contract suite against einohand: `TestEinohandContractSuite`
  runs `contracttest.Suite` with the first engine's fixture shape
  (`engines/eino/adapter_test.go:273`). Planted: a frame the suite checks,
  dropped from the driver.
- [x] 19.6 **2026-12-07:** `boundary_test.go`; `ENFORCED_ENGINES="eino einohand"`; the hygiene `MODULES` (its closed-set assertion refused until then); the map and the package document. `task gates` OK, `task hygiene` OK (deadcode 0, nolint 110 = baseline). Planted: the shard allowance removed (`9a055e4`).`engines/einohand/boundary_test.go` (the first engine's pattern):
  the module's closure, standalone, is `zbot/zh`, `zbot/shard/*` and itself.
  Measures: `TestBoundary`; `task gates` with `einohand` in
  `ENFORCED_ENGINES`. Planted: the shard allowance removed (names the shard
  deps); an engine importing `zbot/daemon/uiprefs` with its module made to
  resolve (6.6 names it).
- [x] 19.7 **2026-12-07:** spike S1 recorded (K1 0, K2 1). Two review rounds: round 1 — 1 P0 (steering non-functional against the real store; confirmed by running before the fix) + 6 P1 + the P2s; round 2 — 1 P0 (the exit context's budget started at run start) + 2 P1 (`confirmed` after `stop()`; the Steer→exit window) + P2s. Every P0/P1 fixed with the test that catches it, each planted; `task gates: OK`; `task hygiene` OK (deadcode 0, nolint 110 = baseline — the one marker the ratchet caught became a recorded loss); lint 0; `task verify` green on `8ac8558` (VERIFY_EXIT=0: 271 Playwright, both parity tests, gates + hygiene OK); the one-shot prints `ALL ACS MET`; each AC's FAIL on `main` recorded. The root map names the engine.Spike S1 recorded in `ACCEPTANCE.md` (K1: zero hits; K2); review round 2 (1 P0: the exit context's budget started at run start — every run over 5 s lost its terminal frame half the time; 2 P1: `confirmed` outcomes written after `stop()` under a model timeout; the Steer→exit window not closed) fixed with the tests that catch each, each planted; the
  root `AGENTS.md` map gains the second engine; read-only review; every
  P0/P1 re-verified by running; `task verify`; the one-shot prints
  `ALL ACS MET`; each AC's FAIL on `main` recorded.
