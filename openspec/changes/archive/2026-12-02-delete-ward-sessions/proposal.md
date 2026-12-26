## Why

Clearing a ward conversation leaves its session and execution tree behind. Users need an explicit way to delete an ordinary ward research session and its execution history together.

## What Changes

- Add a delete operation for idle ward-bound research sessions, removing the session, transcript, Timeline, compaction markers, and execution tree atomically.
- Keep ward files, Alaya data, other sessions, Quick Chat, and the persistent warden untouched. Clear Conversation retains its existing API behavior.
- Show Delete session instead of Clear conversation on eligible sessions, with a scoped confirmation and a safe fallback after success.

## Capabilities

### Modified Capabilities

- `chat-modes`: Deletable ward research sessions and protected persistent sessions.
- `api-contract`: Session deletion endpoint and busy conflict handling.

## Impact

OpenAPI 0.7.0, generated server/client, local SQLite store, session/run admission, desktop/web shell. No filesystem deletion or Alaya change.
