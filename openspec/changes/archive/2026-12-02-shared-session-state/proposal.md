## Why

Research runs fail twice: a subagent's context fills before it can return findings, and the parent cannot see what a child learned without ingesting its transcript. A shared, append-only record of posts lets every agent compact aggressively while keeping findings reachable, and lets peers exchange notes without routing through the parent. Compaction and handoff then become two readers of the same store.

## What Changes

- Add an append-only **post store** in the existing local database. Every agent writes only its own feed. Reading another agent's feed requires a **follow** the owner grants. A `shared` feed is readable by every agent in the session from birth and receives only **reposts** that cite their source post.
- Make the orchestrator a participant with two extra rights: it follows every feed automatically, and it can pin or close posts in `shared`. Neither right allows editing or deleting another agent's posts.
- Emit every post, follow, repost, pin, and close as an attributed timeline event, and add the five event kinds to the SSE contract contract-first. Export feeds read-only under the daemon home, outside every model-accessible path, so the user can read and diff them.
- Define the post-compaction working context for every agent, including an orchestrator handling the whole goal: system prompt and tool definitions verbatim, exact tasks, a bounded shared-feed excerpt, a bounded excerpt of the agent's own feed, its own summary citing post IDs, and the newest complete tool batch.

## Capabilities

### New Capabilities

- `session-state`: Append-only posts, feeds, follows, reposts, pin and close, orchestrator follow-all, and the shared feed.

### Modified Capabilities

- `eventbus`: Post, follow, repost, pin, and close events with execution attribution.
- `config-plane`: A read-only state export under the daemon home, outside every model-accessible path.
- `api-contract`: The five new timeline event kinds in the SSE contract, contract-first.

## Impact

Foundation for `retain-session-history-through-compaction` (summaries cite post IDs; compaction input is the agent's own context) and for shrinking `structured-delegation-handoff` to "reposted plus unresolved." The engine consumes a `domain.SessionState` interface so the SQLite implementation is swappable. Reuses the existing SQLite store, `SaveDelegationHandoff`'s transaction pattern, and `eventbus`. No new daemon, transport, or storage tier.
