# Design

## Context

The ward directory is user-owned data outside the daemon home, while sessions live in SQLite. Ward tools can enter a ward during a run, including from Quick Chat. The two stores cannot share a transaction.

## Goals / Non-Goals

The explicit delete action removes the directory and sessions currently bound to the ward. Historical memory and knowledge graph records are not session rows and remain untouched.

## Decisions

- Require quiescence across all paths that can enter or create a ward, including Quick Chat, scheduled, OpenAI and unbound research runs, before deletion; reject instead of waiting on long-running work. Serialize ward creation, warden creation, and deletion against the same admission boundary. Recheck bindings after admission is closed and evict matching hosts including Quick Chat's separate sticky host.
- Stage the selected real directory by atomic rename to a unique hidden sibling on the same filesystem. Record the operation durably in SQLite before moving it, and sync the parent after rename. Delete the bound session trees and commit the deletion decision in one SQLite transaction. On startup, before vault migration and request admission, restore a staged directory for an uncommitted decision; for a committed decision, complete staged directory removal. Keep journal entries until cleanup succeeds. Report incomplete cleanup explicitly and retry it on startup.
- Resolve paths under the vault root using directory-relative operations that reject traversal and symlink ward roots. Never recursively follow links within a ward.
- Expose the operation in the API contract first. The UI confirmation identifies the ward, files and sessions and uses a native modal with Cancel initially focused. After success refresh both the ward roster and session store, and leave a deleted active session.
- Update the root and scoped constitutions to permit this one explicitly user-authorized vault mutation. Other vault operations retain their existing boundaries.

## Risks / Trade-offs

- Global quiescence may briefly refuse unrelated new runs → keep the critical section bounded and return a retryable conflict.
- A crash between filesystem and SQLite changes → durable journal and startup recovery distinguish rollback from committed cleanup.
- A selected ward can change outside the daemon → use rooted operations, validate identity, and fail closed on unexpected state.
- External programs and detached descendants cannot be excluded by an in-process admission gate → do not claim they are controlled; guard directory identity and report conflicting external changes for manual recovery.

## Migration Plan

Add the journal schema compatibly, run recovery before accepting requests, and retain the journal until filesystem cleanup succeeds. Rollback to software unaware of the journal is unsafe while entries remain; drain and recover pending deletions first.
