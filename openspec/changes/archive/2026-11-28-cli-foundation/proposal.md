# Proposal

## Why

The CLI is the third client (`docs/architecture/architecture-brief.md`:
Bubbletea + Lipgloss + Cobra at `backend/cmd/zbot`, "connecting to `zbotd`
over the same local HTTP/SSE API"; `docs/product/product-context.md`:
"clients are web, desktop (Wails), and terminal"), and `cmd/zbot` does not
exist. `client-conformance` (archived 2026-11-28) made the foundation
mechanical — the generated Go client (`internal/apiclient`), rule 5.5b
(clients are contract-only), "the second-client test" — and named this
change's first task: **the client conformance suite**, because "same
behavior" across clients is a property of every adapter passing the same
scenarios through its own transport, not of them reading the same spec.
Today nothing runs a client against the contract except the Playwright
specs, and nothing proves a second client matches the first.

## What Changes

- **The client conformance suite** — `internal/apiconformance` (test
  infrastructure, the `internal/engine/contracttest` precedent): a
  throwaway **real** daemon (`cmd/zbotd` built fresh into a temp dir,
  `ZBOT_HOME` temp, a free loopback port, `wards.vault_root` temp — the
  vault's default lives in the operator's Documents, outside the home),
  a `Driver` (the generated client + an SSE `Stream` with an `errs`
  channel, over `internal/apiclient` and its hand-written
  `text/event-stream` decoder `internal/apiclient/sse`), and one Go
  scenario per id. Run only with
  `ZBOT_CONFORMANCE=1` (the LadybugDB suite's precedent; the budget gate
  stays untouched) as `task test:conformance`, wired into `task verify`.
- **The manifest** — `contracts/conformance-scenarios.json`: every
  cross-client behavior with an id and a description; **two-sided
  coverage** as tests: the Go suite fails on an id without a scenario, a
  frontend unit test fails on an id without a `@scenario:<id>` tag in a
  Playwright title (and on a tag naming no id). **Parity gaps** — what
  the web client derives today that a second client would have to copy —
  are listed under `gaps:` with the proposed contract fix — eleven after
  the G1 review re-diagnosed them: the sync chat send's 502 is a
  `ChatExchange` the contract calls `ProviderFailure`; the provider
  mutation error codes are untyped; the warden marker is an id
  convention; replay/live seam dedupe, the replay marker, analysis
  precedence, the transcript's missing tail, the sessions "opaque" cursor
  that is an offset, the events endpoint's 404-that-is-200, no shutdown
  endpoint, `--home` ignored by two server files, cwd-relative extension
  discovery, the tokenizer cache outside the home. The fixture is a
  MEASURED recipe (a probe brought a fresh home up in ≈0.7 s and stopped
  it cleanly); its seven facts are in design D-L2.
- **`cmd/zbot`** — Cobra root `zbot [--address URL]`: `health`,
  `sessions list`, `sessions show <id>`, `sessions watch <id>` (one line
  per streamed event, replay then live, until the stream ends or Ctrl-C),
  `wards list`, `prefs get`. Plain-text output; exit 0 / 1 (contract
  `Error`) / 2 (usage). Formatting only — no derivation. **Lifecycle
  (`daemon start|status`) is its own slice** (`cli-lifecycle`): the G1
  review found two P1s in it — the daemon ignores `--home` for two of its
  files, and a detached child with piped stderr dies of SIGPIPE — and
  nothing in the suite needs it.
- **Rule 5.5b's allow-list becomes a tuple**: `internal/apiclient`
  subtree (any file — the client and its SSE decoder) and
  `internal/apiconformance` (`_test.go` only — the CLI's tests run the
  suite).
- **Out of scope** (their own slices): lifecycle (`cli-lifecycle`); the
  Bubbletea TUI; `sessions send`; `prefs set`; `daemon stop`; the
  contract changes the gap list proposes.

## Capabilities

### New Capabilities

- `cli`: the terminal client — contract-only, the observe/lifecycle
  commands, and client conformance as a test (manifest, Go suite,
  two-sided coverage).

### Modified Capabilities

_None._

## Impact

Backend only: `internal/apiconformance` (non-test `daemon.go` /
`driver.go` + tests + AGENTS.md), `internal/apiclient/sse`, `cmd/zbot`
(+ `AGENTS.md`), `Taskfile.yml` (`test:conformance`),
`scripts/backend-gates.sh` (1.1's exclusion narrowed to `gen.go`; 5.5b),
`docs/development/go-rules.md` (1.1, 5.5),
`backend/AGENTS.md`, `docs/development/cli.md` (operator),
`docs/product/product-context.md`; frontend: the coverage unit test and
`@scenario:` tags on existing Playwright titles. New dependency:
`github.com/spf13/cobra`. No `contracts/openapi.yaml` change (the gap
list proposes some — separate, contract-first). Final gate: zbot-reviewer
(terra), `task verify` (stack stopped; includes the conformance suite).
