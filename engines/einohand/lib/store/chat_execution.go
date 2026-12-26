package store

import (
	"context"
	"fmt"
)

// CompleteChatExchange commits the final assistant row and its execution's
// completion together so state readers cannot see a saved reply with an open run.
func (s *Store) CompleteChatExchange(ctx context.Context, answer Message) (Message, error) {
	return s.completeChatExchange(ctx, answer, nil, nil)
}

// CompleteChatSurface commits a Quick Chat reply, its card, and associated images atomically.
func (s *Store) CompleteChatSurface(ctx context.Context, answer Message, event Event, assets []SurfaceAsset) (Message, error) {
	return s.completeChatExchange(ctx, answer, &event, assets)
}

func (s *Store) completeChatExchange(ctx context.Context, answer Message, event *Event, assets []SurfaceAsset) (Message, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Message{}, fmt.Errorf("store: begin chat completion: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // best effort after a commit or failure
	if turn, ok := ctx.Value(chatUsageKey{}).(ChatResponseUsage); ok {
		if err := recordChatUsage(ctx, tx, answer.SessionID, turn, true); err != nil {
			return Message{}, err
		}
	}
	row, err := appendMessage(tx, answer)
	if err != nil {
		return Message{}, err
	}
	if event != nil {
		if err := appendSurfaceParts(tx, row.ID, *event, assets); err != nil {
			return Message{}, err
		}
	}
	result, err := tx.Exec(`
		UPDATE executions
		   SET status = 'completed', error = NULL, finished_at = ?,
		       tokens_in = tokens_in + COALESCE(?, 0), tokens_out = tokens_out + COALESCE(?, 0)
		 WHERE id = ? AND session_id = ? AND status = 'running'`,
		fmtTime(row.CreatedAt), row.PromptTokens, row.CompletionTokens, row.ExecutionID, row.SessionID)
	if err != nil {
		return Message{}, fmt.Errorf("store: finish chat execution: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return Message{}, fmt.Errorf("store: count completed chat executions: %w", err)
	}
	if count != 1 {
		return Message{}, fmt.Errorf("store: expected one running chat execution, updated %d", count)
	}
	if err := tx.Commit(); err != nil {
		return Message{}, fmt.Errorf("store: commit chat completion: %w", err)
	}
	return row, nil
}

// RepairCompletedChatExchanges corrects legacy chat roots falsely interrupted
// by the roster. The final answer must be newer than the interruption so
// a reply from a previous turn cannot be mistaken for the current one.
func (s *Store) RepairCompletedChatExchanges() error {
	_, err := s.db.Exec(`
		UPDATE executions AS e
		   SET status = 'completed', error = NULL, finished_at = answer.created_at,
		       created_at = COALESCE((SELECT m.created_at FROM messages m
		              WHERE m.execution_id = e.id AND m.role = 'user' AND m.seq < answer.seq
		              ORDER BY m.seq DESC LIMIT 1), e.created_at)
		  FROM sessions s
		  JOIN messages answer ON answer.session_id = s.id
		 WHERE e.session_id = s.id AND s.type = 'chat'
		   AND e.id = 'exec-root-' || s.id AND e.status = 'interrupted' AND e.error = ?
		   AND answer.execution_id = e.id AND answer.role = 'assistant'
		   AND julianday(answer.created_at) > julianday(e.finished_at)
		   AND TRIM(COALESCE(answer.tool_calls, '')) IN ('', '[]', 'null')
		   AND answer.seq = (SELECT MAX(m.seq) FROM messages m WHERE m.execution_id = e.id)`, RosterGhostReason)
	if err != nil {
		return fmt.Errorf("store: repair completed chat executions: %w", err)
	}
	return nil
}
