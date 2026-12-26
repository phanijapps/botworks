package store

import (
	"fmt"
	"time"
)

// CreateGuardedChildExecution records a child whose engine audits every feed read.
func (s *Store) CreateGuardedChildExecution(sessionID, parentExecID, agentName string) (string, error) {
	return s.createChildExecution(sessionID, parentExecID, agentName, true, "", "", false)
}

func (s *Store) createChildExecution(sessionID, parentExecID, agentName string, guarded bool, rootID, attemptID string, sourceAudited bool) (string, error) {
	id := fmt.Sprintf("exec-child-%s-%d", agentName, time.Now().UnixNano())
	if sessionID == "" || parentExecID == "" || agentName == "" {
		return "", fmt.Errorf("store: child identity is incomplete")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", fmt.Errorf("store: begin child execution: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit is harmless
	result, err := tx.Exec(`INSERT INTO executions (id, session_id, parent_id, agent, status, delegation, created_at)
		SELECT ?, ?, id, ?, 'running', ?, ? FROM executions WHERE id=? AND session_id=?`,
		id, sessionID, agentName, agentName, now(), parentExecID, sessionID)
	if err != nil {
		return "", fmt.Errorf("store: create child execution: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return "", fmt.Errorf("store: child execution result: %w", err)
	}
	if n != 1 {
		return "", fmt.Errorf("store: child parent is unavailable in session")
	}
	if guarded {
		if _, err = tx.Exec(`INSERT INTO guarded_child_feed_audits(execution_id,session_id,parent_id,agent,version) VALUES(?,?,?,?,2)`, id, sessionID, parentExecID, agentName); err != nil {
			return "", fmt.Errorf("store: child feed audit: %w", err)
		}
	}
	if rootID != "" {
		if err = recordChildIntentAudit(tx, id, sessionID, parentExecID, agentName, rootID, attemptID); err != nil {
			return "", err
		}
	}
	if sourceAudited {
		if err = recordChildMCPAudit(tx, id, sessionID, parentExecID, agentName, rootID, attemptID); err != nil {
			return "", err
		}
		if err = recordChildNativeAudit(tx, id, sessionID, parentExecID, agentName, rootID, attemptID); err != nil {
			return "", err
		}
		if err = recordChildControlAudit(tx, id, sessionID, parentExecID, agentName, rootID, attemptID); err != nil {
			return "", err
		}
	}
	if err = tx.Commit(); err != nil {
		return "", fmt.Errorf("store: commit child execution: %w", err)
	}
	return id, nil
}

// CreateAnalysisExecution records a tool-free intent-analyst decision row.
// Callers must never attach a tool-capable engine to this execution.
// It records the intent-analyst's decision row
// under the session's root execution, returning its id. The root row is
// ensured first (the parent FK must resolve even for an ad-hoc goal
// session; a missing session row is created as `research` — a goal run's
// type). task is the goal text, bounded.
func (s *Store) CreateAnalysisExecution(sessionID, agent, task string) (string, error) {
	root, err := s.EnsureSession(sessionID, "research")
	if err != nil {
		return "", err
	}
	if len(task) > 512 {
		task = task[:512]
	}
	id := fmt.Sprintf("exec-intent-%d", time.Now().UnixNano())
	tx, err := s.db.Begin()
	if err != nil {
		return "", fmt.Errorf("store: begin analysis: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit is harmless
	if _, err := tx.Exec(`INSERT INTO executions (id, session_id, parent_id, agent, task, status, delegation, created_at, daemon_id)
		VALUES (?, ?, ?, ?, ?, 'running', ?, ?, ?)`,
		id, sessionID, root, agent, task, agent, now(), daemonIDOrNull()); err != nil {
		return "", fmt.Errorf("store: create analysis execution: %w", err)
	}
	if _, err = tx.Exec(`INSERT INTO guarded_child_feed_audits(execution_id,session_id,parent_id,agent,version) VALUES(?,?,?,?,2)`, id, sessionID, root, agent); err != nil {
		return "", fmt.Errorf("store: analysis audit: %w", err)
	}
	if _, err = tx.Exec(`INSERT INTO guarded_toolfree_children_v1(execution_id,session_id,parent_id,agent,kind) VALUES(?,?,?,?,'intent-analysis')`, id, sessionID, root, agent); err != nil {
		return "", fmt.Errorf("store: analysis tool-free audit: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return "", fmt.Errorf("store: commit analysis: %w", err)
	}
	return id, nil
}
