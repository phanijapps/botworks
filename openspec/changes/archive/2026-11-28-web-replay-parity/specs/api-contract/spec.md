# api-contract

## MODIFIED Requirements

### Requirement: Timeline SSE stream

The session events endpoint SHALL stream that session's timeline events as SSE: replay of durable events first, then live events as they occur, ordered and gap-free, until the client disconnects. Events SHALL use the contract's TimelineEvent schema, and every frame — replayed or live — SHALL carry the acting `agent` and its `execution_id`.

#### Scenario: Subscribe to a session timeline
- **WHEN** a client opens the session events endpoint
- **THEN** it first receives the session's durable history, then live events as the run progresses

#### Scenario: Event payload mirrors the domain
- **WHEN** the stream event schema is compared with the domain TimelineEvent kinds
- **THEN** every domain kind (agent step, delegation, tool call, hook decision, CompactionTriggered, delegation started/completed) is representable in the contract schema

#### Scenario: Frames are attributed
- **WHEN** a child's tool call is streamed and later replayed
- **THEN** both frames carry the child's agent name and execution id

#### Scenario: The replay boundary is on the wire
- **WHEN** a client opens the session events endpoint for a session with durable events
- **THEN** after the last replayed event it receives one `replay_done` control frame (`event: replay_done`, data `{type, last_event_id, count}` — not a TimelineEvent) whose `count` and `last_event_id` match the replay, and live frames follow it
- **AND** because the live subscription precedes the replay, a frame persisted during it can arrive twice — clients drop repeats by id (the stated obligation)


### Requirement: Chat transcript sync endpoint

The contract SHALL define `GET /api/chat/messages` returning transcript rows ordered by `seq` with bounded pages, a `next_cursor` that is the LAST DELIVERED sequence (a page cursor, never the database tail), and `truncated` indicating whether more replay rows remain. Clients page until `truncated` is false. Rows SHALL carry the acting `agent` ("root" or the sub-agent's name) and their `execution_id` when known.

#### Scenario: Full replay pages to the end
- **WHEN** the endpoint is called with no cursor on a multi-page transcript
- **THEN** paging with each returned `next_cursor` yields every row exactly once, in order

#### Scenario: Incremental sync
- **WHEN** the endpoint is called with the last delivered cursor
- **THEN** it returns only newer rows and the new page cursor

#### Scenario: Rows name their author
- **WHEN** a delegated child's report row is synced
- **THEN** it carries the child's agent name and execution id; the root's rows carry "root"
#### Scenario: The last page in one request
- **WHEN** the endpoint is called with `before_seq=0` and a limit on a transcript longer than the limit
- **THEN** it returns the final rows in ascending order, `next_cursor` equal to the lowest returned `seq`, and `truncated` true; calling again with that cursor as `before_seq` returns the rows before them
- **AND** `before_seq` together with `after_seq` is a typed 400


## ADDED Requirements

### Requirement: Provider mutation failures are typed
The provider create, edit and delete endpoints' 400/409/503 bodies SHALL carry a `code` from the contract's `ProviderMutationErrorCode` enum, so every generated client types the failure; no client maintains its own list.

#### Scenario: A duplicate is typed
- **WHEN** a provider is created with an existing name
- **THEN** the 409 body's `code` is `duplicate_name`, and a client generated from the contract types it as one of the enum's members
