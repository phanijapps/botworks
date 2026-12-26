## 1. Store, seam, and events

- [x] 1.1 Define `domain.SessionState` with request and result types; inject it into the engine and tools so nothing outside `store` touches `*sql.DB` for these operations. Add `posts`, `follows`, and shared pin/close tables with `SchemaVersion` 2, idempotent creation on fresh and existing databases, indexes, and the session-delete cascade plus export removal. Test fresh create, upgrade from v1 with preserved rows, repeated reopen, and `user_version`.
- [x] 1.2 Implement `Post` (own feed only), `Repost` (sole shared writer; author or orchestrator, never a follower), `GrantFollow` (owner from trusted runtime context; recipient must exist in the session), `Pin`, and `Close` (orchestrator only). Refuse unverifiable excerpts, foreign owners, and cross-feed writes with no event. Inject event-insert failure after the shared insert and assert rollback, no notification, unchanged source.
- [x] 1.3 Implement `ReadFeed` with visibility and page in one query, orchestrator follow-all from the execution tree, and response handoff serialized against deletion through the session-admission lease. Test owner, shared, explicit follow, orchestrator, non-transitivity, forged owner, and the delete barrier returning no content.
- [x] 1.4 Emit the five attributed events through the eventbus, persisted before notification. Test ordering and attribution on the session topic.

## 2. Agent surface, contract, and export

- [x] 2.1 Define `contracts/openapi.yaml` additions for the five event kinds and run `CONTRACT_CHANGE=1 task codegen`; verify zero drift and live/replay frame parity.
- [x] 2.2 Register `post`, `repost`, `read_feed`, and `grant_follow` through the tool-provider seam with fixed schemas, gated by inherited allowlists and run through hooks. Emit metadata-only read telemetry through the generic tool path. Exclude feed plumbing from research-evidence checks. Test that a reader cannot grant itself a follow and that `tools: []` denies all four.
- [x] 2.3 ~~Regenerate the read-only export~~ **Removed (review P0):** the ward shell is unsandboxed, so any home path is model-readable. Feeds reach the user through Timeline/SSE events only; an on-disk export is deferred until the shell is filesystem-confined.

## 3. Handoff reconciliation

- [ ] 3.1 (deferred with the handoff change) Own the feed-backed handoff transition: the handoff lists unresolved items and receipts, and promoted findings are read from the shared feed. `structured-delegation-handoff` keeps the envelope and its cap, distinct from `bound-delegation-context`'s preview cap. `retain-session-history-through-compaction` owns bounded context assembly and hydration. Test that a parent receives no child transcript and reads the shared feed instead.

## Review and hardening

- [x] 4.1 Run read-only `zbot-reviewer` over this change and its reconciled neighbors; fix all P0/P1 findings and fix or record remaining P2s. **Done (xhigh, scoped diff):** P0 shell-bypass → on-disk export REMOVED (feeds reach users via Timeline/SSE only); P1 telemetry-before-approval → tool_call frame now published after PostToolUse with model-facing text, audit row keeps raw; P1 feed-read provenance → read_feed results are never saved as the reader's approved projection; bare refs validated; P1 live≠replay → engine publishes the exact committed frame, Pin/Close gained tools so curation streams; P2 cursor → feed-scoped full-sort-key cursor.
- [x] 4.2 Re-run `CONTRACT_CHANGE=1 task verify` after fixes, plus strict OpenSpec validation and `git diff --check`. Plan file splits up front for the 500-LOC gate: store operations split into `store/session_state.go` (schema, migration, read path) and `store/session_state_write.go` (post, repost, follow, curation, transactions); engine tools in `engine/eino/session_state_tools.go`; export in `store/session_state_export.go`; each new file stays under the gate with no grandfathering.
