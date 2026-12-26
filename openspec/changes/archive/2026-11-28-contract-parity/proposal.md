# Proposal

## Why

`cli-foundation` recorded thirteen parity gaps — things the web client
derives today that a second client would have to copy — each with a
proposed contract fix. Four of them are pure contract-side fixes whose
server behavior is already (or trivially) right; closing them removes a
derivation from EVERY client, which is the point of "the backend is the
single point of contact":

1. **The sync chat send's 502 is a `ChatExchange` the contract calls
   `ProviderFailure`** (`internal/server/chat_handlers.go:76–85` answers
   the persisted rows + `error`; `openapi.yaml:1096–1097` declares
   `ProviderFailure`). The web client already reads `body.error`
   (`frontend/src/shared/api/client.ts:492–497`) — correctly, against
   the contract; the generated Go client decodes an all-empty struct
   (`internal/apiconformance` asserts the mismatch today).
2. **The events endpoint declares 404 for an unknown session but opens a
   200 empty stream** (`engine_handlers.go:335–358` never checks;
   `openapi.yaml:1445–1446`). `zbot sessions watch <unknown-id>` cannot
   tell a missing session from a quiet one and says so after 2 s.
3. **The warden is an identifier convention** — clients test
   `id === "ward-" + name` (`entities/session/session.svelte.ts:95`;
   minted at `store/sessions.go:31`); `Session` has no role field.
4. **The sessions cursor is called "opaque"** (`openapi.yaml:1253–1254`)
   but the server requires a decimal offset (`engine_handlers.go:146–153`)
   and the web client constructs `page*100` (`session.svelte.ts:179`)
   instead of passing the server's `next_cursor` through.

## What Changes

- **`contracts/openapi.yaml` (CONTRACT_CHANGE=1):** `sendChatMessage`'s
  502 → a new standalone `ChatExchangeFailure` schema and response (the
  exchange with `error` REQUIRED — not `allOf`, which both generators
  render with `error` optional; `responses/ProviderFailure` stays for the
  three other operations); `Session` and `SessionSummary` gain a required `is_warden`
  boolean; the sessions `cursor` is documented as "the `next_cursor` of a
  previous truncated response — pass it through, never construct it"
  (the server still reads a decimal offset; clients no longer care); the
  events endpoint's 404 is honored by the handler. Regenerated: the Go
  server types, the Go client, the TS schema.
- **Handlers:** `StreamSessionEvents` answers `404 not_found` before
  opening the stream (`s.db.Session`); the three `apigen.Session{}` sites
  and the list's summary mapping set `is_warden` from the store's own
  convention (`store.IsWardenID`, beside the mint).
- **Clients:** the TS entity pages with `res.nextCursor` and reads
  `s.is_warden` in both places that tested the id — the entity's
  grouping and `Chat.svelte`'s "the warden always lives here" (two
  derivations gone); `zbot sessions watch <unknown>`
  fails fast with the typed 404 (the idle hint stays for quiet sessions).
- **The manifest:** four gaps closed (removed), four scenarios added
  (`events.unknown-session` [cli], `session.warden-marker` [cli, web],
  `sessions.cursor` [cli], and `chat.send.provider-failure` flips to
  assert the TYPED decode), its chat endpoint path corrected
  (`POST /api/chat/messages`).
- **Out of scope** (their own changes): the daemon-side gaps
  (`daemon.home-flag`, `daemon.extension-discovery`,
  `daemon.shutdown` — the last needs a security call: an admin endpoint on
  loopback) and the web replay gaps (`events.replay-marker`,
  `events.seam-dedupe`, `analysis.precedence`, `transcript.tail`,
  `provider.mutation-codes`), which live in the web client's intricate
  replay logic and deserve the web client's author in the loop.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `api-contract`: "Chat send endpoint" (the 502 shape), plus three added
  requirements — the events endpoint refuses an unknown session; session
  representations carry the warden marker; the sessions cursor is opaque
  to clients.

## Impact

`contracts/openapi.yaml` + `task codegen` (both Go bindings, the TS
schema); `backend/internal/server` (two handlers + the session view
mapping), `backend/internal/store` (one method); the TS entity
(`session.svelte.ts`: the cursor loop, `isWarden`); `cmd/zbot` (the
watch doc/hint wording); the manifest + the conformance suite
(`internal/apiconformance`: three scenarios + the flipped chat one) +
Playwright tags; docs (`cli.md`, `backend/AGENTS.md`'s second-client
examples, `product-context.md` if it names the convention). Final gate:
`CONTRACT_CHANGE=1 task verify` with the dev stack stopped; the zbot-reviewer.
