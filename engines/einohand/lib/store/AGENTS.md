# store

Karta's local SQLite database at `~/.zbot/data/zbot.db` (WAL mode,
`modernc.org/sqlite`, `foreign_keys = ON`). Core tables:

- `sessions` — conversation sessions (`chat` default + `research` sessions,
  optional title, agent ownership and sticky ward binding).
- `executions` — execution tree (root runs and delegated child runs linked by
  `parent_id`, stamped with daemon lifetime for crash orphan recovery).
- `chat_usage_v1` — aggregate Quick Chat spend and the latest completed response. Update these in the same transactions as completion, failure and clear.
- `messages` — append-only conversation transcript with atomic per-session
  `seq`, execution linkage, tool calls/results, reasoning, and token usage.
  `CompleteSurface` commits a final reply, its read-only card, the publication
  event, normalized local images, and execution completion in one transaction.
  Images are stored under their owning message and deleted with it.
- `chat_attachments`, `chat_attachment_chunks`, and `chat_attachment_submissions`
  store uploaded user files, their scoped submission receipts, and message
  ownership. `AppendAttachmentMessage` binds files to the user row in one
  transaction. Clear and delete invalidate the upload generation and reclaim
  files with the transcript.
- `ExecutionTail` uses the session sequence index to read one execution strictly before its goal. ContinuityWindow reads a 401-row agent or 201-row chat tail, validates marker provenance, and projects bounded older evidence on overflow. ProviderRows checks complete exchanges. The durable transcript stays intact.
- `compactions` — compaction markers scoped to a session/execution.
- `FocusedReads` identifies completed single-file report reads in an authorized
  provider window. A named source can be pinned or an unrelated result
  linked by sequence. The selector never writes or changes stored messages.
- `timeline_events` — durable-first observability rows persisted before bus
  publication.
- `managed_jobs_v1` — session-scoped receipts for supervised shell calls.
  `AdmitJob` reserves a run attempt and tool call once. `AdvanceJob` commits
  each revision with its timeline row. The daemon lifetime sweep interrupts
  uncertain work. Clearing or deleting the session removes its receipts.
- `goal_submissions` stores per-attempt receipts for external clients. The receipt commits with root admission and finalization. Saved reply references belong to the attempt. Startup closes interrupted receipts.
- `app_settings` and `model_catalog` — daemon settings and cached provider
  model lists.

## Legacy compatibility

`legacy_schema.go` and `legacy_migrations.go` retain the DDL and guarded
migrations for retired legacy `eino`-era tables solely so pre-existing user
databases open, migrate, replay, and cascade-delete (`DeleteWardSession`,
`DeleteWard`) cleanly without data loss. All dead `eino`-era Go query/audit
helpers were deleted; new code touches only the core tables above.

## Boundaries

Imports `zbot/zh/domain`, `modernc.org/sqlite`, and stdlib only. Never imports
any engine, another shard, daemon, or product code.

Keyed admission can retain a compact run identity through session deletion. This evidence contains session, submission, and run IDs, plus the outcome captured if the conversation is deleted. The daemon retires it after the caller has durably reconciled its terminal receipt.

- Private Responses replay lives in the conversation message row, with a
  versioned account/model binding. Public message JSON omits the field;
  the provider transport reuses only matched replay.
