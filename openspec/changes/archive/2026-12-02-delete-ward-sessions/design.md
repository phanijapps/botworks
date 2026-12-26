## Context

`DELETE /api/chat/messages` is intentionally transcript-only. Its semantics stay unchanged for existing clients and protected sessions. The shell can distinguish a ward-bound research session from a warden using the session contract.

## Decisions

- Add `DELETE /api/sessions/{sessionId}` for ordinary research sessions. Protect Quick Chat and wardens in the daemon, not just the UI. (Correction 2026-12-01: unbound sessions were protected too, on the premise that the only unbound session was the one persistent shell; New Research now creates a fresh unbound shell per click, so that premise is gone and every abandoned shell became undeletable. An unbound research session is an ordinary session.) Research sends, both named and unnamed API goals, and scheduled runs share a session lease with deletion; refuse a busy session rather than canceling it. Allocate unnamed IDs before starting the engine. SSE routes acquire and revalidate before sending headers, and the admitted send reuses that lease; it cannot reopen a deleted session.
- Use a SQLite transaction: check eligibility, remove compaction markers before messages, remove Timeline events, remove the execution tree, then remove the session. Child-result views cascade with their raw rows. Failures roll back; other sessions, ward files, and the memory graph are outside this transaction.
- Capture the target in a confirmation showing the session title and deletion consequences. After success, evict the local session and cached transcript, ignore roster and transcript responses started before deletion, and select Quick Chat only if the target is still active. On refusal leave it intact and explain what to do.
