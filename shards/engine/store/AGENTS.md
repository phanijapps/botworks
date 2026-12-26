# store

Schema creation runs in one transaction. Guarded legacy migrations run
afterward and are idempotent; `user_version` advances only after all of them
succeed. A failed migration can leave earlier migrations applied and is
retried on the next open.

New goal attempts also create a tool-intent audit marker. Goal-run tool-call
batches use `AppendToolIntent` to bind the issuing attempt, message, receipt
and separate binding atomically before the tool runs. Bounded snapshots reject
unbound or changed retained intents and detect late child activity. An atomic
per-attempt counter also detects deletion of all occurrence records while the
counter remains intact; older attempts without counter coverage are unproven.
This is not a complete dependency proof: unbound late writes on reused root
executions and coordinated changes to the counter and records remain ambiguous.
The audit does not authorize replay of source content.
Child attempt identity has its own marker; it does not assert MCP, native,
or control-source coverage. A dispatcher may mint the source-audit markers
only when it actually enforces those source protocols.
Optional handoff candidates pin a bounded digest-only checkpoint of tool
intents. The admission lease can recheck that prefix while allowing later
valid intents. The checkpoint and source views are separate snapshots and do
not prove that every source or recipient is included.
For a candidate with a checkpoint, the admission lease also pairs recorded
calls to supported source occurrences and rejects unpaired results. This
necessary check currently declines prior attempts, unknown tools and nested
handoffs; it is not full transitive authorization.

Native root fetches record their dispatch arguments' digest, named-agent bit,
attempt and exact approved-view identity in `native_fetch_history_v1` in the
same transaction as source reuse metadata. The save binds arguments to the
persisted tool call. Bounded receipt snapshots and an opt-in source lease
recheck the projection, call and saved policy metadata, and detect missing
prior root receipts. Newly guarded children also record a native-audit marker
and exact fetch receipts atomically; bounded snapshots reconstruct their source
ancestry and detect unmarked children and unrecorded fetches; the opt-in
source lease rechecks both child receipts and prior-child coverage. The engine
uses these checks for live and historical native fetches. Authorized, reusable
historical context is retained and labelled unverified; fresh-evidence and
synthesis checks still require freshness. Denied fetches need a host-issued
fixed refusal receipt before they can be excluded safely. Source saves stage
the view, metadata and ward binding in one transaction, committing only after
the ward guard succeeds; the session's current ward is checked again at bind.

Root builtin control occurrences use `control_root_history_v1`: the host
binds the concrete builtin class, original attempt and exact persisted call to
its post-hook view in one transaction. Bounded snapshots and the shared source
lease recheck receipts and prior-root coverage; clear removes the tombstones.
The receipt does not authorize data echoed from other sources: their own
transitive checks, child control provenance and unknown generic tools remain
separate requirements.
Root builtin hook denials use a separate fixed-refusal receipt, saved with an
unreadable projection and the exact attempt and call. Snapshots and the source
lease recheck that proof; clear deletes it. Failed non-hook calls remain
unproven and are not inferred from missing receipts.
New audited children also carry a separate control audit marker. Child builtin
receipts bind the call and approved view to their root attempt and guarded
ancestor chain; bounded snapshots and the source lease recheck receipts and
prior child coverage. Older unmarked children and missing child results stop
continuation. Child pre/post-hook denials use a fixed, unreadable refusal
under the same guarded ancestry and exact-call checks.

Karta's local SQLite database at `~/.zbot/data/zbot.db` (WAL mode,
modernc.org/sqlite — pure Go, no cgo). Five append-only tables: sessions
(the session model: one `chat`-type default quick chat + many
`research` sessions, each with a type set at creation and a mutable
ward binding), executions (tree: root chat, subagents
later), messages (one row per turn with execution linkage, tool fields,
provenance, request token usage, atomic per-session seq), compactions
(context markers scoped to an execution), and timeline_events (durable
observability, persisted before volatile notification).

- Conversation history is append-only during runs. Explicit clear and ward
  session deletion are exceptions. `DeleteWardSession` removes one ordinary
  ward research session, its compactions, messages, events, and execution
  tree in a transaction; the API caller holds the session's run lease.
- `Append` assigns per-session `seq` atomically inside the INSERT (the
  agentzero trick); `Replay` is cursor-paginated by seq.
- `HistoryWindow` is the compaction-aware, exchange-complete provider
  context view (latest in-scope marker + suffix, front-trimmed at tool
  exchange boundaries, `NeedsCompaction` signal). Display reads use
  `Replay`; only provider-facing context uses `HistoryWindow`.
- `delegation_results.go` stores one post-hook model projection/authorization
  per raw tool-result row. The reference keys the durable row occurrence.
  Approved structured handoffs commit that projection and their completion
  event in one transaction before the receipt can reach the model or stream.
  Ranged reads require the owning execution and session plus the readable
  flag; an older row without a projection never authorizes a ranged read.
  Clearing a conversation cascades from the raw row to its projection.
- `delegation_exact.go` atomically stores the complete post-hook-approved
  write-up separately from the compact Timeline receipt, bound to the saved
  result, child and delegation-start call. This storage alone does not
  authorize replay: source and recipient closure still need revalidation.
  Exact snapshot and lifecycle checks detect changes to the write-up,
  compact receipt or original start/completion events. A compact receipt's
  digest is committed with the exact result; exact records saved before that
  guard existed fail closed rather than establishing a new digest on replay.
  The common source admission lease can recheck those identities and the parent
  chain. A marker tied to the message survives deletion of the exact row,
  allowing that loss to be detected. Records saved before the marker existed
  fail closed if their exact row remains. Absence of all records still is not
  proof that a compact receipt predates this mechanism.
- `SnapshotNativeEvidence` reads complete approved root and child fetch views
  in one bounded snapshot and verifies their saved identities and ancestry.
  It does not authorize model delivery: callers must still recheck the full
  source closure, recipient permissions, and current policy at admission.
- `SnapshotMCPEvidence` similarly recovers approved root and child MCP views
  without rerunning tools. Current live server identity and source/recipient
  policy must be rechecked at admission. The bounded snapshot currently scans
  all MCP receipts in the relevant session, so unrelated corrupt or excessive
  receipts can conservatively block a narrower selection.
- `SnapshotFeedEvidence` recovers complete approved feed pages only after
  checking the original reader, ancestor and recipient visibility and exact
  saved posts in a single snapshot. The same checks run again under the source
  lease before dispatch; the snapshot alone is not permission for later use.
- `ward_read_history_v1` can bind a post-hook ward read to its saved call,
  approved view, attempt, actor and ward identity in a guarded transaction.
  The separate receipt validator rechecks those fields in one read snapshot.
  Exact history can restore bounded receipts and their recorded child chains,
  and the common source lease rechecks supplied receipts and source ancestry.
  Successful live reads now mint these receipts after hook approval. History
  and the source lease detect retained prior `read` results without matching
  receipts, including an empty receipt set. Failed concrete ward reads record
  a fixed non-source result, so those failures can be replayed without a ward
  dependency. Hook-denied reads record a distinct fixed non-source refusal.
  Custom and older reads without proof remain blocked. For recorded historical
  ward sources, the source lease requires every relevant same/later-attempt
  child recipient and rejects newly unmarked children. Complete transitive
  coverage remains necessary. Nested source audits are rechecked
  for every ancestor under the admission lease. `SnapshotWardReadEvidence`
  recovers exact approved views and verifies the ordered source chain in a
  bounded read snapshot; it is not permission to send those views to a model.
- `Tail` / `HasRowsBelow` (`messages_tail.go`) — the transcript's backward
  page (`before_seq`, 0 = the last page; web-replay-parity).
- `EnsureSession` idempotently creates the session row (typed at
  CREATION only — the type is immutable) and root execution.
  `SetSessionWard`/`SetSessionTitle` rebind/rename; `ListSessions`
  orders by recent activity (the sidebar's ordering) and exposes
  type + ward for grouping.
- Imports only stdlib + modernc.org/sqlite; sits below chat and server.

- `SetSessionTitleIfUntitled` (sessions.go) is the auto-titling write:
  a conditional UPDATE that never overwrites a user title.
- Executions: `CreateChildExecution` records a delegated sub-agent run without
  a feed-audit guarantee. `CreateGuardedChildExecution` atomically marks a
  child whose engine audits every feed read; only this marker is trusted for
  continuation. Legacy version-one markers are not trusted.
  `CreateAnalysisExecution` records the intent-analyst's decision row
  (`exec-intent-<nano>`, parented under the root, `agent` = `delegation`
  = the analyst name, `task` = the goal) — the root row is ensured first
  (FK). `FinishExecution` is the one terminal write and rolls request
  token usage in. `ActiveRuns`/`ExecutionResult` read root outcomes.
- `LatestEventOfKind(sid, kinds...)` reads the newest event of any of
  the kinds (the session-state surface's latest TERMINAL analysis).
- Attribution (run-legibility): `messages.agent` (the acting agent;
  guarded migration `migrateMessagesAgent`; "" on legacy rows reads as
  root), `Events` left-joins `executions` so every row carries its
  agent even when the payload predates it, `SetExecutionAgent`,
  `ExecutionUsage`, `SessionExecutions` (bounded — the state surface's
  run cost) in executions.go.
- `model_catalog` (catalog.go): per-provider `[{id, context_window}]`
  JSON + refresh time; rows from before windows existed hold a plain
  string list and still decode (`decodeCatalogModels`).

- `research_intent.go` records the first goal once; old sessions recover the
  first durable root user message but keep unlinked analyst events ambiguous.
  The first completed analysis and its timeline event commit together before
  the daemon publishes the event.
- `feed_history.go` stores post-hook-approved feed pages separately from
  owned excerpt projections. Replay checks the saved snapshot digest, current
  reader visibility, and each post before returning the page.
- `feed_history_admission.go` rechecks exact saved pages and a real reader
  chain under a bounded SQLite write lease while binding a model request;
  the lease is released before inference. Oversized or changed posts fail
  closed and never create an owned excerpt capability. The companion
  `feed_history_ancestry.go` verifies the source execution's recorded parent
  chain and current feed visibility without trusting a supplied root flag.
- `exact_window.go` bounds count and bytes in one database snapshot and
  returns only approved tool projections, never raw denied tool results.
  `exact_children.go` bounds and parses descendant tool intents in the same
  snapshot to flag recorded child feed reads that may affect root output.

- Root MCP history stores an approved projection and its opaque process
  identity and whether the source was an explicitly named agent in one
  transaction. Earlier ambiguous identities are never promoted. The occurrence
  survives individual message
  deletion as a tombstone; a session clear removes both atomically. A bounded
  snapshot and one SQLite admission lease recheck the exact view, original
  agent and attempt before a model request is bound. This is not proof of
  child or generic delegation lineage.

- New MCP-guarded child executions bind their root attempt and parent before
  dispatch. Approved child MCP projections and occurrence tombstones commit
  together; live admission checks their exact view, guarded ancestor chain
  and attempt. Bounded snapshots reconstruct those records and assess every
  retained child for MCP or host-issued tool-free coverage. Admission rechecks
  historical recipient chains and coverage under the same SQLite lease.
- A conversation clear retires its child executions atomically; triggers reject
  later child messages and descendants. Retired executions are excluded from
  active reconstruction limits. Clears before this marker existed cannot be
  safely inferred and may need to be repeated.

Synthesis recovery reads the failed attempt, retained root user instructions,
and approved source projections from one bounded SQLite snapshot. It rejects
oversized instructions or projections rather than clipping them. Current
source permission remains the recovery service's separate responsibility.

Steering batches are persisted together in transcript order before model
delivery. A failed batch rolls back instead of recording only some messages.

Synthesis source admission rechecks native fetch receipts and exact source
views under a short SQLite lease; its guarded commit repeats those checks in
the same transaction as the result. Ward and registry guards are supplied by
the daemon and no source lease spans network inference.

Independent review uses the active attempt's guarded native source receipts.
A short lease checks the complete root tool-result set before model binding;
the sufficient verdict rechecks sources and the sole recorded original user
goal in the same transaction. Other user messages make review unavailable.
The store also provides a bounded chronological instruction snapshot for a
root attempt. The original-only review binds that snapshot alongside source
receipts at model admission and verdict commit. It also captures recorded
steering separately, including queued text without a transcript row. The
steering events cannot yet authorize continuation review.

New queued steering commits a separate receipt and per-session counter in the
same transaction as its event. The receipt binds the event digest, insertion
order, preceding message sequence and the submitting run's attempt when it is
known. Startup steering can be unanchored; legacy events have no receipt.
The instruction snapshot checks receipt counters, exact queued events and
anchor identities. It marks unanchored and legacy submissions unproven. New
terminal outcomes also commit an independent receipt with their event; older
outcomes stay unproven. Coordinated deletion of event, receipt and counter
cannot be ruled out by these records alone.
