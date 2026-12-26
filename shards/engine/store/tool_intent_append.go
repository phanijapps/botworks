package store

import (
	"fmt"
	"time"
)

// AppendToolIntent binds a model-produced tool batch to the run that issued
// it. The attempt, execution, intent and trigger-created receipt are checked
// in one transaction; a late root or child cannot be reassigned to a new run.
func (s *Store) AppendToolIntent(m Message, attemptID string) (Message, error) {
	if m.ID == "" || m.SessionID == "" || m.ExecutionID == "" || m.Role != "assistant" || m.ToolCalls == "" || m.ToolCalls == "[]" || attemptID == "" {
		return m, fmt.Errorf("store: invalid tool intent")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return m, fmt.Errorf("store: begin tool intent: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit or failure
	// Reserve the writer before checking the attempt: finishing or replacing
	// a run cannot race the insert and give the batch a different owner.
	if _, err = tx.Exec(`UPDATE tool_intent_attempts_v1 SET start_seq=start_seq WHERE attempt_id=?`, attemptID); err != nil {
		return m, fmt.Errorf("store: lock tool intent: %w", err)
	}
	var valid bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM tool_intent_attempts_v1 a JOIN goal_attempts g ON g.id=a.attempt_id AND g.session_id=a.session_id AND g.execution_id=a.root_id AND g.start_seq=a.start_seq JOIN executions e ON e.id=? AND e.session_id=a.session_id WHERE a.attempt_id=? AND a.session_id=? AND g.status='running' AND NOT EXISTS(SELECT 1 FROM goal_attempts other WHERE other.session_id=a.session_id AND other.id!=a.attempt_id AND (other.status='running' OR other.start_seq>a.start_seq)) AND (e.id=a.root_id OR EXISTS(SELECT 1 FROM tool_intent_children_v1 c WHERE c.execution_id=e.id AND c.session_id=e.session_id AND c.root_execution_id=a.root_id AND c.attempt_id=a.attempt_id AND c.parent_id=e.parent_id AND c.agent=e.agent AND e.delegation=e.agent AND e.agent=?)))`, m.ExecutionID, attemptID, m.SessionID, m.Agent).Scan(&valid)
	if err != nil || !valid {
		return m, fmt.Errorf("store: tool intent attempt is unavailable or superseded")
	}
	m.CreatedAt = time.Now().UTC()
	err = tx.QueryRow(`INSERT INTO messages (id,session_id,execution_id,seq,role,agent,content,reasoning,tool_calls,tool_call_id,tool_name,provider,model,prompt_tokens,completion_tokens,created_at) VALUES (?,?,?,(SELECT COALESCE(MAX(seq),0)+1 FROM messages WHERE session_id=?),?,?,?,?,?,?,?,?,?,?,?,?) RETURNING seq`, m.ID, m.SessionID, m.ExecutionID, m.SessionID, m.Role, m.Agent, m.Content, nullStr(m.Reasoning), m.ToolCalls, nullStr(m.ToolCallID), nullStr(m.ToolName), nullStr(m.Provider), nullStr(m.Model), m.PromptTokens, m.CompletionTokens, fmtTime(m.CreatedAt)).Scan(&m.Seq)
	if err != nil {
		return m, fmt.Errorf("store: persist tool intent: %w", err)
	}
	var recorded bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM tool_intent_receipts_v1 WHERE message_id=? AND attempt_id=? AND session_id=? AND execution_id=? AND seq=? AND calls=?)`, m.ID, attemptID, m.SessionID, m.ExecutionID, m.Seq, m.ToolCalls).Scan(&recorded)
	if err != nil || !recorded {
		return m, fmt.Errorf("store: tool intent receipt is unavailable")
	}
	if _, err = tx.Exec(`INSERT INTO tool_intent_bindings_v1(message_id,attempt_id,session_id,execution_id,seq) VALUES(?,?,?,?,?)`, m.ID, attemptID, m.SessionID, m.ExecutionID, m.Seq); err != nil {
		return m, fmt.Errorf("store: bind tool intent attempt: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return m, fmt.Errorf("store: commit tool intent: %w", err)
	}
	return m, nil
}
