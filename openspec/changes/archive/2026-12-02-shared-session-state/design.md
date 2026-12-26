## Context

The local SQLite store already holds sessions, executions, messages, compactions, and timeline events, and `SaveDelegationHandoff` already commits a view and its completion event in one transaction. Tool hooks record raw output before `PostToolUse`, so raw rows cannot prove what was approved. Research agents today return a bounded handoff and keep the child transcript private; there is no shared record a peer or the orchestrator can read without ingesting a transcript.

## Goals / Non-Goals

**Goals:** One append-only post store that serves as every agent's scratch pad, the session's shared record, and the substrate compaction summaries cite. Peer exchange by grant. Orchestrator reconciliation by automatic follow plus curation of the shared feed. Everything observable.

**Non-Goals:** Editing or deleting another agent's posts, transitive or cross-session follows, a second storage tier, raw or denied tool bytes in feeds, semantic search over posts, or any change to how an individual agent's context window is reclaimed.

## Decisions

0. **Engine seam.** `domain.SessionState` is a stdlib-only interface with request and result types for posts, reads, grants, and curation; the engine, tools, and eventbus consume it and never `*store.Store` for these operations. The SQLite implementation lives in `store` and keeps transaction and event publication behind the seam. Swapping engines is a new package satisfying the interface; the cross-table delete cascade is a property of the SQLite implementation, documented as such, not of the interface.

1. **Tables.** `posts(id, session_id, execution_id, body, refs JSON, created_at)` where a post's feed is its author's execution ID or `shared`; `follows(session_id, follower_execution_id, feed, granted_by, created_at)`; `shared_pins(session_id, post_id, execution_id, closed_by, closed_at)`. `body` is structured JSON: claim, reference IDs, excerpts. `refs` is the ordered list of cited post IDs and approved result references. `SchemaVersion` bumps from 1 to 2; bootstrap creates tables and indexes idempotently on fresh and existing databases and sets `user_version`. Indexes on `(session_id, execution_id, created_at)`, `(session_id, 'shared', created_at)`, and `(session_id, follower_execution_id)`. Rows are removed by the existing session-delete transaction.

2. **Write path.** `Post(ctx, exec, body, refs)` writes **only** to the authenticated execution's own feed; there is no feed argument. `Repost(ctx, exec, sourcePostID, note)` is the sole writer to `shared`: it requires the caller to be the source post's author or the orchestrator (never a mere follower), inserts a shared post citing the source, and emits `post_reposted` in the same transaction, reusing the handoff commit pattern. An event-insert failure after the shared insert rolls back the post and emits nothing.

2a. **Body shape and what validation can promise.** A post body is structured: a short claim, approved reference IDs, and optional bounded excerpts. Each excerpt is verified to be a substring of the approved view it cites; an unverifiable excerpt is refused. Free text carries **no** denied-byte guarantee: a scan cannot prove arbitrary prose was not copied from denied output, and this change does not claim it can. The guarantee is that references resolve only to approved views and excerpts are provenance-checked.

3. **Read path.** `ReadFeed(ctx, exec, feed, before, limit)` returns a bounded page newest-first when the caller follows the feed, owns it, is the orchestrator, or the feed is `shared`. The orchestrator check is a session-wide capability derived from the execution tree, not a row in `follows`. Visibility and page resolve in one query. Response handoff is serialized against session deletion through the existing session-admission lease: a page is not delivered after the delete commits.

3a. **Telemetry.** Feed and history reads emit attributed, metadata-only events (`feed`, `page`, `bytes`, `allowed`) through the generic tool path; page bodies never enter live or replayed events.

4. **Follows.** `GrantFollow(ctx, ownerExec, followerExec)` inserts a row and emits `follow_granted`. Actor, session, and orchestrator authority are derived from **trusted runtime context**, never from tool arguments; a caller-supplied owner ID confers nothing. The owner must own the feed; the recipient must be an existing execution in the same session. No revoke in this change; the session's lifetime is the grant's lifetime.

5. **Curation.** `Pin` and `Close` touch only shared posts, only by the orchestrator, and only through events; the post body and author are untouched. `Close` records the superseding post ID when one exists.

6. **Model-facing surface.** Three tools with fixed schemas: `post(claim, refs[], excerpts[])`, `repost(post_id, note)`, and `read_feed(feed, before, limit)` returning a bounded page with a next cursor. Follow grants are issued by the feed owner through `grant_follow(recipient_execution_id)`; the owner is always the authenticated caller. All four go through the normal tool-provider seam and hooks. The reader can never grant itself a follow because it cannot name the owner.

7. **Export, off the model's paths.** Exports live under `~/.zbot/state/<session-id>/`, **not** under the ward, because ward file tools and shell can read anything in the ward and read-only is not private. Regeneration is debounced. The constitution's vault rule is unchanged: the daemon still only reads and lints the ward. Export is a convenience view and is never read back.

8. **Compaction contract, owned elsewhere.** `retain-session-history-through-compaction` defines each agent's post-compaction context as system prompt and tools verbatim, exact tasks, a bounded shared excerpt, a bounded own-feed excerpt, its own summary citing post IDs, and the newest complete tool batch. Both excerpts are bounded newest-first with pins first; neither is retained whole. This change guarantees only that cited post IDs are stable and readable by the citing agent. Summaries never absorb a followed peer's posts as the summarizer's own input, and feed-read projections are filtered by provenance so peer bodies do not re-enter through read history.

## Risks / Trade-offs

- The repost is the one operation that changes two feeds; the single transaction is the mitigation and the test target.
- Model-authored posts can still be wrong. Citations preserve attribution and disagreement; they do not verify claims. The shared feed is a record of what agents said, not what is true.
- Feeds grow without bound within a session. Bounded pages and pins keep reads cheap; whether a feed itself needs summarization is deferred until a real session shows the need.
- Export regeneration on every change is cheap at research scale but should be debounced if events exceed a few per second.
