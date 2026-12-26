# Tasks

## 0. Decisions (operator) — D-W1–D-W4 in design.md

- [x] 0.1 Decided (operator, 2026-11-29: "go finish the queues"): D-W1–D-W4
  AS RECOMMENDED; `analysis.precedence` deferred with its reason.

## 1. The contract first

- [x] 1.1 `contracts/openapi.yaml`: the `ReplayDone` schema + the events
  endpoint's description (the control frame; the seam obligation; the
  stream schema `oneOf [TimelineEvent, ReplayDone]`); `before_seq` on
  `GET /api/chat/messages` (exclusive with a non-zero `after_seq`; a
  declared 400); `ProviderMutationErrorCode` + `ProviderMutationFailure`
  referenced by the provider create/update/delete 400/409/503. Verify:
  `task codegen` (zero drift); `BeforeSeq` in both Go bindings and the TS
  params; `ProviderMutationErrorCode` in both Go bindings and the TS
  schema; `ReplayDone` in the TS schema (oapi-codegen emits referenced
  schemas only — the server writes the control frame with its own mirror
  struct, pinned by a wire-shape test).

## 2. Handlers and the store

- [x] 2.1 `store.Tail` + `chat.TailIn`; `SyncChatMessages` honours
  `before_seq` (400 when both cursors are set). Verify: store/chat/handler
  tests — the last page, paging further back, the exclusivity 400.
- [x] 2.2 `StreamSessionEvents` writes `replay_done` after the replay.
  Verify: a handler test (a session with ≥1 event: the frame follows the
  replayed events and precedes the tail; `count` and `last_event_id`
  match).

## 3. The clients

- [x] 3.1 Web: `timeline.svelte.ts` listens for `replay_done` → ends the
  replay at once (the quiet timer stays as the fallback);
  `client.ts`'s `MutationFailure.code` derives from the generated enum.
  Verify: `pnpm check`; the providers specs; a Playwright test driving a
  `replay_done` frame through the fake-`EventSource` harness.
- [x] 3.2 CLI: `watch` drops repeats by the frame's own id (a bounded
  window), prints `-- replay done (N events) --` once to stderr, and the
  control frame does not count as an event for the idle hint; `show`
  fetches the tail with one `before_seq=0&limit=100` request and prints
  `… earlier messages (truncated; page back with before_seq=N)` — N is
  not knowable from the response, so the hint teaches the cursor instead.
  Verify: unit tests (a replayed frame + the control frame + a seam repeat
  + a live frame; the tail + the truncated hint); the suite's
  `transcript.paging` asserts the tail of a fresh session and the
  both-cursors 400 (messages need a provider — the server's handler test
  covers five exchanges).
- [x] 3.3 The manifest: four gaps closed; `analysis.precedence` marked
  deferred with the reason; the suite's scenarios extended
  (`events.opens` asserts the control frame; `transcript.paging` asserts
  the tail). Verify: both coverage tests; the suite under `-race`.

## 4. Docs

- [x] 4.1 `docs/development/cli.md` (`watch`'s marker; `show`'s tail);
  `backend/AGENTS.md` ("The Second-Client Test": the control frame and
  the typed codes as closed examples; the deferral). Verify: no stale
  claim.

## 5. Final gate (integration only)

- [x] 5.1 `task lint:backend`, `task gates:backend`, zbot-reviewer (terra);
  every P0/P1 fixed, P2s dispositioned in findings.md.
- [x] 5.2 `CONTRACT_CHANGE=1 task verify` with the dev stack stopped
  (restart after). Verify: green, or the exception in signoff.md.

## Workflow follow-up

- `openspec archive web-replay-parity -y`; audit `api-contract`;
  `openspec validate --specs`. Then the TUI (Bubbletea + Lipgloss).
  Update `docs/SESSION-HANDOFF.md`. Stage explicitly; push only when the
  operator says.
