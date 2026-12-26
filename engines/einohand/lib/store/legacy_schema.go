package store

// Legacy SQLite table definitions retained solely so pre-existing
// ~/.zbot/data/zbot.db databases open, migrate, and cascade-delete cleanly
// without losing user history after eino-era Go helpers were retired.

const delegationResultSQL = `
CREATE TABLE IF NOT EXISTS delegation_result_views (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    view TEXT NOT NULL,
    readable INTEGER NOT NULL CHECK (readable IN (0, 1))
);
CREATE TABLE IF NOT EXISTS source_reuse_metadata (
    message_id TEXT PRIMARY KEY REFERENCES delegation_result_views(message_id) ON DELETE CASCADE,
    fetched_at TEXT NOT NULL,
    reusable INTEGER NOT NULL CHECK (reusable IN (0, 1))
);
CREATE TABLE IF NOT EXISTS delegation_exact_views_v1 (
    message_id TEXT PRIMARY KEY REFERENCES delegation_result_views(message_id) ON DELETE CASCADE,
    session_id TEXT NOT NULL,
    parent_execution_id TEXT NOT NULL,
    child_execution_id TEXT NOT NULL,
    view TEXT NOT NULL,
    digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_exact_lifecycle_v1 (
    message_id TEXT PRIMARY KEY REFERENCES delegation_exact_views_v1(message_id) ON DELETE CASCADE,
    start_id TEXT NOT NULL,
    start_rowid INTEGER NOT NULL,
    start_digest TEXT NOT NULL,
    completion_id TEXT NOT NULL,
    completion_rowid INTEGER NOT NULL,
    completion_digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_exact_compact_guard_v1 (
    message_id TEXT PRIMARY KEY REFERENCES delegation_exact_views_v1(message_id) ON DELETE CASCADE,
    digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_exact_presence_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL,
    parent_execution_id TEXT NOT NULL,
    child_execution_id TEXT NOT NULL,
    call_id TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_tool_identity_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    tool_name TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_evidence_manifests_v1 (
    message_id TEXT PRIMARY KEY REFERENCES delegation_exact_views_v1(message_id) ON DELETE CASCADE,
    manifest TEXT NOT NULL,
    digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_evidence_presence_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_round_manifest_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_full_selections_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    parent_id TEXT NOT NULL,
    manifest_digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_full_selection_markers_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    parent_id TEXT NOT NULL,
    manifest_digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_full_selection_counts_v1 (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    count INTEGER NOT NULL CHECK(count>=0)
);
CREATE TABLE IF NOT EXISTS delegation_round_selection_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    parent_id TEXT NOT NULL,
    manifest_digest TEXT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS delegation_full_selection_count_v1
AFTER INSERT ON delegation_full_selections_v1 BEGIN
    INSERT INTO delegation_full_selection_counts_v1(session_id,count) VALUES(NEW.session_id,1)
    ON CONFLICT(session_id) DO UPDATE SET count=count+1;
END;
`

const sessionStateSQL = `
CREATE TABLE IF NOT EXISTS posts (
    id            TEXT PRIMARY KEY,
    session_id    TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    author        TEXT NOT NULL,
    feed          TEXT NOT NULL,
    body          TEXT NOT NULL,
    repost_of     TEXT,
    pinned        INTEGER NOT NULL DEFAULT 0,
    closed_by     TEXT,
    closed_at     TEXT,
    created_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_posts_feed   ON posts(session_id, feed, created_at);
CREATE TABLE IF NOT EXISTS follows (
    session_id            TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    follower_execution_id TEXT NOT NULL,
    feed                  TEXT NOT NULL,
    granted_by            TEXT NOT NULL,
    created_at            TEXT NOT NULL,
    PRIMARY KEY (session_id, follower_execution_id, feed)
);
CREATE INDEX IF NOT EXISTS idx_follows_reader ON follows(session_id, follower_execution_id);
`

const goalAttemptSQL = `
CREATE TABLE IF NOT EXISTS goal_attempts (
 id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL REFERENCES executions(id) ON DELETE CASCADE,
 goal_message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
 start_seq INTEGER NOT NULL,
 end_seq INTEGER,
 provider TEXT NOT NULL,
 model TEXT NOT NULL,
 status TEXT NOT NULL,
 created_at TEXT NOT NULL,
 finished_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_goal_attempts_session ON goal_attempts(session_id, created_at);`

const goalAttemptProviderSQL = `CREATE TABLE IF NOT EXISTS goal_attempt_providers (
 attempt_id TEXT PRIMARY KEY REFERENCES goal_attempts(id) ON DELETE CASCADE,
 fingerprint TEXT NOT NULL,
 local INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS goal_attempt_locality (
 attempt_id TEXT PRIMARY KEY REFERENCES goal_attempts(id) ON DELETE CASCADE,
 restricted INTEGER NOT NULL CHECK (restricted IN (0, 1))
);`

const goalAttemptVerdictSQL = `CREATE TABLE IF NOT EXISTS goal_attempt_verdicts_v1 (
 attempt_id TEXT PRIMARY KEY REFERENCES goal_attempts(id) ON DELETE CASCADE,
 event_id TEXT NOT NULL UNIQUE,
 committed_at TEXT NOT NULL
);`

const synthesisAttemptSQL = `CREATE TABLE IF NOT EXISTS synthesis_attempts (
 execution_id TEXT PRIMARY KEY REFERENCES executions(id) ON DELETE CASCADE,
 source_attempt_id TEXT NOT NULL REFERENCES goal_attempts(id) ON DELETE CASCADE
);`

const feedHistorySQL = `CREATE TABLE IF NOT EXISTS feed_history_views (
 message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 feed TEXT NOT NULL,
 view TEXT NOT NULL
);`

const childFeedAuditSQL = `
CREATE TABLE IF NOT EXISTS child_feed_audits (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 version INTEGER NOT NULL CHECK(version=1)
);
CREATE INDEX IF NOT EXISTS idx_child_feed_audits_session ON child_feed_audits(session_id);
CREATE TABLE IF NOT EXISTS child_feed_occurrences (
 message_id TEXT PRIMARY KEY,
 execution_id TEXT NOT NULL REFERENCES child_feed_audits(execution_id) ON DELETE CASCADE,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 page_rowid INTEGER NOT NULL,
 page_bytes INTEGER NOT NULL,
 page_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_child_feed_occurrences_session ON child_feed_occurrences(session_id);
`

const guardedChildFeedAuditSQL = `
CREATE TABLE IF NOT EXISTS guarded_child_feed_audits (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 version INTEGER NOT NULL CHECK(version=2)
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_feed_audits_session ON guarded_child_feed_audits(session_id);
CREATE TABLE IF NOT EXISTS guarded_child_feed_occurrences (
 message_id TEXT PRIMARY KEY,
 execution_id TEXT NOT NULL REFERENCES guarded_child_feed_audits(execution_id) ON DELETE CASCADE,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 page_rowid INTEGER NOT NULL,
 page_bytes INTEGER NOT NULL,
 page_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_feed_occurrences_session ON guarded_child_feed_occurrences(session_id);
`

const mcpHistoryV2SQL = `
CREATE TABLE IF NOT EXISTS mcp_root_history_v2 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 server TEXT NOT NULL,
 tool TEXT NOT NULL,
 external_name TEXT NOT NULL,
 generation TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_mcp_root_history_v2_session ON mcp_root_history_v2(session_id,execution_id);
`

const mcpHistorySQL = `
CREATE TABLE IF NOT EXISTS mcp_root_history_v3 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 source_named INTEGER NOT NULL CHECK(source_named IN (0,1)),
 attempt_id TEXT NOT NULL,
 server TEXT NOT NULL,
 tool TEXT NOT NULL,
 external_name TEXT NOT NULL,
 generation TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_mcp_root_history_v3_session ON mcp_root_history_v3(session_id,execution_id);
`

const childMCPAuditSQL = `
CREATE TABLE IF NOT EXISTS guarded_child_mcp_audits_v1 (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_mcp_audits_v1_session ON guarded_child_mcp_audits_v1(session_id);
`

const childMCPHistorySQL = `
CREATE TABLE IF NOT EXISTS guarded_child_mcp_history_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 server TEXT NOT NULL,
 tool TEXT NOT NULL,
 external_name TEXT NOT NULL,
 generation TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_mcp_history_v1_session ON guarded_child_mcp_history_v1(session_id);
`

const mcpRefusalSQL = `
CREATE TABLE IF NOT EXISTS mcp_refusals_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 tool TEXT NOT NULL,
 args_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_mcp_refusals_v1_session ON mcp_refusals_v1(session_id);
`

const retiredChildrenSQL = `
CREATE TABLE IF NOT EXISTS retired_session_children_v1 (
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 PRIMARY KEY(session_id,execution_id)
);
CREATE TRIGGER IF NOT EXISTS reject_retired_child_message_v1
BEFORE INSERT ON messages
WHEN EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=NEW.session_id AND r.execution_id=NEW.execution_id)
BEGIN SELECT RAISE(ABORT,'retired child execution'); END;
CREATE TRIGGER IF NOT EXISTS reject_retired_child_parent_v1
BEFORE INSERT ON executions
WHEN NEW.parent_id IS NOT NULL AND EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=NEW.session_id AND r.execution_id=NEW.parent_id)
BEGIN SELECT RAISE(ABORT,'retired parent execution'); END;
`

const toolfreeChildSQL = `
CREATE TABLE IF NOT EXISTS guarded_toolfree_children_v1 (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind='intent-analysis')
);
CREATE INDEX IF NOT EXISTS idx_guarded_toolfree_children_v1_session ON guarded_toolfree_children_v1(session_id);
`

const nativeFetchHistorySQL = `
CREATE TABLE IF NOT EXISTS native_fetch_history_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 source_named INTEGER NOT NULL DEFAULT -1 CHECK(source_named IN (-1,0,1)),
 attempt_id TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 fetched_at TEXT,
 reusable INTEGER CHECK(reusable IN (0,1)),
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_native_fetch_history_v1_session ON native_fetch_history_v1(session_id,execution_id);
`

const childNativeFetchSQL = `
CREATE TABLE IF NOT EXISTS guarded_child_native_audits_v1 (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_native_audits_v1_session ON guarded_child_native_audits_v1(session_id);
CREATE TABLE IF NOT EXISTS guarded_child_native_fetch_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 fetched_at TEXT NOT NULL,
 reusable INTEGER NOT NULL CHECK(reusable IN (0,1)),
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_native_fetch_v1_session ON guarded_child_native_fetch_v1(session_id);
`

const nativeFetchRefusalSQL = `
CREATE TABLE IF NOT EXISTS native_fetch_refusals_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_native_fetch_refusals_v1_session ON native_fetch_refusals_v1(session_id);
`

const nativeWardBindingSQL = `
CREATE TABLE IF NOT EXISTS native_fetch_ward_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 ward TEXT NOT NULL,
 token TEXT NOT NULL,
 policy TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_native_fetch_ward_v1_session ON native_fetch_ward_v1(session_id);
`

const controlHistorySQL = `
CREATE TABLE IF NOT EXISTS control_root_history_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 source_named INTEGER NOT NULL CHECK(source_named IN (0,1)),
 attempt_id TEXT NOT NULL,
 class TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_control_root_history_v1_session ON control_root_history_v1(session_id,execution_id);
`

const controlRefusalSQL = `
CREATE TABLE IF NOT EXISTS control_root_refusals_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 tool TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 view_rowid INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_control_root_refusals_v1_session ON control_root_refusals_v1(session_id,execution_id);
`

const childControlHistorySQL = `
CREATE TABLE IF NOT EXISTS guarded_child_control_audits_v1 (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_control_audits_v1_session ON guarded_child_control_audits_v1(session_id);
CREATE TABLE IF NOT EXISTS guarded_child_control_history_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 class TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_control_history_v1_session ON guarded_child_control_history_v1(session_id);
`

const wardReadHistorySQL = `
CREATE TABLE IF NOT EXISTS ward_read_history_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 source_named INTEGER NOT NULL CHECK(source_named IN (0,1)),
 attempt_id TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL,
 ward TEXT NOT NULL,
 ward_token TEXT NOT NULL,
 ward_policy TEXT NOT NULL,
 outcome TEXT NOT NULL DEFAULT 'success' CHECK(outcome IN ('success','failed'))
);
CREATE INDEX IF NOT EXISTS idx_ward_read_history_v1_session ON ward_read_history_v1(session_id,root_id);
`

const toolIntentAuditSQL = `
CREATE TABLE IF NOT EXISTS tool_intent_attempts_v1 (
 attempt_id TEXT PRIMARY KEY REFERENCES goal_attempts(id) ON DELETE CASCADE,
 session_id TEXT NOT NULL,
 root_id TEXT NOT NULL,
 start_seq INTEGER NOT NULL,
 intent_count INTEGER NOT NULL DEFAULT 0,
 count_valid INTEGER NOT NULL DEFAULT 0 CHECK(count_valid IN (0,1))
);
CREATE TABLE IF NOT EXISTS tool_intent_receipts_v1 (
 message_id TEXT PRIMARY KEY,
 attempt_id TEXT NOT NULL REFERENCES tool_intent_attempts_v1(attempt_id) ON DELETE CASCADE,
 session_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 seq INTEGER NOT NULL,
 agent TEXT NOT NULL,
 calls TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tool_intent_receipts_attempt_v1 ON tool_intent_receipts_v1(attempt_id,seq);
CREATE TABLE IF NOT EXISTS tool_intent_bindings_v1 (
 message_id TEXT PRIMARY KEY,
 attempt_id TEXT NOT NULL REFERENCES tool_intent_attempts_v1(attempt_id) ON DELETE CASCADE,
 session_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 seq INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tool_intent_children_v1 (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL REFERENCES tool_intent_attempts_v1(attempt_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_tool_intent_children_attempt_v1 ON tool_intent_children_v1(attempt_id,execution_id);
`
