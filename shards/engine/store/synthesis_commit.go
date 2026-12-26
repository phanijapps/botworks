package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// CommitSynthesis saves a retry answer and its terminal execution status as
// one transaction, so neither can survive a failed or interrupted commit alone.
func (s *Store) CommitSynthesis(m Message, event Event, tokensIn, tokensOut int64) error {
	return s.commitSynthesis(context.Background(), m, event, tokensIn, tokensOut, nil) // ctx-ok: legacy non-context store API
}

// CommitSynthesisWithSources validates source receipts in the same transaction
// as the result, while the ward guard checks policy before committing.
func (s *Store) CommitSynthesisWithSources(ctx context.Context, m Message, event Event, tokensIn, tokensOut int64, evidence []SynthesisEvidence, guard func(func() error, func() error) error) error {
	if len(evidence) == 0 || guard == nil {
		return fmt.Errorf("store: synthesis source provenance unavailable")
	}
	return s.commitSynthesisGuarded(ctx, m, event, tokensIn, tokensOut, evidence, guard)
}

func (s *Store) commitSynthesis(ctx context.Context, m Message, event Event, tokensIn, tokensOut int64, evidence []SynthesisEvidence) error {
	return s.commitSynthesisGuarded(ctx, m, event, tokensIn, tokensOut, evidence, func(prepare, commit func() error) error {
		if err := prepare(); err != nil {
			return err
		}
		return commit()
	})
}

func (s *Store) commitSynthesisGuarded(ctx context.Context, m Message, event Event, tokensIn, tokensOut int64, evidence []SynthesisEvidence, guard func(func() error, func() error) error) error {
	if m.ID == "" || m.SessionID == "" || m.ExecutionID == "" || m.Role != "assistant" {
		return fmt.Errorf("store: invalid synthesis message")
	}
	var tx *sql.Tx
	defer func() {
		if tx != nil {
			_ = tx.Rollback() //nolint:errcheck // rollback after commit is harmless
		}
	}()
	prepared, committed := false, false
	err := guard(func() error {
		if tx != nil {
			return fmt.Errorf("store: synthesis prepared more than once")
		}
		var err error
		tx, err = s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if evidence != nil {
			if err := validateSynthesisSources(ctx, tx, m.SessionID, evidence); err != nil {
				return err
			}
			var linked bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM synthesis_attempts s JOIN executions e ON e.id=s.execution_id JOIN goal_attempts a ON a.id=s.source_attempt_id WHERE s.execution_id=? AND e.session_id=? AND s.source_attempt_id=? AND e.parent_id=a.execution_id AND a.session_id=e.session_id)`, m.ExecutionID, m.SessionID, evidence[0].NativeRef.AttemptID).Scan(&linked); err != nil || !linked {
				return fmt.Errorf("store: synthesis source attempt changed")
			}
		}
		if err := prepareSynthesis(tx, m, event, tokensIn, tokensOut); err != nil {
			return err
		}
		prepared = true
		return nil
	}, func() error {
		if !prepared || committed {
			return fmt.Errorf("store: synthesis commit was not prepared")
		}
		if evidence != nil {
			if err := checkSynthesisFreshness(ctx, evidence); err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		committed = true
		return nil
	})
	if err != nil {
		return err
	}
	if !committed {
		return fmt.Errorf("store: synthesis guard did not commit")
	}
	return nil
}

func prepareSynthesis(tx *sql.Tx, m Message, event Event, tokensIn, tokensOut int64) error {
	_, err := tx.Exec(`INSERT INTO messages (id, session_id, execution_id, seq, role, agent, content, provider, model, prompt_tokens, completion_tokens, created_at)
		VALUES (?, ?, ?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM messages WHERE session_id = ?), ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.SessionID, m.ExecutionID, m.SessionID, m.Role, m.Agent, m.Content, nullStr(m.Provider), nullStr(m.Model), m.PromptTokens, m.CompletionTokens, fmtTime(time.Now().UTC()))
	if err != nil {
		return fmt.Errorf("store: append synthesis: %w", err)
	}
	result, err := tx.Exec(`UPDATE executions SET status = 'partial', error = NULL, tokens_in = tokens_in + ?, tokens_out = tokens_out + ?, finished_at = ? WHERE id = ? AND session_id = ? AND finished_at IS NULL`, tokensIn, tokensOut, now(), m.ExecutionID, m.SessionID)
	if err != nil {
		return fmt.Errorf("store: finish synthesis: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: finish synthesis: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("store: synthesis execution is not active")
	}
	if event.SessionID != m.SessionID || event.ExecutionID != m.ExecutionID {
		return fmt.Errorf("store: synthesis event scope mismatch")
	}
	if err := appendEvent(tx, event); err != nil {
		return err
	}
	return nil
}
