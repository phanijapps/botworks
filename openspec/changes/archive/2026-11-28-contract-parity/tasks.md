# Tasks

## 0. Decisions (operator) — D-G1…D-G6 in design.md

- [x] 0.1 Decided (operator, 2026-11-29: "go finish the queues"): D-G1–D-G6 AS RECOMMENDED —
  scope (the four contract-side gaps; the other nine → `daemon-parity-2`
  and `web-replay-parity`), the 502 as `ChatExchangeFailure`, the 404
  before the stream, `is_warden` required from the store's convention,
  the cursor as a doc change + pass-through, the manifest edits. Verify:
  the taken wording recorded here and in design.md.

## 1. The contract first

- [x] 1.1 `contracts/openapi.yaml`: a STANDALONE schema
  `ChatExchangeFailure` (object, `additionalProperties: false`, required
  `[messages, end_cursor, error]`, the three properties) and a NEW response
  component `ChatExchangeFailure` referenced ONLY by `sendChatMessage`'s
  502 (`responses/ProviderFailure` stays for the other three operations);
  `is_warden` (boolean, required) on `Session` and `SessionSummary`; the
  sessions `cursor` description; the events endpoint's 404 description.
  Verify: `task codegen` regenerates `apigen/gen.go`, `apiclient/gen.go`,
  `schema.d.ts` (zero drift on a second run) and the diff shows Go
  `Error ProviderError` NON-pointer in `ChatExchangeFailure` and TS
  `error: ProviderError` required; `go build ./...`; `pnpm check` (the
  injected `default` literal fails until 3.1 adds `is_warden: false` —
  expected).

## 2. Handlers and the store

- [x] 2.1 `store.IsWardenID(id)` beside the mint (`sessions.go:31`), by
  prefix (the comment says why not the row) + a unit test; ALL FOUR
  construction sites set `IsWarden` from it — `engine_handlers.go:80`
  (CreateGoal), `:177` (the list's summary), `:244` (sessionView), `:322`
  (CancelSession; a warden can be cancelled). Verify: handler tests — a
  warden session lists, reads and cancels with `is_warden: true`; others
  false. (Keyed literals: an omission compiles — the tests are the net.)
- [x] 2.2 `StreamSessionEvents`: as its FIRST statement mirror the
  siblings' `s.db == nil → 503` guard, then `s.db.Session(id)` → `404
  not_found` before any header (a `writeError` after the SSE headers would
  append JSON to a 200 stream). `ListSessions`: the cursor is `400` when
  non-numeric, negative or past `1<<31-1` (today a 32-bit overflow wraps
  into a panic). Verify: handler tests — unknown id → 404 JSON, no
  `text/event-stream`; a known id still streams; `cursor=9223372036854775807`
  → 400 (no panic).

## 3. The clients and the manifest

- [x] 3.1 TS entity: page with `res.nextCursor` (no `page*100`; still
  capped at 5 pages; stop when a truncated page has no `nextCursor`);
  `isWarden: s.is_warden`; the injected `default` literal gets
  `is_warden: false`; `Chat.svelte:507` reads `sessions.active?.is_warden`
  (not `activeId.startsWith('ward-')`). Verify: `pnpm check`;
  `sessions.spec.ts` green — its warden mock row gains `is_warden: true`
  (else the "Warden" label no longer matches); grep `ward-` under
  `frontend/src` → only the daemon's mint remains (none in src).
- [x] 3.2 `cmd/zbot`: `watch`'s hint/doc wording (an unknown id is now the
  typed 404); `cmd/zbot/AGENTS.md`, `docs/development/cli.md`. Verify: the
  conformance test's "unknown id" expectation (already the typed 404 via
  `show`; add `watch`).
- [x] 3.3 The manifest: remove the four gaps; add `events.unknown-session`
  [cli], `session.warden-marker` [cli, web], `sessions.cursor` [cli];
  flip `chat.send.provider-failure` (typed decode; TITLE and endpoint →
  `POST /api/chat/messages`); `chat.stream.provider-failure`'s TITLE →
  `/api/chat/send` (its endpoint is already right); the frontend coverage
  test's cli-only set gains the two new cli-only ids. Verify: the Go
  coverage test + the frontend coverage test green;
  `@scenario:session.warden-marker` on `sessions.spec.ts:349`.
- [x] 3.4 `internal/apiconformance`: the three new scenarios
  (`events.unknown-session` streams a fixed id and asserts the typed 404;
  `session.warden-marker` ensures a warden and reads `is_warden: true`
  on list + detail while another session reads false; `sessions.cursor`
  creates 120 sessions, pages with `next_cursor` to the end, and asserts
  the three bad cursors are 400), the flipped chat one (typed code and
  reason non-empty), and `events.opens` CREATES its own session (no
  order dependence). Verify: `ZBOT_CONFORMANCE=1 go test -race
  ./internal/apiconformance/ ./cmd/zbot/` green; `-run` of
  `events.opens` alone green.

## 4. Docs

- [x] 4.1 `backend/AGENTS.md` ("The Second-Client Test": the warden
  marker and the cursor as CLOSED examples — "were derivations, now
  fields"); `docs/development/cli.md`; `docs/product/product-context.md`
  if it names the convention. Verify: no stale "gap" claim.

## 5. Final gate (integration only)

- [x] 5.1 `task lint:backend`, `task gates:backend`, zbot-reviewer (terra);
  every P0/P1 fixed, P2s dispositioned in findings.md.
- [x] 5.2 `CONTRACT_CHANGE=1 task verify` with the dev stack stopped
  (restart after); the contract diff recorded in findings.md. Verify:
  green, or the exception in signoff.md.

## Workflow follow-up

- `openspec archive contract-parity -y`; audit `api-contract` (MODIFIED +
  ADDED); `openspec validate --specs`. Then `daemon-parity-2` and
  `web-replay-parity`; then the TUI (Bubbletea + Lipgloss — the
  operator's decision, 2026-11-29). Update `docs/SESSION-HANDOFF.md`.
  Stage explicitly; push only when the operator says.
