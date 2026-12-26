# Design

> Planning artifact. Revised after the adversarial review (G1, 2026-11-28,
> zbot-reviewer): the delta now asserts only what the handler does (the
> theme slug is a pattern, catalog membership is the shell's fallback;
> PUTs never read the counter; what a PUT refuses), rule 5.5b is widened
> to the whole backend module (the plugin zone owns `~/.zbot/` data too),
> a third grep proxies "no agent surface", the 500-LOC gate excludes the
> 15k-line generated client by path, and `backend/AGENTS.md`'s
> composition-root sentences are amended in the same change.
> Decisions D-C1–D-C6 were RECOMMENDED and are TAKEN as recommended
> (operator, 2026-11-28: "Apply all").

## Context (measured — file:line)

**Codegen today.** `backend/internal/server/apigen/oapi-codegen.yaml`:
`package: apigen`, `models: true`, `chi-server: true`, output
`internal/server/apigen/gen.go` (4,951 lines). The TS side is
`openapi-typescript` → `frontend/src/shared/api/schema.d.ts` (+ the thin
typed `client.ts`). `Taskfile.yml` `codegen` runs redocly lint, the TS
generation, the one Go generation. The drift gate hashes three files —
`gen_hash()` in `scripts/backend-gates.sh:163` lists `apigen/gen.go`,
`client.ts`, `schema.d.ts`, each read with `2>/dev/null`, so a MISSING
generated file hashes as nothing — and rule 5.3 (`go-rules.md`) names
"apigen + frontend client". Rule 1.1's 500-LOC budget excludes only
`./internal/server/apigen/*` (`backend-gates.sh:79`; `go-rules.md:22`).
`.golangci.yml` excludes no generated path and lint is green. **Nothing
generates a Go client.** `backend/cmd/` holds `zbotd` only; `cmd/zbot`
does not exist yet.

**Probe (2026-11-28):** `oapi-codegen` with `models: true, client: true`
on the current contract generates **15,145 lines, 80 typed `Client`
methods** (incl. `GetUiPreferences`, `PutUiPreferences`), importing only
stdlib and `github.com/oapi-codegen/runtime` (+ `runtime/types`); the
output compiles and vets clean inside the backend module (a scratch
`internal/zzprobe`, removed). SSE operations return the raw
`*http.Response`.

**The dependency graph** (`backend/AGENTS.md` "Downward Dependency
Graph"): `domain → config, registry, eventbus, uiprefs (a leaf: stdlib +
yaml only) → compaction, hooks, tools, wards → server, channels`, with a
plugin zone OUTSIDE `internal/` — `backend/chitta` (the LadybugDB under
`~/.zbot/data/chitta/`) and `backend/distiller`. `:53` and `:60–61` say
"`cmd/*` → server + plugins (composition root)" and "`cmd/zbotd` and
`cmd/zbot` wire everything; they import `server` and below" — the
sentences a client rule must amend. The gate enforces two edges (rule
5.1: eino isolation; `internal/` never imports `cmd/`, `frontend/`,
`desktop/` — `backend-gates.sh:125–134`); the rest is the zbot-reviewer's
checklist item 3. `internal/uiprefs` is imported by
`internal/server/ui_preferences_handlers.go:16` and its test (`:14`) —
`server.go:68` holds only `uiPrefsDir` — and nothing else: a fact.

**The specs.** The preferences endpoint pair's daemon behavior is
specified only in `openspec/specs/desktop-shell/spec.md` "The daemon
remembers the workspace layout and appearance" (four scenarios).
`openspec/specs/api-contract/spec.md` (26 endpoint-shaped requirements)
says nothing about it. The root `AGENTS.md` rule 1 enumerates
`~/.zbot/config/{prompts,mcps,providers}` — not `config/ui.yaml`,
`config/ui.epoch` (`backend/AGENTS.md:94–99` does) and not
`config/schedules/` (daemon-written: `registry/schedules.go:89–99`,
`POST /api/schedules`). `frontend/src/shared/api/client.ts:20–31, 80–85`
already carries UI-usable derivations (`MutationFailure`,
`ModelsFailureReason = … | "unknown" | "daemon"`) — the first known
inputs to the conformance suite. The contract's `servers:` is
`http://127.0.0.1:8787`; `bearerAuth` exists for the OpenAI-compatible
endpoints.

## Goals / Non-Goals

**Goals:** one generated Go client from the one contract, drift-gated
and excluded from the LOC budget by path; the daemon's prefs behavior
specified where an API reader looks — asserting only what the handler
does — with the agent's exclusion stated and proxied by a grep; the
edges that answer real questions gated, not remembered, the plugin zone
included; the second-client rule written where a CLI author will read
it, with the file's own contradictions amended; the constitution
enumerations closed. **Non-Goals:** the client conformance suite (the
CLI change's first task); unifying the two generated Go packages;
A2A/A2C adapters; mesh identity, addressing, or transport security; any
`contracts/openapi.yaml` change; making PUT read the counter (a
contract change if ever wanted — not here).

## Decisions — all taken as recommended (operator, 2026-11-28: "Apply all")

- **D-C1 — the Go client is its own generated package, `internal/apiclient`**
  (`package apiclient`, `models: true, client: true`, output
  `internal/apiclient/gen.go`, config `internal/apiclient/oapi-codegen.yaml`,
  a second `go tool oapi-codegen` step in `task codegen`, its file added to
  `gen_hash` AND a `[[ -f ]]` check beside it). Rule 1.1 excludes
  `./internal/apiclient/*` BY PATH (15k generated lines), `go-rules.md`
  1.1 names it; lint excludes it by path only if flagged (apigen is not
  excluded today and passes). *Why not* `client: true` in `apigen`: the
  CLI would import `internal/server/apigen` — a client depending on the
  server's package, the wrong direction. *Why not* one shared generated
  package (`internal/contract`): the right end state, but a server-wide
  import rename is out of proportion now; the duplicate models are
  GENERATED from one source in one task and hashed by one gate — a second
  file, not a second truth. *Why not* hand-written: the constitution
  forbids hand-rolled bindings. Consequences recorded: (a) SSE operations
  return the raw `*http.Response` — the CLI reads `text/event-stream`
  with its own small decoder, as `frontend/src/shared/sse/` does; "no
  hand-rolled bindings" governs request/response shapes, not stream
  parsing. (b) The base URL is config in the client (`--address` / env),
  never the contract's `servers:` entry — the same knob points a client
  at a peer zbot.
- **D-C2 — the client rule, gated (rule 5.5b), over the WHOLE module:**
  every `cmd/<name>` other than `zbotd` may import `"zbot/backend/…"` only
  via `internal/apiclient` and its own subtree — `chitta`, `distiller`
  and any future package included, because they own data under `~/.zbot/`
  and a client that imported them would bypass the daemon while passing a
  narrower rule. `*.go` includes `_test.go`: a CLI test cannot start
  `internal/server` in-process — it uses `httptest` or a dev daemon
  (written into `backend/AGENTS.md`). Lifecycle commands (`zbot daemon
  start`) exec the daemon binary and read none of its files. Vacuous
  until `cmd/zbot` exists — written now so the CLI's first commit meets
  it. `backend/AGENTS.md:53` and `:60–61` are amended to say so.
- **D-C3 — the prefs boundary is specified AND gated.** `api-contract`
  gains "Preferences endpoints" asserting only what
  `ui_preferences_handlers.go` / `uiprefs` do (the slug is a PATTERN;
  PUT never reads the counter; validation precedes the order check;
  GET never writes the document) with a "No agent surface" scenario.
  Rule 5.5a: the import `"zbot/backend/internal/uiprefs"` appears only
  under `internal/server/` and the package itself (`cmd/zbotd` included
  in the ban — the graph says server only); rule 5.5a′: the literals
  `"ui.yaml"` / `"ui.epoch"` appear in no Go file outside
  `internal/{uiprefs,server}/` — the only mechanical proxy for "no agent
  surface" (raw-path access without the import). The agent's I/O boundary
  is its tool surface; a prefs tool would be a Timeline-visible action
  the shell must honor — the wrong direction.
- **D-C4 — the second-client test, as a rule in `backend/AGENTS.md`:**
  "anything a second client would have to re-derive from raw events to
  match the UI is a contract gap — fix the contract (`openspec` change to
  `contracts/openapi.yaml` or the state snapshot), never copy the
  derivation." A judgment, so it lives in AGENTS.md, not `go-rules.md`;
  its mechanical half is the conformance suite, owned by the CLI change,
  whose first inputs are the derivations `client.ts` already carries
  (recorded in the handoff so the rule is not born with unlisted
  exceptions).
- **D-C5 — rule 5.5's shape: three path-anchored greps, not a tier
  table.** The script's idiom (`grep -rln … | grep -v …` → `note`),
  anchored on the quoted import path (`"zbot/backend/…"`), `-l` paths
  starting `./`, so comments, `//go:generate` lines and `apigen/gen.go`'s
  `UiPreferences` type names cannot match. A full per-package tier map
  would rot; the general graph stays the reviewer's. Each grep is proven
  once by a negative test recorded in findings.md.
- **D-C6 — the constitution enumerations close:** root `AGENTS.md` rule 1
  names `~/.zbot/config/ui.yaml`, `config/ui.epoch` ("the daemon-owned
  shell preferences; no agent reads them") and `config/schedules/` (also
  daemon-written, also missing) — the sync ui-preferences missed (DoD #1).

## Risks / Trade-offs

1. **[Generated-client size and quirks]** — 15k lines; SSE as raw
   responses. → the LOC gate excludes by path; `internal/apiclient/
   gen_test.go` drives `GET /api/health` and one preferences GET/PUT
   pair (a 409 surfaced as the typed error) against `httptest` —
   satisfies rule 4.1's floor; the CLI's stream decoder is its own unit.
2. **[Two generated model sets]** → both from `contracts/openapi.yaml` in
   one `task codegen`, both in `gen_hash` (now with the missing-file
   check); a contract edit regenerates both or fails the gate.
3. **[The `cmd/` rule is vacuous today]** → deliberate (D-C2); the
   negative test in findings.md proves it bites — including a probe
   import of `zbot/backend/chitta`.
4. **[A delta asserting more than the code]** — the review found two →
   fixed by re-wording; task 2.1 keeps the rule: any wording the handler
   does not match is corrected in the delta, never papered over.
5. **[The spec move loses a scenario at archive]** → the audit table
   (tasks 2.3): the four original scenarios map to three verbatim + one
   re-worded in `desktop-shell`; the daemon half maps to seven scenarios
   in `api-contract`; catalog membership is recorded as the shell's
   fallback (D-P3), not the daemon's check.
6. **[`backend/AGENTS.md` contradicts itself]** → task 3.4 amends the
   composition-root sentences and the ASCII graph in the same edit.
7. **[Scope creep: the conformance suite]** → out. It needs a second
   client to run against; the CLI change starts with it.
8. **[`task verify` without `CONTRACT_CHANGE`]** → correct: the contract
   file is untouched; the gate's own note (`backend-gates.sh:155–160`)
   warns of pre-existing uncommitted contract work, so task 5.2 first
   confirms `git status --porcelain` is clean on `contracts/`,
   `apigen/`, `frontend/src/shared/api/`.

## Migration Plan

Additive. The new package is imported by nothing yet; the gates are three
greps; the specs move text between capabilities. Rollback = revert the
commit. The CLI change builds on D-C1/D-C2 unchanged.
