# Design

> Planning artifact. Decisions D-G1–D-G6 were RECOMMENDED and are TAKEN as
> recommended (operator, 2026-11-29: "go finish the queues").

## Context (measured — file:line)

The sync send is `POST /api/chat/messages` (`openapi.yaml:1000`,
`operationId: sendChatMessage`; the STREAMING send is `/api/chat/send`,
`:1054`) — the manifest's endpoint strings for the two chat scenarios
were wrong and are corrected here. The 502 body today: `chatErrorView`
(`chat_handlers.go:433–443`) builds the exchange with `error`; the
contract's `ChatExchange` requires only `[messages, end_cursor]`
(`:2039`). The generated Go decodes 502 → `*ProviderFailure` whose fields
are plain strings — a `ChatExchange` JSON leaves them empty
(`gen.go:13194–13200`). The events handler subscribes then replays
(`engine_handlers.go:345–358`) with no existence check; the detail
handler has one: `s.db.Session(id)` → `404 not_found` (`:263–269`).
The warden id is minted at `store/sessions.go:31` (`"ward-" + ward`);
the three `apigen.Session{}` constructions are at
`engine_handlers.go:80, :244, :322`, the list's summary mapping nearby.
The cursor: `strconv.Atoi` with `400 invalid_request` on failure
(`:146–153`); `next_cursor` is emitted when truncated (`:191–193`). The
TS entity pages `5 × 100` with `String(page * 100)` and builds `isWarden`
(`session.svelte.ts:179, :95`). The MODIFIED "Chat send endpoint"
requirement keeps its body BYTE-IDENTICAL to the main spec (G1 F: the
only expansion was my clause; the schema is named in the scenario
instead) — no strict warning.

## Goals / Non-Goals

**Goals:** four derivations removed from every client by the contract;
every fix proven by the suite through the generated clients; the manifest
shrinks. **Non-Goals:** the daemon-side and web-replay gaps (their own
changes); changing how the server reads the cursor (clients no longer
care); the streaming send's shape.

## Decisions — all taken as recommended (operator, 2026-11-29: "go finish the queues")

- **D-G1 Scope:** the four contract-side gaps + the manifest corrections.
  The remaining nine split by where they live: `daemon-parity-2`
  (`daemon.home-flag`: thread the resolved home into `server.New`;
  `daemon.extension-discovery`: a `chitta.extension_dir` key;
  `daemon.shutdown`: an admin endpoint — a security call for the
  operator; `tokenizer.cache-location`: redirect under the home's data
  dir, or record the derived cache in rule 1) and `web-replay-parity` (the five replay/analysis/transcript
  gaps — the web client's replay logic).
- **D-G2 The 502 shape:** a STANDALONE `ChatExchangeFailure` schema
  (`type: object`, `additionalProperties: false`, `required: [messages,
  end_cursor, error]`, the three properties copied) — NOT `allOf` +
  `required`: both generators render a single-`$ref` allOf as an embedded
  struct / an intersection and leave `error` optional (G1). A NEW response
  component `ChatExchangeFailure` referenced ONLY by `sendChatMessage`'s
  502 — `responses/ProviderFailure` is shared by three other operations
  and stays. The TS client needs no logic change (it reads `body.error`
  already); the generated Go's `JSON502` becomes `*ChatExchangeFailure`
  with `Error` a non-pointer — the suite's scenario flips from asserting
  the mismatch to asserting the typed code/reason. Confirmed at apply by
  `git diff` of `gen.go` and `schema.d.ts`.
- **D-G3 The unknown session:** `StreamSessionEvents` checks
  `s.db.Session(id)` as its FIRST statement (before any header — a
  `writeError` after the SSE headers would append JSON to a 200 stream),
  mirroring the sibling handlers' `s.db == nil → 503` guard; 404
  `not_found` with the typed body. Known consequence, recorded: the
  quick-chat `default` row is created lazily on the first send, so its
  events stream is a 404 until then — exactly as its detail endpoint
  already is; `zbot sessions watch default` therefore matches `show`.
  The suite's `events.opens` scenario must CREATE its own session (today
  it streams `default` and passes only because the chat scenarios run
  first in order); `events.unknown-session` streams a fixed id. The CLI's
  `watch` fails fast on the non-200; the idle hint stays for quiet
  sessions; its docs stop naming the gap.
- **D-G4 The warden marker:** a REQUIRED `is_warden: boolean` on `Session`
  and `SessionSummary`; the store owns the convention —
  `func IsWardenID(id string) bool` beside the mint, by PREFIX (the mint's
  exact inverse; not the row's ward, which `LeaveWard` can clear and flip
  the marker under a warden) — and EVERY server construction sets it:
  `engine_handlers.go:80` (CreateGoal), `:177` (the list's summary),
  `:244` (sessionView: detail, create, state, warden-ensure), `:322`
  (CancelSession — a warden can be cancelled). These are keyed literals:
  an omission compiles to `false`, so the handler tests are the only net
  (G1). The TS uses the field in BOTH places: `session.svelte.ts:95`
  (`isWarden: s.is_warden`) and `Chat.svelte:507`
  (`sessions.active?.is_warden`, not `activeId.startsWith('ward-')`); the
  injected `default` literal gains `is_warden: false`. Backward
  compatibility: every existing row gets the field from its id — no
  migration.
- **D-G5 The cursor:** a description change ("the `next_cursor` of a
  previous truncated response; pass it through unchanged; never construct
  it") + ONE hardening line in the path this change documents: a cursor
  past the 32-bit range (or negative) is `400 invalid_request` — today
  `Atoi("9223372036854775807")` succeeds and `offset+limit+1` wraps
  negative into a panic (`engine_handlers.go:148–172`; G1 found it). The
  TS entity pages with `res.nextCursor`, still capped at 5 pages, and
  STOPS when a truncated page carries no `next_cursor` (it is optional in
  the contract). The suite pages a 120-session roster (created) with
  `next_cursor` and asserts non-numeric, negative and 32-bit-overflow
  cursors are `400 invalid_request`.
- **D-G6 The manifest:** gaps `chat.send.502-shape`,
  `events.unknown-session`, `session.warden-marker`, `sessions.cursor`
  removed; scenarios `events.unknown-session` [cli],
  `session.warden-marker` [cli, web — `sessions.spec.ts:349`'s
  "empty wards ensure their warden" tags it; its mock row gains
  `is_warden: true`, else the "Warden" label no longer matches],
  `sessions.cursor` [cli] added; `chat.send.provider-failure` asserts the
  typed decode and its TITLE and endpoint become `POST
  /api/chat/messages`; `chat.stream.provider-failure`'s TITLE says
  `/api/chat/send` (its endpoint already does). The frontend coverage
  test's cli-only set gains `events.unknown-session` and
  `sessions.cursor`.

## Risks / Trade-offs

1. **[A required boolean on every session representation]** → every
   handler that builds a session must set it — four keyed literal sites
   (D-G4) where an omission compiles to `false`; the handler tests (a
   warden lists/reads/cancels `true`, others `false`) are the net, and
   the suite's scenarios cover list, detail and state. Old clients keep
   working (an extra field).
2. **[The cursor doc vs the offset implementation]** → stated honestly
   in the contract ("today a decimal offset; clients pass it through");
   making it truly opaque is a later daemon change if ever wanted.
3. **[The 404 changes the events endpoint's observable behavior]** →
   declared in the change (`CONTRACT_CHANGE=1`), and the web client never
   opens an unknown session (it navigates from the list) — its
   EventSource `onerror` path is unchanged for existing sessions.
4. **[`events.opens` is order-dependent today]** → it creates its own
   session (G1 P1): after the 404 it would pass only when the chat
   scenarios run first.
5. **[Scope creep: the other nine gaps]** → named changes, not this one.

## Migration Plan

Contract-first: the yaml, `task codegen`, the handlers, the TS entity,
the manifest + suite. All additive except the 502's declared shape (which
matches what the server already sends). Rollback = revert; the TS
client's `body.error` read works against either declaration.
