# Tasks

## 0. Decisions (operator) — D-C1…D-C6 in design.md

- [x] 0.1 Decided (operator, 2026-11-28: "Apply all"): D-C1…D-C6 AS RECOMMENDED —
  the Go client as its own generated package `internal/apiclient`
  (LOC-excluded by path); the client rule over the WHOLE module (plugin
  zone included; `_test.go` included; the composition-root sentences
  amended); the prefs boundary specified as the handler behaves and gated
  by two greps (import + literals); the second-client rule in
  `backend/AGENTS.md`; rule 5.5 as three greps; the constitution
  enumerations (ui.yaml, ui.epoch, schedules). Verify: the taken wording
  recorded here and in design.md ("Decisions — taken").

## 1. The generated Go client

- [x] 1.1 `backend/internal/apiclient/oapi-codegen.yaml` (`package:
  apiclient`, `models: true`, `client: true`, output
  `internal/apiclient/gen.go`); a second `go tool oapi-codegen` step in
  `Taskfile.yml` `codegen` after the server generation. Verify: `task
  codegen` regenerates both files with zero diff on a second run; the
  output is the probe's shape (~15k lines, 80 `Client` methods); `go
  build ./...` and `go vet ./...` clean.
- [x] 1.2 `backend/internal/apiclient/gen_test.go`: an `httptest` server
  serving the health response and one preferences GET/PUT pair; the
  generated `Client` driven against it (typed params/body, decoded
  response, a 409 surfaced as the typed error). No import of
  `internal/server`. Satisfies rule 4.1's floor. Verify: `go test
  ./internal/apiclient/` green under `-race`.
- [x] 1.3 `backend/internal/apiclient/AGENTS.md` — the package's one
  hand-written file: generated from `contracts/openapi.yaml` by `task
  codegen`; never hand-edit `gen.go`; the client every `cmd/` but `zbotd`
  uses; SSE bodies are read by the caller; the base URL is the caller's.
  Verify: rule 5.2 gate OK; the reviewer's content check.

## 2. Specs placed where the behavior lives

- [x] 2.1 `api-contract` ADDED "Preferences endpoints" with its seven
  scenarios as drafted in `specs/api-contract/spec.md` — each line
  checked against `internal/server/ui_preferences_handlers.go` and
  `internal/uiprefs/uiprefs.go` (G1 already corrected two: the slug is a
  PATTERN and an unknown well-formed slug is stored; PUTs never read the
  counter). Any remaining mismatch is corrected in the delta, never
  papered over. Verify: `openspec validate client-conformance --strict`.
- [x] 2.2 `desktop-shell` MODIFIED: same header; the shell's half only;
  three scenarios verbatim, "A broken file never blocks startup"
  re-worded to the shell's view; the pointer to `api-contract`. Verify:
  `openspec validate client-conformance --strict`.
- [x] 2.3 The audit table for the archive (in findings.md): each of the
  four original `desktop-shell` scenarios → kept verbatim / re-worded;
  each daemon behavior (epoch reservation, the document never written on
  a read, 409, no clock, what a PUT refuses incl. validation-before-
  order, missing/unparseable file, unreadable/malformed/unwritable
  counter, no agent surface) → its `api-contract` scenario; catalog
  membership → the shell's fallback (D-P3), not a daemon check. Verify:
  the table has no "lost" row before `openspec archive`.

## 3. Gates and rules

- [x] 3.1 `scripts/backend-gates.sh` rule 5.5a (path-anchored, cwd
  `backend/`): `grep -rln --include='*.go' '"zbot/backend/internal/uiprefs"' .`
  minus `^\./internal/(server|uiprefs)/` → `note` (so `cmd/zbotd` and
  every agent-zone package are banned too — the graph says server only);
  rule 5.5a′: the literals `"ui.yaml"` and `"ui.epoch"` in `--include=
  '*.go'` outside `^\./internal/(server|uiprefs)/` → `note` (the proxy
  for "no agent surface"). Verify: the gate passes on the tree; two
  negative tests (a stray import from `internal/tools`; a literal in
  `internal/engine`) fail with the notes, reverted — recorded in
  findings.md.
- [x] 3.2 Rule 5.5b: for each `backend/cmd/<name>` other than `zbotd`,
  `grep -rn --include='*.go' -E '^\s*([A-Za-z_][A-Za-z0-9_]*\s+)?"zbot/backend/'`
  minus `"zbot/backend/internal/apiclient"` and the cmd's own subtree
  `"zbot/backend/cmd/<name>["/]` → `note` with file:line. `_test.go` is
  in scope by design (a CLI test uses `httptest` or a dev daemon).
  Verify: passes today (only `zbotd`); three negative tests via a
  temporary `cmd/zz-probe/main.go` importing `internal/config`,
  `internal/server`, and `zbot/backend/chitta` each fail, reverted —
  recorded in findings.md.
- [x] 3.3 `scripts/backend-gates.sh`: rule 1.1's exclusion gains
  `! -path './internal/apiclient/*'` (by path, never `-name gen.go`);
  `gen_hash()` keeps its three files AND `[[ -f internal/apiclient/
  gen.go ]] || note "rule 5.3: internal/apiclient/gen.go missing — run
  task codegen"` runs before it. `docs/development/go-rules.md`: 1.1
  names both generated dirs; 5.3 names "apigen + apiclient + frontend
  client"; new 5.5 — "Edges are gated: preferences are a server-only
  leaf and nowhere else in Go; clients are contract-only over the whole
  module" — with its *Why* and **[gate]** (the three greps; `_test.go`
  in scope). Verify: `PATH=$HOME/go/bin:$PATH task gates:backend` OK;
  the rules doc reads rationale + enforcement for 1.1, 5.3, 5.5.
- [x] 3.4 `backend/AGENTS.md`: amend `:53` ("cmd/zbotd → server + plugins
  (composition root)"; "cmd/<client> → internal/apiclient only (rule
  5.5b)") and `:60–61` ("`cmd/zbotd` wires everything…; every other
  `cmd/` imports the module only through `internal/apiclient`, tests
  included"); add `apiclient` (generated leaf: stdlib +
  oapi-codegen/runtime) to the ASCII graph; under the graph, "uiprefs is
  a leaf imported only by `server`, and its file names appear nowhere
  else — gated (5.5a)"; a new "Clients are contract-only" section (the
  `cmd/` rule, SSE from the response body, lifecycle commands exec the
  daemon, never a file under `~/.zbot/`, a CLI test cannot start
  `internal/server` in-process) and "The second-client test" (design.md
  D-C4 wording, naming `client.ts`'s existing derivations as the
  conformance suite's first inputs). Verify: the file no longer says
  `cmd/zbot` imports `server`; the reviewer's content check.
- [x] 3.5 Root `AGENTS.md` rule 1: the enumeration gains
  `~/.zbot/config/ui.yaml`, `config/ui.epoch` (the daemon-owned shell
  preferences behind `GET/PUT /api/ui/preferences`; no agent reads them)
  and `config/schedules/` (daemon-written via the registry and
  `POST /api/schedules`). Verify: `git diff` shows only that sentence;
  every daemon-written path under `config/` is named
  (`config/resolve.go:15` is the list to check against).

## 4. Docs

- [x] 4.1 `docs/development/ui-preferences.md`: a "Who reads the file"
  section — the daemon (the endpoint pair), every client through the
  contract (the CLI to come), never the agent (no tool; gated two ways);
  note that PUT never reads the counter and an unknown well-formed theme
  slug is stored. Verify: it agrees with 2.1, 3.4 and 3.5.

## 5. Final gate (integration only)

- [x] 5.1 `task test:backend` (`-race`), `task lint:backend` (exclude
  `internal/apiclient` by path in `.golangci.yml` ONLY if flagged),
  `task gates:backend` (PATH with `~/go/bin`), zbot-reviewer (terra)
  over the diff to `/tmp/*.diff` with command output supplied; every
  P0/P1 fixed, P2s dispositioned in findings.md. Verify: the gate rounds
  recorded in findings.md.
- [x] 5.2 Precondition: `git status --porcelain -- contracts/ backend/
  internal/server/apigen/ frontend/src/shared/api/` is clean (the gate's
  own note warns of pre-existing uncommitted contract work). Then
  `task verify` with the dev stack stopped (restart after) and **no**
  `CONTRACT_CHANGE`; the budget gate at its 32 s line. Verify: green, or
  the exception recorded in signoff.md.

## Workflow follow-up

- `openspec archive client-conformance -y`; audit BOTH synced specs'
  `### Requirement`/`#### Scenario` headers against the table in 2.3;
  `openspec validate --specs`.
- Then the CLI change: its FIRST task is the client conformance suite
  (every adapter passes the same scenarios through its own transport;
  `client.ts`'s `MutationFailure` / `ModelsFailureReason` derivations are
  its first inputs), built on `internal/apiclient` under rule 5.5b.
- Update `docs/SESSION-HANDOFF.md`. Stage explicitly; push only when the
  operator says.
