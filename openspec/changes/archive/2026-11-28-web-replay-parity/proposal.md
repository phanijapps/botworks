# Proposal

## Why

Five parity gaps remain in `contracts/conformance-scenarios.json`, all in
how a client reads the daemon's streams and pages. Three are the
contract's to close — each removes a derivation every second client (the
TUI is next) would otherwise copy:

1. **Replay vs. live is guessed.** The events stream replays durable
   history then goes live with no boundary on the wire
   (`events_handlers.go:44–69`); the web client ends its replay mode on a
   QUIET TIMER (`shared/sse/timeline.svelte.ts:83–87`) — a slow replay is
   cut mid-history, a long pause is mistaken for the boundary.
2. **The seam can repeat a frame.** The server subscribes BEFORE the
   replay (no gap), so a frame persisted during the replay arrives in
   both; the web client drops repeats by id (`timeline.svelte.ts:89`,
   `recent-ids.ts`); `zbot sessions watch` prints every frame. The
   obligation is nowhere stated.
3. **"The last page" is a loop.** `GET /api/chat/messages` is forward-only
   (`after_seq`); a client wanting the tail pages to the end — the CLI's
   `show` loops up to 50 pages, the web client never shows a tail
   without the full history.
4. **The provider mutation error codes are untyped.** The daemon emits
   `duplicate_name`, `origin_protected`, `provider_limit`,
   `keyring_unavailable`, `invalid_provider` (`providers_handlers.go:
   160–172`) into a free-string `Error.code`; the web client maintains a
   hand-written union (`shared/api/client.ts:19–31`).

The fifth, **analysis precedence** (newest-decision arbitration by
execution identity then nanosecond stamps), is the contract's DOCUMENTED
protocol since ui-preferences D-P5 (`SessionState.intent_analysis_event`
names the snapshot's decision); a monotonic `seq` on live frames would
thread the store rowid through six engine persist sites, two chat sites
and the domain event — a wide change for the lowest-value gap. Deferred,
recorded. One pre-existing defect surfaced and fixed on the way: the chat
service published its live frames WITHOUT their stored identity
(`id:""`), which defeated every client's repeat-by-id dedupe — the seam
obligation assumes ids.

## What Changes

- **`replay_done` — a control frame at the seam** (CONTRACT_CHANGE=1):
  after the durable replay the stream emits `event: replay_done` with
  `{"type":"replay_done","last_event_id":…,"count":N}` — not a
  TimelineEvent, never appended. The web client ends replay mode on it
  (the quiet timer stays as the bound for an older daemon); the contract
  states the seam obligation: frames after `replay_done` may repeat
  replayed frames — clients drop repeats by id. `zbot sessions watch`
  dedupes by id and prints `-- replay done (N events) --` once.
- **`before_seq` on the messages endpoint** (CONTRACT_CHANGE=1): the
  `limit` rows with the highest seq below it, ascending; `0` = from the
  end (the last page); `next_cursor` = the lowest seq returned (page
  further back with it); `truncated` = more below. The CLI's `show`
  fetches the last page in ONE request (the 50-page loop goes).
- **`ProviderMutationErrorCode`** (CONTRACT_CHANGE=1): an enum schema;
  the provider mutation endpoints' 400/409 reference a typed
  `ProviderMutationFailure` (Error with the enum as `code`); the web
  client's union derives from the generated type.
- **The manifest**: four gaps closed; `analysis.precedence` stays with
  the deferral recorded.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `api-contract`: "Timeline SSE stream" (the control frame + the seam
  obligation); "Chat transcript sync endpoint" (`before_seq`, and a
  declared 400); a new requirement "Provider mutation failures are typed"
  (the create/edit/delete endpoints' 400/409/503).

## Impact

`contracts/openapi.yaml` + codegen; `internal/server` (the events
handler's control frame; the messages handler's `before_seq`;
`internal/chat` + `internal/store` backward page); the generated TS
types; the web client (`timeline.svelte.ts` listens for `replay_done`;
`client.ts`'s union derives from the generated enum); `cmd/zbot` (`watch`
dedupes + the marker line; `show` fetches the tail); the manifest; docs.
Final gate: `CONTRACT_CHANGE=1 task verify` (stack stopped); the
zbot-reviewer.
