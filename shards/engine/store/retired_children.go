package store

// Retired children belong to a conversation that was cleared. Their marker
// survives the clear so old execution rows do not contaminate new history.
// Any later message on such an execution is an unsafe late write.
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
