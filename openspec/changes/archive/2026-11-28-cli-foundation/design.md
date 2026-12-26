# Design

> Planning artifact. Revised after the adversarial review (G1, 2026-11-28,
> zbot-reviewer — six P1s, findings.md): the lifecycle commands move to
> their own slice (two P1s lived there and nothing in the suite needs
> them); the fixture is a measured recipe (a probe brought a fresh home up
> in ≈0.7 s); manifest entries carry `clients:` so two-sided coverage is
> satisfiable; the chat scenario is renamed to what the server does (its
> contract mismatch recorded); the gap list is re-diagnosed and grows;
> `apiconformance` is non-test files + AGENTS.md; the decoder's full
> contract; the 5.5b awk. Decisions D-L1–D-L8 are RECOMMENDED; the
> operator takes them before apply, then they are recorded here as taken.

## Context (measured — file:line)

**What exists.** `internal/apiclient` (generated: `NewClientWithResponses`,
80 typed methods; SSE operations as a raw `*http.Response`; the
`…WithResponse` variant of a stream does `io.ReadAll` — `gen.go:14280–
14282` — and must never be used for one). Rule 5.5b (`scripts/
backend-gates.sh:160–168`) allow-lists the EXACT string
`"zbot/backend/internal/apiclient"`; rule 1.1 excludes
`./internal/apiclient/*` by path (`:80`); rule 5.1 scans `internal/` for
the literal `zbot/backend/cmd/`, comments included (`:129–131`); rule 5.2
fails any package dir without `AGENTS.md` (`:170–177`). `backend/
AGENTS.md` "Clients Are Contract-Only" + "The Second-Client Test". The
LadybugDB suite skips unless `CHITTA_DRIVER=ladybug` and runs in `task
verify` (`test:chitta:ladybug`, after `budget:backend`) — the opt-in
precedent; every backend task carries `{{.CGO}}`. The brief names the
stack (Bubbletea + Lipgloss + Cobra); none is in `go.mod`.

**The daemon as a process (probe, 2026-11-28).** A fresh home answers
`/healthz` in ≈0.7 s and stops on SIGTERM in <2 s — when the fixture gets
seven things right: the binary is built with `CGO_ENABLED=1` (without
cgo the embedded core rejects the extension); the config file is
`<home>/config.yaml` — NOT `<home>/config/config.yaml` (`config/
resolve.go:53`) — and is STRICT (`KnownFields(true)`, `config.go:286–
290`): `engine: eino` is mandatory (`config.go:292–294`), plus
`server.address: 127.0.0.1:<port>` (`config.go:66`; `validateBind`
accepts an IP host, `:432–443`) and `wards.vault_root: <temp>`
(`config.go:139–141`; the default is the operator's Documents; the
resolver rejects roots inside the home, `wards/resolve.go:32–85`); the
child runs with `HOME=<temp>` seeded with a read-only copy of the
operator's `~/.lbdb` (the embedded core loads its OFFICIAL `fts`
extension from `~/.lbdb/extension/<version>/<platform>/fts/` — the
documented `task setup:chitta` prerequisite; an empty fake HOME fails
with "fts is an official extension"), `ZBOT_HOME=<temp>`,
`XDG_CACHE_HOME=<temp>`; and **cwd = `backend/`**, because the vendored
preload walks `third_party/ladybug-ext` relative to the working
directory (`chitta/internal/ladybug/db.go:486–489`; `ExtensionDir` is
declared and set by nothing). Shutdown: `signal.NotifyContext` on
SIGINT/SIGTERM (`main.go:54–57`), `srv.Shutdown` with a 5 s deadline
(`:365–369`) — but `http.Server.Shutdown` does not cancel request
contexts and the events stream ends only on `r.Context().Done()`
(`engine_handlers.go:360–362`), so an open stream makes shutdown time out
and the daemon exit 1. Two server files resolve the home as
`ZBOT_HOME` → `~/.zbot` and IGNORE `--home` (`ui_preferences_handlers.go:
32–41`, `distillation_handlers.go:17–24`).

**The wire.** SSE frames are `event: <kind>\ndata: <json>\n\n`, no `id:`
lines (`sse_events.go:80`, `chat_handlers.go:304`); the events stream
sends `: heartbeat\n\n` every 20 s (`engine_handlers.go:363–367`); the
OpenAI-compatible stream writes data-only frames ending `data: [DONE]`
(`openai_handlers.go:223–245`); SSE endpoints answer a JSON 4xx BEFORE
opening (`openapi.yaml:1445–1446`). The events endpoint declares 404 for
an unknown session but opens a 200 empty stream (`engine_handlers.go:
334–358`). With no provider, the sync chat send answers 502 with a
`ChatExchange` body (`chat_handlers.go:76–85`) while the contract declares
502 → `ProviderFailure` (`openapi.yaml:1030–1031`): the typed decode
yields empty `Code`/`Reason`.

**What the web client derives today** (the second-client test's inputs):
`ModelsFailureReason = ProviderFailureReason | "unknown" | "daemon"`
(`client.ts:132` — the extra labels are TRANSPORT outcomes: 404 and
fetch failure, `:100–128`); `MutationFailure.code` casts the daemon's
free-string `Error.code` (`client.ts:19–31, 170–176`; the codes come from
`providers_handlers.go:162–169` and are in no contract); the warden
marker `id === "ward-" + name` (`session.svelte.ts:95`; minted at
`store/sessions.go:31`); repeat-frame dedupe by id (`timeline.svelte.ts:
89`; the server subscribes BEFORE replay, `engine_handlers.go:349–351`);
replay-vs-live guessed with a quiet timer (`timeline.svelte.ts:83–87`);
analysis precedence by execution identity then nanosecond stamps
(`session.svelte.ts:134–166`); the sessions cursor synthesized as
`page*100` (`session.svelte.ts:179`; the server requires a decimal
offset, `engine_handlers.go:147–154`, while the contract says "opaque",
`openapi.yaml:1247–1255`); the transcript is forward-only
(`openapi.yaml:960–997`).

**Playwright coverage today** (for the tag convention): `wards.list`
(`wards.spec.ts:29`), `sessions.list` (`sessions.spec.ts:132`),
`sessions.create` (`:194`), `sessions.state` (`run-legibility.spec.ts:
179, 220`), `preferences.put-409` / get (`ui-preferences.spec.ts:243,
88`), `models.list` (`models.spec.ts:22, 37`), `chat.send` 502
(`chat-streaming.spec.ts:106`), finite replay (`sessions.spec.ts:419,
446`); partial — transcript paging (after_seq only; `truncated` always
false), events "stays open" (a route cannot hold a stream); none —
`health`, `sessions.get` (the web client never calls them,
`client.ts:302–366`).

## Goals / Non-Goals

**Goals:** the conformance suite as the definition of "same behavior",
run in `task verify`, against the real daemon, never touching the
operator's files; `cmd/zbot` on the generated client with the observe
commands; 5.5b widened by exactly what those need; every gap the
second-client test finds written down with its real fix. **Non-Goals:**
the lifecycle commands (`cli-lifecycle`); the TUI; `send`; `prefs set`;
any `contracts/openapi.yaml` change (the gap list proposes several —
contract-first changes of their own).

## Decisions — all taken as recommended (operator, 2026-11-29: "go recommended")

- **D-L1 Scope = the foundation slice:** the suite + manifest + SSE
  decoder + `cmd/zbot` skeleton + the observe commands (`health`,
  `sessions list|show|watch`, `wards list`, `prefs get`). Plain text, no
  Lipgloss. **Lifecycle (`daemon start|status`) is its own slice**
  (`cli-lifecycle`): it carries two G1 P1s — the daemon's `--home` is
  ignored by two server files, so the CLI must set `ZBOT_HOME`; a
  detached child with piped stderr dies of SIGPIPE — plus the exe-dir
  extension lookup, and nothing in the suite or the observe commands
  needs them. The TUI is slice 2.
- **D-L2 The suite runs the REAL daemon, black-box — the measured
  recipe** (Context). `TestMain` checks `ZBOT_CONFORMANCE` BEFORE
  building (the budget gate never pays); builds `./cmd/zbotd` (relative,
  `cmd.Dir` = backend root) with `CGO_ENABLED=1` into a temp dir (never
  the tracked `backend/zbotd`); writes `<home>/config.yaml` from
  `testdata/config.yaml` (never `internal/config`); seeds the fake HOME
  from `~/.lbdb` (skips with "run task setup:chitta" when absent, as the
  LadybugDB suite does); starts with cwd = `backend/`; waits for
  `/healthz`; **stops** by cancelling every stream ctx → SIGTERM →
  `Wait` with a timeout → SIGKILL fallback, accepting exit 1 only when a
  stream was left open. Three retries on a fresh port. Skipped unless
  `ZBOT_CONFORMANCE=1`; `task test:conformance` runs it in `task verify`
  after `budget:backend`. *Why not* in-process handlers: the suite would
  import the server — the coupling rule 5.5b keeps out of clients — and a
  client sees a process, not a function.
- **D-L3 Where the transport pieces live.** The decoder is
  `internal/apiclient/sse` (hand-written, unit-tested on recorded frames:
  multi-line `data:`, keep-alive comments, a truncated tail, a frame
  without `event:`, a non-JSON `data: [DONE]`); rule 1.1's exclusion
  narrows to the FILE `./internal/apiclient/gen.go` so `sse/` is
  budgeted. The suite is `internal/apiconformance` as NON-test files —
  `daemon.go` (the fixture), `driver.go` (the `Driver`: the typed
  `Client`, the `Raw` client, `Stream` with the status/content-type check
  and an `errs` channel), `scenarios.go` (the `Scenarios` registry +
  `RunAll`), `AGENTS.md`, `testdata/config.yaml` — plus
  `scenarios_test.go` (the fixture test, the scenario run and
  `TestManifestCoverage`): `cmd/zbot`'s tests import the fixture (test files
  are not importable — the `contracttest` precedent); rule 1.1 applies to
  the two non-test files; no 4.1 exemption (the package has its own
  tests). Non-test fixture code takes `ctx` from the caller (rule 2.2).
  Rule 5.5b's allow-list becomes a tuple matched on the import TOKEN (the
  awk in findings G1-E): `internal/apiclient/…` any file;
  `internal/apiconformance` only in `_test.go`.
- **D-L4 The manifest is `contracts/conformance-scenarios.json`** (JSON,
  not YAML — the frontend's coverage test runs under bare Node):
  `scenarios: [{ id, title, endpoints, clients: [cli, web] }]` and `gaps:
  [{ id, what the web client derives today, proposed fix }]`. Two-sided
  coverage per `clients:` — the Go suite asserts every id has a scenario;
  `frontend/tests/unit/conformance-coverage.test.ts` asserts every id
  that lists `web` is tagged `@scenario:<id>` in some Playwright title,
  and every tag names an id. `health` and `sessions.get` are
  `clients: [cli]` (the web client never calls them). *Parity, honestly:*
  the Go side runs against the REAL daemon; the web side proves the web
  client's behavior against its own route mocks — the tag is a coverage
  ledger, not a shared-server proof.
- **D-L5 Initial scenarios (12):** `health` [cli] · `wards.list` ·
  `sessions.list` · `sessions.create` · `sessions.get` [cli] ·
  `sessions.state` · `transcript.paging` · `preferences.get-reserves` ·
  `preferences.put-409` · `models.list` · `chat.send.provider-failure`
  (what the server does: 502 with a `ChatExchange` body; the typed decode
  shows the mismatch) · `events.opens`. `Driver.Stream` checks status +
  `Content-Type` before decoding and uses the raw `Client` method, never
  `…WithResponse`. No scenario creates a managed provider (it would
  prompt the operator's keyring). The suite READS `~/.lbdb` and a warm
  fastembed cache (`~/.cache/fastembed`, via the fake HOME → absent →
  cold) and writes nothing outside its temp dirs.
  **Gaps (11), each with its real fix:** `chat.send.502-shape` ·
  `provider.mutation-codes` (untyped codes; an `ErrorCode` enum) ·
  `session.warden-marker` (a `Session.role`) · `events.seam-dedupe` ·
  `events.replay-marker` · `analysis.precedence` (a monotonic
  `analysis_seq`) · `transcript.tail` (`before_seq`/`last`, or
  `latest_seq`) · `sessions.cursor` (document the offset, or make it
  opaque) · `events.unknown-session` (the handler) · `daemon.shutdown`
  (an admin endpoint) · `daemon.home-flag` (thread the resolved home into
  `server.New`) · `daemon.extension-discovery` (a `chitta.extension_dir`
  key; `ExtensionDir` is set by nothing) · `tokenizer.cache-location`
  (`$HOME/.cache/tokenizer` regardless of `ZBOT_HOME`; redirect or say so
  in rule 1). Not a gap: `models.failure-reason` — its extra labels are
  transport outcomes every client maps from its own transport.
- **D-L6 (moved to `cli-lifecycle`.)**
- **D-L7 Dependencies:** `github.com/spf13/cobra` now. Bubbletea and
  Lipgloss with the TUI slice.
- **D-L8 Errors and exit codes:** a contract `Error` prints `code:
  message`, exit 1; a transport failure prints `daemon unreachable at
  <address>: <err>`, exit 1; usage, exit 2 (Cobra's default). `watch`
  ends with the stream or on SIGINT (exit 130); `watch <unknown-id>`
  cannot rely on a typed 404 today (the gap) — it prints the open, empty
  stream as such. The address fallback is "the daemon's documented
  default bind, a constant in `cmd/zbot`" (`config.Default().Server.
  Address = 127.0.0.1:8787`) — never read from the contract or the
  daemon's config.

## Risks / Trade-offs

1. **[The suite's cost in `task verify`]** — a cgo build of the daemon
   (≈4 s cold) + ≈0.7 s start + 12 scenarios. → acceptable in verify,
   invisible to the budget gate (opt-in, checked before building).
2. **[A stale `backend/zbotd` artifact]** → the fixture builds into a
   temp dir and never reads it.
3. **[Port selection race]** → retry the fixture start up to 3 times on a
   fresh port.
4. **[The fixture's environment]** — the seven facts of the recipe; a
   `TestFixture` test starts and stops the daemon and asserts the temp
   vault exists and the operator's default vault root was not created
   (snapshot `ReadDir` + mtimes when it exists — an mtime check alone is
   vacuous on a box without it).
5. **[Shutdown with an open stream]** → the stop sequence in D-L2; budget
   ≈5 s for that case.
6. **[The decoder's edge cases]** → recorded frames incl. data-only and
   `[DONE]`; complete frames only.
7. **[`watch` on a quiet session never ends]** — by design; Ctrl-C; a
   context timeout in tests.
8. **[Rule 5.1's false positive]** — a doc comment in the fixture naming
   `zbot/backend/cmd/zbotd` fails the gate; build via the relative path.
9. **[Scope]** — lifecycle and the TUI are their own slices; the gap list
   is the next contract-first change's input, not this one's work.

## Migration Plan

Additive: a new cmd, a new package, a narrowed exclusion and a widened
allow-list, a manifest file, a Taskfile task. Rollback = revert. The
lifecycle and TUI slices build on D-L3/D-L4 unchanged.
