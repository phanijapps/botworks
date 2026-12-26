package store

// Tool-free analysis executions have a separate host-issued identity: an
// agent name or a legacy feed marker does not prove that tools were disabled.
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
