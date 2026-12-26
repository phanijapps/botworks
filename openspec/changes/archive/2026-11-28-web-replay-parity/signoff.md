# Signoff — web-replay-parity

## 1. What shipped
- **`replay_done`** — the replay boundary on the wire (CONTRACT_CHANGE=1):
  one control frame after the durable replay (`{type, last_event_id,
  count}`, its own SSE event name; the stream schema is `oneOf
  [TimelineEvent, ReplayDone]`); the web client ends its replay on it (the
  quiet timer stays as an older-daemon fallback; the orphan-timer wipe the
  G1 review found is fixed and guarded by a Playwright test whose negative
  run fails); `zbot sessions watch` prints `-- replay done (N events) --`
  once and drops seam repeats by the frame's id (the obligation is stated
  in the contract).
- **The chat service publishes its frames' identity** — a pre-existing
  defect (`id:""` on live chat frames defeated every client's dedupe),
  fixed at the source and pinned by a test whose negative run fails.
- **`before_seq`** on the messages endpoint: the last page in one request
  (`store.Tail`/`HasRowsBelow`, `chat.TailIn`); the cursor pages further
  back; both cursors → a declared 400. `zbot sessions show` fetches the
  tail in one request (the 50-page loop is gone) and teaches the cursor
  when truncated.
- **`ProviderMutationErrorCode`** — a contract enum; the daemon's five
  provider mutation sites write the generated constants
  (`writeMutationFailure`); the web client's union derives from the
  generated type; delete declares its 400/409 typed.
- `analysis.precedence` DEFERRED with its reason; the manifest: 16
  scenarios / 2 gaps (one deferred, one partially closed).

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 2 P0 (caught by the handler test mid-review) / 4 P1 / 6 P2 →
  fixed.
- G2 (DoD): 4 P1 / 5 P2 → fixed. Root cause of the P1s: two edit scripts
  aborted on anchors and an `&&` chain skipped a test file — three
  verifications were claimed that did not exist; all exist now.

## 3. Test evidence
Server: the control frame's wire shape (event line, strict decode, no
kind); `TestSSEFramesAttributed` counts exactly one; the transcript tail's
five cases; chat: published frames carry the persisted identity (negative
run fails); cmd/zbot: the boundary marker once, a seam repeat dropped, a
lone control frame still hints, the tail + the cursor hint; the suite:
`events.opens` (the control frame first, count 0), `transcript.paging`
(the tail, the both-cursors 400); Playwright 179 incl. the boundary test.

## 4. Verification
`CONTRACT_CHANGE=1 task verify` with the dev stack stopped, 2026-11-29
23:31, on the final tree: gates OK; codegen ×2 zero drift; vet/gofmt;
golangci 0; Go suite under `-race`; budget **30.7 s** (after shedding the
2 s a G2 test had added — findings "The budget gate, once more"); the
conformance suite under `-race`; chitta LadybugDB; build; svelte-check 0;
unit 63/63; Playwright 179. Exit 0. Stack restarted.

## 5. Archive + audit
`openspec archive web-replay-parity -y`; `api-contract` MODIFIED ("Timeline
SSE stream", "Chat transcript sync endpoint" — bodies byte-identical, one
scenario each) + ADDED ("Provider mutation failures are typed");
`openspec validate --specs`.

## 6. Accepted limitations
- `analysis.precedence` stays the documented D-P5 comparison (the TUI
  re-implements it if it shows the live chip).
- The seam's repeat-by-id is the clients' obligation (ids are not
  persist-ordered; the server cannot filter safely).
- After a mid-replay store error the control frame's `count` reflects
  what was sent, not the store's total.
