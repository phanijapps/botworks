# Acceptance — 19-einohand

Exactly five, each a command. Each FAILED on `main` before implementation
(recorded below); each must pass on the branch; the one-shot must print
`ALL ACS MET`. Unit and integration tests only — no daemon, no provider, no
network; a fake model and a fake bus.

`pass` runs the named top-level tests with `-race` and requires every
`--- PASS: <name> (` line, failing on any `--- FAIL:`, `panic:` or `FAIL`
(`go test`'s exit code is never trusted):

```bash
pass() (
  dir=$1; pkg=$2; shift 2
  cd "$dir" || exit 1
  output=$(GOWORK=off CGO_ENABLED=1 go test -race -count=1 -v -run "^($(printf '%s|' "$@" | sed 's/|$//'))$" "$pkg" 2>&1 || :)
  if printf '%s\n' "$output" | grep -Eq '^--- FAIL:|^panic:|^FAIL([[:space:]]|$)'; then printf '%s\n' "$output"; exit 1; fi
  for name in "$@"; do printf '%s\n' "$output" | grep -Eq "^--- PASS: ${name} \(" || exit 1; done
)
```

- [ ] **AC1 — The seam, durable-first events and steering.** The engine
  answers through `AgentEngine`, cancels idempotently, offers one
  definition, persists before it publishes (the result row before its
  frame), and steers against the real store.

```bash
pass engines/einohand . TestEinohandEngineSeam TestEinohandDurableEvents TestEinohandSteering && echo "AC1 MET"
```

- [ ] **AC2 — Mediation and policy parity.** The exact-token rule, refusals
  that never fall back, inner names on the seam.

```bash
pass engines/einohand . TestEinohandCommandRouting TestEinohandInnerPolicy && echo "AC2 MET"
```

- [ ] **AC3 — The engine-contract suite.** The same contract the first
  engine passes.

```bash
pass engines/einohand . TestEinohandContractSuite && echo "AC3 MET"
```

- [ ] **AC4 — An engine under `engines/`, measured like the first.** Its own
  module, in the workspace, in the gate's list, its closure clean.

```bash
test -f engines/einohand/go.mod && grep -q '^module zbot/engine/einohand' engines/einohand/go.mod && grep -q './engines/einohand' go.work && grep -q 'ENFORCED_ENGINES="eino einohand"\|ENFORCED_ENGINES:-eino einohand' scripts/gates.sh && pass engines/einohand . TestBoundary && echo "AC4 MET"
```

- [ ] **AC5 — The record and the boundary to the first engine.** The engine's
  document exists; it never imports the first engine; the map names it; the
  change validates.

```bash
test -f engines/einohand/AGENTS.md && ! grep -l '"zbot/engine/eino"' engines/einohand/*.go | grep -q . && grep -q 'engines/einohand' AGENTS.md && ( export PATH="$HOME/go/bin:$PATH"; openspec validate 19-einohand 2>&1 | grep -q 'is valid' ) && echo "AC5 MET"
```

## Each one FAILED on `main` first

Run against `main` `3621f86` (the main checkout), each command exactly as
written (the `pass` directory is the module, `engines/einohand`, with `.`):

| AC | On `main` | Exit |
|---|---|---|
| AC1 | `cd: engines/einohand: No such file or directory` — no PASS line | 1 |
| AC2 | same | 1 |
| AC3 | same | 1 |
| AC4 | `test -f engines/einohand/go.mod` false; nothing printed | 1 |
| AC5 | `test -f engines/einohand/AGENTS.md` false; nothing printed | 1 |

Corrected during implementation: the ACs first named `engines` as the
`pass` directory, but `engines/` is not a module — `engines/einohand` is
(the 18 commands used the module directory); and AC5's map check needed the
map to say the path, which it now does.

## Spike S1's numbers (task 19.7)

The seam, without a provider — every name-keyed check that exists in
change 19, driven THROUGH the command, each also plant-falsified:

| Case | Result | Plant |
|---|---|---|
| A PreToolUse hook blocks under the inner name; the tool never runs | 0 wrong identities (`TestEinohandInnerPolicy`) | hooks under `bash` → fails; a denied approval run → fails |
| An allowlisted-out verb is refused; no hook sees a lacking capability | 0 | — |
| Local-only drops shared-memory writes before any hook | 0 | — |
| A hallucinated tool is refused by name and recorded under it | 0 | — |
| Durable-first: append → publish → stream, asserted at the publishing seam | 0 events published before append | publish before append → 2 events named |
| A failed durable write fails the run, the loss named | 1 test | — |
| Typed `Delegation` / `AfterApproval` results through the seam | **not exercised in 19** — they arrive with threads and feeds (22); the seam honours `Result.Failed` and gives PostToolUse the result (bounded), and has no string wrapper | — |
| Steering against the REAL store: queued row + receipt, dispatched, confirmed; undelivered on cancel; `ErrNoLiveRun` after the end; the run unreachable before its terminal frame | `TestEinohandSteering` (4 cases) — the first run of the test, before the fix, failed on every `Steer`: `store: invalid queued steering` | the frame published before its receipt; the channel closed before the run is unregistered |
| The result row before the `tool_call` frame; hooks on every decision; a runner error visible | `TestEinohandDurableEvents`, `TestEinohandInnerPolicy` | the frame before the row (2 frames named with 0/1 rows) |
| Round 2: the exit budget starts at the exit; `confirmed` outcomes written with a live context under a model timeout; a steer at exit refused by the queue's reservation (one lock from the closed check through the push — the first engine's steerMu) | `TestEinohandSteering` (8 cases) | the exit context created at run start → the terminal frame lost; `stop()` before confirmed → the run fails with "steering outcome confirmed: context canceled"; the reservation ignoring closed → a dead run accepts a steer |
| **K2** — the schema count on every request (root; no child runs, no fallback and no nudge exist in 19) | exactly 1, every request (`TestEinohandEngineSeam`) | a second schema mounted → fails |

**K1: 0 hits. K2: 1 schema.** The engine-contract suite (`contracttest`)
passes whole: ten groups, including goroutine hygiene and concurrent runs.

## The one-shot (2026-12-07, `8ac8558`)

**`ALL ACS MET`, exit 0.** The verify before it on the same commit:
`VERIFY_EXIT=0` — 271 Playwright tests, both WebKitGTK parity tests,
`gates: OK`, `hygiene gates: OK` (deadcode 0 = baseline, nolint 110 =
baseline), `bundle: OK`; the engine's suite under `-race`: 7 top-level
tests (steering 8 cases, the contract suite's 10 groups).

## Review

Two read-only rounds (`tasks.md` 19.7): round 1 found the steering P0 —
the code was written against the real store's receipt invariants without a
test; the test was written first and failed on every `Steer`. Round 2
found that the fix round's exit context started at run start, and two
steering defects masked by the tests' own timing. Each was fixed with the
test that catches it, and each plant now fails.
