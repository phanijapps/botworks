package store

// childFeedAuditSQL preserves the obsolete version-one tables for upgrades.
// Their markers cannot prove that the engine guarded feed reads.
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

// guardedChildFeedAuditSQL is a new protocol: only the guarded engine opts in.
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
