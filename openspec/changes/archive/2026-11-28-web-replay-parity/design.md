# Design

> Planning artifact. Decisions D-W1–D-W4 are RECOMMENDED and TAKEN as
> recommended (operator, 2026-11-29: "go finish the queues").

## Context (measured — file:line)

The events handler subscribes before the replay (`events_handlers.go:
39–41`), pages the store by rowid (`store/events.go:41–55`), then tails
the bus with a 20 s heartbeat (`:64–77`). `writeSSE` writes `event:
<kind>\ndata: <json>`. The web client: `push()` dedupes by id, tags
`replayed`, buffers the replay, and ends it on a quiet timer bounded by
`REPLAY_MAX_MS` (`timeline.svelte.ts:78–97`). The messages page:
`chat.SyncIn` → `store.Replay(session, afterSeq, limit)` + `LatestSeq`
(`chat/seams.go:107–128`); `next` = the highest seq; `truncated` =
`latest > next`. The provider mutation codes: five strings in
`providers_handlers.go:160–172`; the TS union `MutationFailure.code`
(`client.ts:19–31`). The engine adapter persists THEN publishes (five
`AppendEvent` sites) — the rowid is not on the bus frame.

## Decisions — taken as recommended

- **D-W1 The control frame.** `event: replay_done`, data `{"type":
  "replay_done","last_event_id":"<id>","count":N}` — a `ReplayDone` schema
  in the contract, documented on the events endpoint; written after the
  replay loop, before the tail. Not a TimelineEvent (no `kind`); the
  contract's TimelineEvent schema is untouched. The web client registers
  `es.addEventListener('replay_done', …)` → `endReplay()` at once; the
  quiet timer stays as the fallback for an older daemon (bounded by
  REPLAY_MAX_MS). The seam obligation is written into the contract: the
  subscription precedes the replay, so a frame persisted during it can
  arrive twice — clients drop repeats by id.
- **D-W2 `zbot sessions watch`.** A bounded recent-ids set (the
  `RecentIds` idea, 4096 ids) drops repeats; one `-- replay done (N
  events) --` line to stderr marks the boundary.
- **D-W3 `before_seq`.** `store.Tail(session, beforeSeq, limit)` — the
  `limit` rows with the greatest `seq < beforeSeq` (`0` = no lower
  bound), returned ascending; `chat.TailIn` mirrors `SyncIn`:
  `next_cursor` = the lowest seq in the page, `truncated` = rows exist
  below it. `after_seq` and `before_seq` are mutually exclusive (400).
  The CLI's `show` issues one `before_seq=0&limit=100` request for the
  tail and prints `… N earlier messages` when truncated.
- **D-W4 The typed codes.** `ProviderMutationErrorCode` (enum, the five +
  `invalid_request`); `ProviderMutationFailure` = `Error` with `code:
  $ref` the enum; the create/update/delete endpoints' 400/409 reference a
  response component using it. The TS union becomes `components["schemas"]
  ["ProviderMutationErrorCode"] | "daemon"` — `"daemon"` stays the
  transport label (cli-foundation G1 F).

## Risks / Trade-offs

0. **[The control frame after a mid-replay store error]** → the replay
   loop stops on a page error and the frame is still written; its `count`
   reflects what was sent, never the store's total — the client ends the
   replay on what it got (the durable stream stays the truth; a reconnect
   replays again).
1. **[A control frame where a client expects only TimelineEvents]** → the
   web client's per-kind listeners never see it (it has its own event
   name); the CLI's decoder passes it as a frame with `Event ==
   "replay_done"` (handled before printing). A client that parses every
   `data:` as a TimelineEvent must ignore unknown events — stated.
2. **[The seam obligation is a client duty]** → stated in the contract
   and the manifest; the server-side alternative (filtering live frames
   by id) is unsafe: ids are not persist-ordered.
3. **[`before_seq=0` as "from the end"]** → seq starts at 1, so 0 is never
   a real boundary; documented.
4. **[The analysis-precedence deferral]** → recorded in the manifest gap
   (status: deferred; the reason); the TUI re-implements the documented
   D-P5 comparison if it shows the live chip.

## Migration Plan

Contract-first; additive everywhere (new event name, new optional param,
a tighter type). Rollback = revert.
