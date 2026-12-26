package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
)

// ChildFeedOccurrence binds a recorded child page to its original chain.
type ChildFeedOccurrence struct {
	Reference FeedHistoryReference
	Seq       int64
	Origins   []FeedOriginActor
}

type childAuditNode struct {
	parent, agent string
	marked        bool
}

// childFeedSnapshot reconstructs a conservative union of all guarded child
// feed reads. Unmarked legacy children cannot prove their reads were recorded.
func childFeedSnapshot(ctx context.Context, tx *sql.Tx, sessionID, rootID string) ([]ChildFeedOccurrence, bool, error) {
	var late bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM retired_session_children_v1 r JOIN messages m ON m.execution_id=r.execution_id AND m.session_id=r.session_id WHERE r.session_id=?)`, sessionID).Scan(&late); err != nil {
		return nil, false, err
	}
	if late {
		return nil, false, fmt.Errorf("cleared child execution has late messages")
	}
	var nativeOrphan bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM guarded_child_native_audits_v1 a LEFT JOIN executions e ON e.id=a.execution_id AND e.session_id=a.session_id WHERE a.session_id=? AND e.id IS NULL AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id)) OR EXISTS(SELECT 1 FROM guarded_child_native_fetch_v1 h LEFT JOIN guarded_child_native_audits_v1 a ON a.execution_id=h.execution_id AND a.session_id=h.session_id AND a.root_execution_id=h.root_execution_id AND a.attempt_id=h.attempt_id AND a.agent=h.agent WHERE h.session_id=? AND (a.execution_id IS NULL OR h.root_execution_id!=? OR EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=h.session_id AND r.execution_id=h.execution_id))) OR EXISTS(SELECT 1 FROM native_fetch_refusals_v1 h LEFT JOIN messages m ON m.id=h.message_id AND m.session_id=h.session_id AND m.execution_id=h.execution_id WHERE h.session_id=? AND h.execution_id!=? AND m.id IS NULL)`, sessionID, sessionID, rootID, sessionID, rootID).Scan(&nativeOrphan)
	if err != nil {
		return nil, false, err
	}
	if nativeOrphan {
		return nil, false, fmt.Errorf("child native source or audit is orphaned")
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.id,COALESCE(e.parent_id,''),e.agent,e.delegation,
 COALESCE(a.session_id,''),COALESCE(a.parent_id,''),COALESCE(a.agent,''),COALESCE(a.version,0),
 EXISTS(SELECT 1 FROM synthesis_attempts s WHERE s.execution_id=e.id)
 FROM executions e LEFT JOIN guarded_child_feed_audits a ON a.execution_id=e.id WHERE e.session_id=? AND e.id!=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=e.session_id AND r.execution_id=e.id)`, sessionID, rootID)
	if err != nil {
		return nil, false, err
	}
	nodes := make(map[string]childAuditNode)
	unmarked := false
	for rows.Next() {
		var id, parent, agent, delegation, auditSession, auditParent, auditAgent string
		var version int
		var synthesis bool
		if err = rows.Scan(&id, &parent, &agent, &delegation, &auditSession, &auditParent, &auditAgent, &version, &synthesis); err != nil {
			_ = rows.Close()
			return nil, false, err
		}

		marked := version == 2 && auditSession == sessionID && auditParent == parent && auditAgent == agent && delegation == agent
		if version != 0 && !marked {
			_ = rows.Close()
			return nil, false, fmt.Errorf("child feed audit identity changed")
		}
		if !marked && (!synthesis || delegation != "synthesis-retry") {
			unmarked = true
		}
		nodes[id] = childAuditNode{parent: parent, agent: agent, marked: marked}
	}
	if err = rows.Err(); err != nil {
		_ = rows.Close()
		return nil, false, err
	}
	_ = rows.Close()
	var orphanFeed bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM feed_history_views f LEFT JOIN executions e ON e.id=f.execution_id AND e.session_id=f.session_id WHERE f.session_id=? AND f.execution_id!=? AND e.id IS NULL)`, sessionID, rootID).Scan(&orphanFeed); err != nil {
		return nil, false, err
	}
	if orphanFeed {
		return nil, false, fmt.Errorf("child feed execution is missing")
	}
	var broken bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM guarded_child_feed_audits a LEFT JOIN executions e ON e.id=a.execution_id AND e.session_id=a.session_id WHERE a.session_id=? AND e.id IS NULL AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id))`, sessionID).Scan(&broken)
	if err != nil {
		return nil, false, fmt.Errorf("check child feed audit: %w", err)
	}
	if broken {
		return nil, false, fmt.Errorf("child feed audit execution is missing")
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM feed_history_views f JOIN guarded_child_feed_audits a ON a.execution_id=f.execution_id AND a.session_id=f.session_id LEFT JOIN guarded_child_feed_occurrences o ON o.message_id=f.message_id WHERE f.session_id=? AND o.message_id IS NULL)`, sessionID).Scan(&broken)
	if err != nil {
		return nil, false, fmt.Errorf("check child feed occurrence: %w", err)
	}
	if broken {
		return nil, false, fmt.Errorf("child feed occurrence is missing")
	}
	occurrences, err := tx.QueryContext(ctx, `SELECT o.message_id,o.execution_id,o.page_rowid,o.page_bytes,o.page_digest,COALESCE(m.seq,0),
 CASE WHEN m.role='tool' AND m.tool_name='karta_read_feed' AND m.session_id=o.session_id AND m.execution_id=o.execution_id
 AND f.rowid=o.page_rowid AND f.session_id=o.session_id AND f.execution_id=o.execution_id AND length(CAST(f.view AS BLOB))=o.page_bytes THEN 1 ELSE 0 END
 FROM guarded_child_feed_occurrences o LEFT JOIN messages m ON m.id=o.message_id LEFT JOIN feed_history_views f ON f.message_id=o.message_id
 WHERE o.session_id=? LIMIT 129`, sessionID)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = occurrences.Close() }()
	var out []ChildFeedOccurrence
	var total int64
	for occurrences.Next() {
		var item ChildFeedOccurrence
		var intact bool
		item.Reference.SessionID = sessionID
		if err = occurrences.Scan(&item.Reference.MessageID, &item.Reference.ExecutionID, &item.Reference.RowID, &item.Reference.Bytes, &item.Reference.Digest, &item.Seq, &intact); err != nil {
			return nil, false, err
		}
		if len(out) >= 128 || !intact || item.Seq <= 0 || item.Reference.Bytes < 0 || item.Reference.Bytes > maxFeedHistoryBytes || len(item.Reference.Digest) != 64 {
			return nil, false, fmt.Errorf("child feed occurrence is missing or exceeds safety limits")
		}
		if _, err = hex.DecodeString(item.Reference.Digest); err != nil {
			return nil, false, fmt.Errorf("child feed occurrence digest is invalid")
		}
		total += item.Reference.Bytes
		if total > 32*1024*1024 {
			return nil, false, fmt.Errorf("child feed history exceeds safety limits")
		}
		item.Origins, err = childAuditOrigins(nodes, rootID, item.Reference.ExecutionID)
		if err != nil {
			return nil, false, err
		}
		out = append(out, item)
	}
	if err = occurrences.Err(); err != nil {
		return nil, false, err
	}
	return out, unmarked, nil
}

func childAuditOrigins(nodes map[string]childAuditNode, rootID, executionID string) ([]FeedOriginActor, error) {
	var origins []FeedOriginActor
	seen := make(map[string]bool)
	for executionID != rootID {
		if executionID == "" || seen[executionID] || len(origins) >= 15 {
			return nil, fmt.Errorf("child feed audit ancestry is invalid")
		}
		seen[executionID] = true
		node, ok := nodes[executionID]
		if !ok || !node.marked || node.parent == "" {
			return nil, fmt.Errorf("child feed audit ancestry is unavailable")
		}
		origins = append(origins, FeedOriginActor{ExecutionID: executionID, ParentID: node.parent, Agent: node.agent})
		executionID = node.parent
	}
	for i := range origins {
		origins[i].Depth = len(origins) - i
	}
	return origins, nil
}
