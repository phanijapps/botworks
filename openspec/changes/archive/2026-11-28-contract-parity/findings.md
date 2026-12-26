# Findings — contract-parity

## G1 — adversarial review of the plan (zbot-reviewer, read-only, 2026-11-29)

No P0. Three P1, twelve P2; all fixed in the plan before apply.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | `allOf: [ChatExchange]` + `required: [error]` leaves `error` OPTIONAL in both generators — oapi-codegen renders a single-`$ref` allOf as an embedded struct (`Error *ProviderError`), openapi-typescript as an intersection | Fixed: a STANDALONE schema (object, additionalProperties false, the three properties, required) — Go `Error ProviderError`, TS `error` required; confirmed by the codegen diff at apply |
| 2 | P1 | `responses/ProviderFailure` is shared by four operations (`openapi.yaml:169, :958, :1034, :1097`) | Fixed: a NEW response component for `sendChatMessage`'s 502 only |
| 3 | P1 | A second client derivation of the warden id: `Chat.svelte:507` `activeId.startsWith('ward-')` | Fixed: `sessions.active?.is_warden` |
| 4 | P1 | `events.opens` becomes order-dependent after the 404 (it streams `default`, which the chat scenarios create first) | Fixed: the scenario creates its own session; the unknown-id scenario uses a fixed id |
| 5 | P2 | `default` before its first send is a 404 on the events endpoint (the row is created lazily) | Recorded in D-G3 + the spec (consistent with the detail endpoint); the `s.db == nil → 503` guard mirrored |
| 6 | P2 | The check must precede the header writes (a `writeError` after SSE headers appends JSON to a 200); no subscription leaks either way | Fixed: "first statement" |
| 7 | P2 | The Go site list was incomplete and "compile error" is no safety net (keyed literals): `:80, :177, :244, :322` | Fixed: all four named; `:322` (CancelSession) computes the marker; the tests are the net |
| 8 | P2 | `IsWardenID` by prefix, not the row (`LeaveWard` can clear a warden's ward) | Fixed: the prefix, with the reason in the comment |
| 9 | P2 | A 32-bit-overflow cursor panics the handler (`Atoi` succeeds, `offset+limit+1` wraps) | Fixed: `400` past `1<<31-1` or negative; pinned by the scenario |
| 10 | P2 | The TS loop must stop on a truncated page without `next_cursor` (optional in the contract) | Fixed |
| 11 | P2 | The warden test's mock row lacks `is_warden` (the label would fall back to the id); the injected `default` literal fails svelte-check | Fixed in 3.1/3.3 |
| 12 | P2 | The frontend coverage test hard-codes the cli-only set | Fixed: extended |
| 13 | P2 | The manifest's `chat.stream` TITLE (not its endpoint) says `/api/chat/stream` | Fixed: the title |
| 14 | P2 | The strict warning was avoidable: keep the MODIFIED body byte-identical and name the schema in the scenario | Fixed — `--strict` passes |

Correct, confirmed by the reviewer: the web client never streams an
unknown id (it connects only for a roster session, and both creation
paths re-list before selecting); cleared sessions keep streaming (no
soft-delete column); the CLI already fails fast on a non-200; the
doc-only cursor change is honest for pass-through clients (no Playwright
mock uses `cursor=`).

## Implementation notes (apply, 2026-11-29 — operator: "go finish the queues", D-G1–D-G6 taken as recommended)

| # | What | Why |
|---|---|---|
| 1 | The contract edit was done twice: the first `is_warden` insert split the `ward` property from its own `description` (redocly: "duplicated mapping key") | the three-line anchor ended at `maxLength`; the description followed — the properties were reordered by hand |
| 2 | **Confirmed in the generated code:** Go `ChatExchangeFailure.Error ProviderError` (non-pointer) and TS `error: …` required; `JSON502 *ChatExchangeFailure` appears exactly once (the sync send) | the design's claim, now a fact |
| 3 | `db.Session(id)` reports a missing row as `(nil, nil)` — the detail handler checks `sess == nil`; my first events check looked only at `err` and the unknown id reached the (nil) bus | mirrored verbatim; the handler test caught it (the panic was the harness's nil bus) |
| 4 | Two existing stream tests (`intent_stream_test.go`) replayed events for sessions with no row — a state the store's request paths never produce | they now `EnsureSession` first; the contract's 404 is deliberate |
| 5 | `EnsureWardenWithResponse` sends no body; the operation requires a JSON content type → 415; then 404 — the ward must exist in the vault | a `RequestEditorFn` sets the content type; the scenario creates a ward directory in the fixture's vault (a ward is a directory) |
| 6 | `engine_handlers.go` hit 501 LOC (rule 1.1) with the four `IsWarden` lines | the SSE stream (`StreamSessionEvents`) moved to `events_handlers.go` — the seam the file always had |
| 7 | "A known session still streams" is proven by the suite's `events.opens` (a real bus), not the unit harness (nil bus) | recorded in the test |

Verified: server + store tests green (3 new: the warden marker on list /
detail / state, the events 404, the cursor bounds); `sessions.spec.ts`
13/13 with the mock row's `is_warden`; the coverage test 4/4 with the two
new cli-only ids; the suite 16/16 under `-race` in both packages (the
chat assertion flipped to the typed decode; `events.opens` creates its own
session; 120 sessions paged with `next_cursor`; three bad cursors 400);
lint 0; gates OK under `CONTRACT_CHANGE=1`.

## The contract diff (rule 5.3: declared — `CONTRACT_CHANGE=1`)

- `components.schemas.ChatExchangeFailure` — NEW: the exchange with
  `error` required (standalone, not allOf).
- `components.responses.ChatExchangeFailure` — NEW; referenced ONLY by
  `sendChatMessage`'s 502 (`responses.ProviderFailure` stays for the
  other three operations).
- `components.schemas.Session` + `SessionSummary` — `is_warden`
  (boolean) added to both properties and both `required` lists.
- `ListSessions` `cursor` — description: the `next_cursor` of a previous
  truncated response, passed through; a cursor the server cannot read is
  a typed 400; paging stops when a truncated page carries no
  `next_cursor`.
- `streamSessionEvents` — description: a session the store does not hold
  is 404 `not_found` before any stream header.
- Regenerated: `apigen/gen.go`, `apiclient/gen.go`, `schema.d.ts` (zero
  drift on a second run).

## G2 — DoD review of the implementation (zbot-reviewer, read-only, 2026-11-29)

No P0. Two P1, five P2; all fixed.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | A stale comment above `watch`'s hint still described the closed gap (`commands.go:152–154`) | Fixed: the comment says what the hint is for now |
| 2 | P1 | The design's named net had a hole: CancelSession's `IsWarden` — the keyed-literal site D-G4 singled out — had NO test (no server test hits `/cancel`; the unit harness has no engine) | Fixed: the suite's `session.warden-marker` cancels the warden on the real daemon and asserts the view carries the marker (the bodyless POST needs the guard's JSON content type — a `RequestEditorFn`, shared with the warden ensure) |
| 3 | P2 | `scenarios.go`'s comment claimed "in the manifest's order" and named `manifest_test.go` | Fixed |
| 4 | P2 | `backend/AGENTS.md`'s "still open" list omitted `tokenizer.cache-location` (9 gaps, 8 named) | Fixed; D-G1 assigns it to `daemon-parity-2` |
| 5 | P2 | The manifest's `events.seam-dedupe` still pointed at `engine_handlers.go:349–351` after the SSE stream moved | Fixed: `events_handlers.go:40–41` |
| 6 | P2 | Two Playwright mocks omitted the now-required `is_warden` on warden rows/bodies (`rail-peek.spec.ts:70–71`, `sessions.spec.ts:382`) | Fixed |
| 7 | P2 | Three redundant `EnsureSession("sess-a")` blocks in `TestSSEFramesAttributed` (a pre-existing call already ensured the row) | Removed |
| 8 | P2 | The scenario title promised "state" for the warden; only the shell's state was asserted | Fixed: the warden's state → `true` asserted |

Post-G2: server tests green; the suite 16/16 under `-race` in both packages
(the warden-marker scenario now covers list, detail, state ×2 and
cancel); Playwright 178 (the two touched specs 26/26); unit 63/63; lint 0;
gates OK under `CONTRACT_CHANGE=1`.
