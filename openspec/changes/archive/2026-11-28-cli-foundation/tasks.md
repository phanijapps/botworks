# Tasks

## 0. Decisions (operator) — D-L1…D-L8 in design.md

- [x] 0.1 Decided (operator, 2026-11-29: "go recommended"): D-L1…D-L8 AS RECOMMENDED —
  scope (foundation: suite + decoder + manifest + observe commands;
  lifecycle → `cli-lifecycle`, TUI → slice 2), the measured fixture
  recipe, the transport pieces' homes (non-test `daemon.go`/`driver.go` +
  AGENTS.md; the 1.1 exclusion narrowed to `gen.go`; the 5.5b tuple on the
  import token), the manifest with `clients:` + the two-sided rule, the
  12 scenarios + the gap list, cobra now, exit codes + the address
  fallback. Verify: the taken wording recorded here and in design.md.

## 1. The SSE decoder

- [x] 1.1 `backend/internal/apiclient/sse/`: `Decoder` over an `io.Reader`
  — frames of `{Event, Data, ID}`; comment/keep-alive lines, multi-line
  `data:`, a truncated tail (no partial frame emitted), a frame without
  `event:`, a non-JSON `data:` (`[DONE]`). Verify: `sse_test.go` on
  recorded frames (the three writers' shapes) green under `-race`;
  `AGENTS.md` (rule 5.2). Rule 1.1's exclusion narrowed to
  `./internal/apiclient/gen.go` (tasks 4.2) so this package is budgeted.

## 2. The conformance suite

- [x] 2.1 `contracts/conformance-scenarios.json`: the 12 scenarios with
  `clients:` (`health`, `sessions.get` = `[cli]`), the gap list of
  design D-L5 (each with its real fix). Verify: parses; ids unique (2.4).
- [x] 2.2 `backend/internal/apiconformance/` as NON-test files:
  `daemon.go` (the fixture per the measured recipe — `ZBOT_CONFORMANCE`
  checked before building; relative `./cmd/zbotd` build with
  `CGO_ENABLED=1` into a temp dir, `cmd.Dir` = backend root; `<home>/
  config.yaml` from `testdata/config.yaml` (`engine: eino`, the
  free-port address, `wards.vault_root`); fake `HOME` seeded from
  `~/.lbdb` read-only — skip with "run task setup:chitta" when absent;
  `ZBOT_HOME`, `XDG_CACHE_HOME` temp; cwd = backend; wait for `/healthz`;
  stop = cancel streams → SIGTERM → `Wait` with timeout → SIGKILL, exit 1
  accepted only with a stream left open; 3 retries on a fresh port),
  `driver.go` (`Driver`: `Do`, `Stream` — status + `Content-Type` checked
  first, the raw `Client` method never `…WithResponse`; `GoClientDriver`),
  `AGENTS.md` (responsibility, boundaries: never imports the server,
  builds the daemon as a process; entrypoints), `testdata/config.yaml`.
  `ctx` from the caller (rule 2.2); no doc comment naming
  `zbot/backend/cmd/zbotd` (rule 5.1's scan). Verify: `ZBOT_CONFORMANCE=1
  go test ./internal/apiconformance/ -run Fixture` starts and stops a
  daemon; the temp vault exists; the operator's default vault root was
  not created (snapshot `ReadDir` + mtimes when present); the temp cache
  holds the tokenizer cache; `task gates:backend` OK (5.2, 1.1, 2.2).
- [x] 2.3 One Go subtest per manifest id (design D-L5) in
  `scenarios_test.go`; `TestManifestCoverage` fails on an id without a
  scenario and on a scenario without an id. Verify: `ZBOT_CONFORMANCE=1 go test ./internal/apiconformance/`
  green; without the env var it skips before building (log shows no
  build); removing a subtest fails the coverage test (findings).
- [x] 2.4 `Taskfile.yml`: `test:conformance` = `{{.CGO}}
  ZBOT_CONFORMANCE=1 go test -count=1 ./internal/apiconformance/
  ./cmd/zbot/`, in `verify` after `budget:backend`. Verify: `task verify`
  runs it; the budget gate's number is unchanged.
- [x] 2.5 Two-sided coverage: `@scenario:<id>` tags on the Playwright
  titles of the web ids (design "Playwright coverage today");
  `frontend/tests/unit/conformance-coverage.test.ts` parses the manifest,
  greps `tests/*.spec.ts` titles, fails on a web id without a tag or a
  tag naming no id. Verify: removing a tag fails the unit test; passes on
  the tree.

## 3. `cmd/zbot`

- [x] 3.1 Cobra root `zbot [--address URL]` — precedence flag →
  `ZBOT_ADDRESS` → the daemon's documented default bind, a constant
  (`127.0.0.1:8787`); the generated client built once; exit codes per
  D-L8. Verify: unit tests of the resolution; `go build ./cmd/zbot/`.
- [x] 3.2 Commands: `health`, `sessions list`, `sessions show <id>`
  (state + the transcript's pages), `sessions watch <id>` (the decoder
  over the raw stream; one line per frame; SIGINT → 130; an unknown id
  reported as "open, empty stream" — the `events.unknown-session` gap),
  `wards list`, `prefs get` — formatting only. Verify: `cmd/zbot`'s
  tests run the suite through the CLI's own client path
  (`ZBOT_CONFORMANCE=1 go test ./cmd/zbot/`); a recorded-frame test for
  `watch`'s output.
- [x] 3.3 `backend/cmd/zbot/AGENTS.md` (rule 5.2): responsibility
  (contract-only view), boundaries (rule 5.5b's allow-list; never a file
  under the home), entrypoints (the commands). Verify: the reviewer's
  content check.

## 4. Gates and rules

- [x] 4.1 Rule 5.5b's allow-list as a tuple on the import token — the awk
  of findings G1-E (`internal/apiclient/…` any file;
  `internal/apiconformance` only in `_test.go`). Verify: gates pass on
  the tree; negative tests — a `cmd/zz-probe` importing
  `internal/apiconformance` from a non-test file (fails) and from a test
  file (passes); `internal/apiclient/sse` from a non-test file (passes);
  a violating import with an allowed name in its trailing comment (fails
  — the old `grep -v` chain dropped it) — recorded in findings.
- [x] 4.2 `docs/development/go-rules.md`: 1.1's exclusion is the file
  `internal/apiclient/gen.go` (not the path) + `apigen/` as before; 5.5
  (the tuple; the suite's opt-in). No 4.1 change (the package has its
  own tests). `backend/AGENTS.md`: "Clients Are Contract-Only" names the
  suite, the decoder and the address-fallback clause ("the daemon's
  documented default bind is a constant in `cmd/zbot`, not a read of the
  contract"). Verify: the text matches the gate.

## 5. Docs

- [x] 5.1 `docs/development/cli.md` (operator): the commands, the
  address precedence, the suite (`ZBOT_CONFORMANCE=1`; the
  `task setup:chitta` prerequisite), the manifest and how to tag a
  Playwright test, the gap list as the next contract change's input.
  `docs/product/product-context.md`: the CLI's foundation slice exists
  (observe commands; lifecycle and the TUI are next). Verify: the
  commands in the doc run as written.

## 6. Final gate (integration only)

- [x] 6.1 `task lint:backend`, `task gates:backend` (PATH with
  `~/go/bin`), zbot-reviewer (terra) with the diff + command output;
  every P0/P1 fixed, P2s dispositioned in findings.md.
- [x] 6.2 `task verify` with the dev stack stopped (restart after); the
  conformance suite runs inside it; no `CONTRACT_CHANGE`. Verify: green,
  or the exception recorded in signoff.md.

## Workflow follow-up

- `openspec archive cli-foundation -y`; audit the new `cli` spec;
  `openspec validate --specs`.
- Then: `cli-lifecycle` (daemon start|status — `ZBOT_HOME` in the child
  env, stderr to a log file the CLI owns, `--print-pid`, the exe-dir
  extension lookup) and a contract-first change for the gap list
  (`CONTRACT_CHANGE=1`); the TUI after.
- Update `docs/SESSION-HANDOFF.md`. Stage explicitly; push only when the
  operator says.
