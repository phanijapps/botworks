---
id: docs.reference.db-schema
title: Database schema
type: reference
area: reference
status: active
summary: The SQLite schema inventory, generated from a fresh store.
tags: [reference]
updated: 2026-12-23
---
# Database schema

This is a generated inventory of the SQLite tables and columns installed by Karta’s current store bootstrap.

Sources: [`store.Open`](../../engines/einohand/lib/store/store.go),
[compatibility DDL](../../engines/einohand/lib/store/legacy_schema.go) and the
[store migrations](../../engines/einohand/lib/store/legacy_migrations.go).
The inventory describes a fresh database after bootstrap and guarded migrations,
not the exact storage order of an upgraded database. It excludes SQLite’s own
internal tables; the source DDL defines types, constraints, indexes and triggers.
This is not the public API contract.

<!-- BEGIN GENERATED SQLITE INVENTORY -->

Schema version: 29.

| Table | Columns in storage order |
| --- | --- |
| `app_settings` | `key`, `value` |
| `child_feed_audits` | `execution_id`, `session_id`, `parent_id`, `agent`, `version` |
| `child_feed_occurrences` | `message_id`, `execution_id`, `session_id`, `page_rowid`, `page_bytes`, `page_digest` |
| `compactions` | `id`, `session_id`, `execution_id`, `base_seq`, `summary_message_id`, `tokens_before`, `tokens_after`, `created_at` |
| `control_root_history_v1` | `message_id`, `session_id`, `execution_id`, `agent`, `source_named`, `attempt_id`, `class`, `args_digest`, `view_rowid`, `view_bytes`, `view_digest` |
| `control_root_refusals_v1` | `message_id`, `session_id`, `execution_id`, `agent`, `attempt_id`, `tool`, `args_digest`, `view_rowid` |
| `delegation_evidence_manifests_v1` | `message_id`, `manifest`, `digest` |
| `delegation_evidence_presence_v1` | `message_id`, `digest` |
| `delegation_exact_compact_guard_v1` | `message_id`, `digest` |
| `delegation_exact_lifecycle_v1` | `message_id`, `start_id`, `start_rowid`, `start_digest`, `completion_id`, `completion_rowid`, `completion_digest` |
| `delegation_exact_presence_v1` | `message_id`, `session_id`, `parent_execution_id`, `child_execution_id`, `call_id` |
| `delegation_exact_views_v1` | `message_id`, `session_id`, `parent_execution_id`, `child_execution_id`, `view`, `digest` |
| `delegation_full_selection_counts_v1` | `session_id`, `count` |
| `delegation_full_selection_markers_v1` | `message_id`, `session_id`, `parent_id`, `manifest_digest` |
| `delegation_full_selections_v1` | `message_id`, `session_id`, `parent_id`, `manifest_digest` |
| `delegation_result_views` | `message_id`, `view`, `readable` |
| `delegation_round_manifest_v1` | `message_id`, `digest` |
| `delegation_round_selection_v1` | `message_id`, `session_id`, `parent_id`, `manifest_digest` |
| `delegation_tool_identity_v1` | `message_id`, `tool_name` |
| `executions` | `id`, `session_id`, `parent_id`, `agent`, `task`, `status`, `delegation`, `error`, `tokens_in`, `tokens_out`, `created_at`, `finished_at`, `daemon_id` |
| `feed_history_views` | `message_id`, `session_id`, `execution_id`, `feed`, `view` |
| `follows` | `session_id`, `follower_execution_id`, `feed`, `granted_by`, `created_at` |
| `goal_attempt_locality` | `attempt_id`, `restricted` |
| `goal_attempt_providers` | `attempt_id`, `fingerprint`, `local` |
| `goal_attempt_verdicts_v1` | `attempt_id`, `event_id`, `committed_at` |
| `goal_attempts` | `id`, `session_id`, `execution_id`, `goal_message_id`, `start_seq`, `end_seq`, `provider`, `model`, `status`, `created_at`, `finished_at` |
| `guarded_child_control_audits_v1` | `execution_id`, `session_id`, `root_execution_id`, `parent_id`, `agent`, `attempt_id` |
| `guarded_child_control_history_v1` | `message_id`, `session_id`, `root_execution_id`, `execution_id`, `agent`, `attempt_id`, `class`, `args_digest`, `view_rowid`, `view_bytes`, `view_digest` |
| `guarded_child_feed_audits` | `execution_id`, `session_id`, `parent_id`, `agent`, `version` |
| `guarded_child_feed_occurrences` | `message_id`, `execution_id`, `session_id`, `page_rowid`, `page_bytes`, `page_digest` |
| `guarded_child_mcp_audits_v1` | `execution_id`, `session_id`, `root_execution_id`, `parent_id`, `agent`, `attempt_id` |
| `guarded_child_mcp_history_v1` | `message_id`, `session_id`, `root_execution_id`, `execution_id`, `agent`, `attempt_id`, `server`, `tool`, `external_name`, `generation`, `view_rowid`, `view_bytes`, `view_digest` |
| `guarded_child_native_audits_v1` | `execution_id`, `session_id`, `root_execution_id`, `parent_id`, `agent`, `attempt_id` |
| `guarded_child_native_fetch_v1` | `message_id`, `session_id`, `root_execution_id`, `execution_id`, `agent`, `attempt_id`, `args_digest`, `fetched_at`, `reusable`, `view_rowid`, `view_bytes`, `view_digest` |
| `guarded_toolfree_children_v1` | `execution_id`, `session_id`, `parent_id`, `agent`, `kind` |
| `mcp_refusals_v1` | `message_id`, `session_id`, `root_execution_id`, `execution_id`, `agent`, `attempt_id`, `tool`, `args_digest` |
| `mcp_root_history_v2` | `message_id`, `session_id`, `execution_id`, `agent`, `attempt_id`, `server`, `tool`, `external_name`, `generation`, `view_rowid`, `view_bytes`, `view_digest` |
| `mcp_root_history_v3` | `message_id`, `session_id`, `execution_id`, `agent`, `source_named`, `attempt_id`, `server`, `tool`, `external_name`, `generation`, `view_rowid`, `view_bytes`, `view_digest` |
| `messages` | `id`, `session_id`, `execution_id`, `seq`, `role`, `content`, `reasoning`, `tool_calls`, `tool_call_id`, `tool_name`, `provider`, `model`, `prompt_tokens`, `completion_tokens`, `created_at`, `agent` |
| `model_catalog` | `provider`, `model_ids`, `refreshed_at` |
| `native_fetch_history_v1` | `message_id`, `session_id`, `execution_id`, `agent`, `source_named`, `attempt_id`, `args_digest`, `fetched_at`, `reusable`, `view_rowid`, `view_bytes`, `view_digest` |
| `native_fetch_refusals_v1` | `message_id`, `session_id`, `root_execution_id`, `execution_id`, `agent`, `attempt_id` |
| `native_fetch_ward_v1` | `message_id`, `session_id`, `ward`, `token`, `policy` |
| `posts` | `id`, `session_id`, `author`, `feed`, `body`, `repost_of`, `pinned`, `closed_by`, `closed_at`, `created_at` |
| `research_intents` | `session_id`, `goal`, `analysis_availability`, `analysis_event_id`, `analysis_execution_id`, `analysis_json` |
| `retired_session_children_v1` | `session_id`, `execution_id` |
| `session_local_policy` | `session_id` |
| `sessions` | `id`, `title`, `type`, `ward`, `created_at` |
| `source_reuse_metadata` | `message_id`, `fetched_at`, `reusable` |
| `steering_outcome_receipts_v1` | `submission_id`, `session_id`, `execution_id`, `event_id`, `event_rowid`, `status`, `payload_digest` |
| `steering_receipt_counters_v1` | `session_id`, `count` |
| `steering_receipts_v1` | `submission_id`, `session_id`, `execution_id`, `ordinal`, `anchor_seq`, `anchor_id`, `attempt_id`, `event_rowid`, `payload_digest` |
| `synthesis_attempts` | `execution_id`, `source_attempt_id` |
| `timeline_events` | `id`, `session_id`, `execution_id`, `parent_id`, `kind`, `payload`, `created_at` |
| `tool_intent_attempts_v1` | `attempt_id`, `session_id`, `root_id`, `start_seq`, `intent_count`, `count_valid` |
| `tool_intent_bindings_v1` | `message_id`, `attempt_id`, `session_id`, `execution_id`, `seq` |
| `tool_intent_children_v1` | `execution_id`, `session_id`, `root_execution_id`, `parent_id`, `agent`, `attempt_id` |
| `tool_intent_receipts_v1` | `message_id`, `attempt_id`, `session_id`, `execution_id`, `seq`, `agent`, `calls` |
| `ward_deletions` | `ward`, `vault_root`, `staged`, `committed` |
| `ward_read_history_v1` | `message_id`, `session_id`, `root_id`, `execution_id`, `agent`, `source_named`, `attempt_id`, `args_digest`, `view_rowid`, `view_bytes`, `view_digest`, `ward`, `ward_token`, `ward_policy`, `outcome` |

<!-- END GENERATED SQLITE INVENTORY -->

## What the tables are for

| Table family | Purpose |
| --- | --- |
| `sessions`, `executions`, `messages`, `compactions`, `timeline_events` | Conversations, parent/child work, sequenced turns, history-window markers, replayable Timeline events. |
| `app_settings`, `model_catalog` | Stored app key/value settings and the daemon’s saved provider-model catalog. |
| `ward_deletions`, `session_local_policy`, `research_intents` | Durable ward-deletion state, session locality settings and stored research-intent records. A table may support old records even when its originating workflow was retired. |
| `steering_receipts_v1`, `steering_outcome_receipts_v1`, `steering_receipt_counters_v1` | Steering receipts, outcomes and receipt sequence counters. |
| `delegation_*`, `source_reuse_metadata` | Compatibility records for older delegation views, lifecycle and evidence digests, selections and source reuse. |
| `goal_attempt*`, `synthesis_attempts` | Compatibility records for attempts, models/provider provenance, locality, verdicts and synthesis links. |
| `posts`, `follows`, `feed_history_views`, `*child_feed_*` | Compatibility records for feeds, subscriptions and audited feed reads. |
| `mcp_*`, `guarded_child_mcp_*`, `native_fetch_*`, `guarded_child_native_*`, `ward_read_history_v1` | Compatibility records for tool-source provenance, identities, ward bindings, audit views and refusals. |
| `control_*`, `guarded_child_control_*`, `tool_intent_*`, `retired_session_children_v1`, `guarded_toolfree_children_v1` | Compatibility records for control operations, tool-intent receipts and bindings, and guarded or retired child executions. |

## Alaya is not SQLite

Alaya keeps memory and the knowledge graph together in one LadybugDB under
`~/.zbot/data/alaya/`. The [graph schema](../../shards/memory/alaya/internal/ladybug/schema.cypher)
defines `Memory` and `Entity` nodes, `Mentions` links between them, `Relates`
between entities, and supporting contribution and ontology data.

## Regenerate the SQLite inventory

From the repo root, run the following with Go and `sqlite3`. Replace only the
section between the inventory markers with its output; the purpose notes above
are curated. The command opens only a temporary database, never your Karta home.

```bash
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
cat > "$scratch/schema.go" <<'GO'
package main

import (
    "os"
    "zbot/engine/einohand/lib/store"
)

func main() {
    db, err := store.Open(os.Args[1])
    if err != nil { panic(err) }
    if err := db.Close(); err != nil { panic(err) }
}
GO
(cd engines/einohand && GOWORK=off go run "$scratch/schema.go" "$scratch/db.sqlite") || exit
sqlite3 -batch -noheader "$scratch/db.sqlite" <<'SQL'
SELECT 'Schema version: ' || user_version || '.' FROM pragma_user_version;
SELECT '';
SELECT '| Table | Columns in storage order |';
SELECT '| --- | --- |';
SELECT '| `' || s.name || '` | ' || (
    SELECT group_concat('`' || name || '`', ', ')
    FROM (SELECT name FROM pragma_table_xinfo(s.name) ORDER BY cid)
) || ' |'
FROM sqlite_schema AS s
WHERE s.type = 'table' AND s.name NOT GLOB 'sqlite_*'
ORDER BY s.name;
SQL
```

To find the source definitions and changes, including DDL outside `store.go`:

```bash
git grep -niE 'CREATE[[:space:]]+TABLE|ALTER[[:space:]]+TABLE' -- \
  'engines/einohand/lib/store/*.go' ':!*_test.go'
```
