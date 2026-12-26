package store

import (
	"context"
	"database/sql"
)

// hasRetainedChildArtifacts keeps orphan and late-write checks intact when
// the active execution tree contains only its root. It does not load bodies.
func hasRetainedChildArtifacts(ctx context.Context, tx *sql.Tx, sessionID, rootID string) (bool, error) {
	var found bool
	err := tx.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM guarded_child_feed_audits a WHERE a.session_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id)) OR
 EXISTS(SELECT 1 FROM guarded_child_mcp_audits_v1 a WHERE a.session_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id)) OR
 EXISTS(SELECT 1 FROM guarded_child_native_audits_v1 a WHERE a.session_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id)) OR
 EXISTS(SELECT 1 FROM guarded_child_control_audits_v1 a WHERE a.session_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id)) OR
 EXISTS(SELECT 1 FROM guarded_toolfree_children_v1 a WHERE a.session_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id)) OR
 EXISTS(SELECT 1 FROM guarded_child_mcp_history_v1 h WHERE h.session_id=?) OR
 EXISTS(SELECT 1 FROM guarded_child_native_fetch_v1 h WHERE h.session_id=?) OR
 EXISTS(SELECT 1 FROM guarded_child_control_history_v1 h WHERE h.session_id=?) OR
 EXISTS(SELECT 1 FROM native_fetch_refusals_v1 h WHERE h.session_id=? AND h.execution_id!=?) OR
 EXISTS(SELECT 1 FROM guarded_child_feed_occurrences o WHERE o.session_id=?) OR
 EXISTS(SELECT 1 FROM feed_history_views f WHERE f.session_id=? AND f.execution_id!=?) OR
 EXISTS(SELECT 1 FROM retired_session_children_v1 r JOIN messages m ON m.session_id=r.session_id AND m.execution_id=r.execution_id WHERE r.session_id=?)`, sessionID, sessionID, sessionID, sessionID, sessionID, sessionID, sessionID, sessionID, sessionID, rootID, sessionID, sessionID, rootID, sessionID).Scan(&found)
	return found, err
}
