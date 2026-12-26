package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"zbot/zh/domain"
)

// One aggregate per session, independent of transcript paging and the
// reused execution root. No content, message IDs or request bodies survive.
const chatUsageSQL = `
CREATE TABLE IF NOT EXISTS chat_usage_v1 (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    snapshot TEXT NOT NULL
);`

const initChatUsageSQL = `CREATE TRIGGER IF NOT EXISTS init_chat_usage_v1 AFTER INSERT ON sessions
WHEN NEW.type='chat' BEGIN
    INSERT INTO chat_usage_v1(session_id,snapshot) VALUES(NEW.id,'{}');
END;`

// ChatTotals counts reports per provider attempt, including known zero.
type ChatTotals struct {
	Usage    domain.Usage
	Requests int
	Legacy   bool
}

// ChatResponseUsage pairs counters, elapsed time and call counts from one turn.
type ChatResponseUsage struct {
	ChatTotals
	DurationMS int64
	Tools      int
}

// ChatUsage separates the last successful turn from cumulative totals.
type ChatUsage struct {
	Current, Historical ChatTotals
	Last                *ChatResponseUsage
}

type chatUsageKey struct{}

// WithChatUsage lets the ordinary and surface completion transactions
// persist the same measured turn alongside the answer.
func WithChatUsage(ctx context.Context, usage ChatResponseUsage) context.Context {
	return context.WithValue(ctx, chatUsageKey{}, usage)
}

func (t *ChatTotals) add(turn ChatTotals) {
	t.Requests += turn.Requests
	t.Usage.Input.Value += turn.Usage.Input.Value
	t.Usage.Input.Reports += turn.Usage.Input.Reports
	t.Usage.Output.Value += turn.Usage.Output.Value
	t.Usage.Output.Reports += turn.Usage.Output.Reports
	t.Usage.Cached.Value += turn.Usage.Cached.Value
	t.Usage.Cached.Reports += turn.Usage.Cached.Reports
}

type chatUsageReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readChatUsage(ctx context.Context, db chatUsageReader, session string) (*ChatUsage, error) {
	var raw sql.NullString
	err := db.QueryRowContext(ctx, `
		SELECT u.snapshot FROM sessions s
		  LEFT JOIN chat_usage_v1 u ON u.session_id=s.id
		 WHERE s.id=? AND s.type='chat'`, session).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: read chat usage: %w", err)
	}
	var usage ChatUsage
	if raw.Valid {
		if err := json.Unmarshal([]byte(raw.String), &usage); err != nil {
			return nil, fmt.Errorf("store: decode chat usage: %w", err)
		}
	} else {
		// A legacy root can include agent runs. Its counters cannot be
		// attributed to direct Quick Chat, even after a successful clear.
		usage.Current.Legacy = true
		usage.Historical.Legacy = true
	}
	return &usage, nil
}

// ChatUsage returns a single consistent snapshot or nil for a non-chat session.
func (s *Store) ChatUsage(ctx context.Context, session string) (*ChatUsage, error) {
	return readChatUsage(ctx, s.db, session)
}

func saveChatUsage(ctx context.Context, tx *sql.Tx, session string, usage *ChatUsage) error {
	raw, err := json.Marshal(usage)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO chat_usage_v1(session_id,snapshot) VALUES(?,?)
		ON CONFLICT(session_id) DO UPDATE SET snapshot=excluded.snapshot`, session, string(raw))
	if err != nil {
		return fmt.Errorf("store: persist chat usage: %w", err)
	}
	return nil
}

func clearChatUsage(tx *sql.Tx, session string) error {
	ctx := context.Background() // ctx-ok: ClearSession has no caller context
	usage, err := readChatUsage(ctx, tx, session)
	if err != nil || usage == nil {
		return err
	}
	usage.Current = ChatTotals{}
	usage.Last = nil
	return saveChatUsage(ctx, tx, session, usage)
}

func recordChatUsage(ctx context.Context, tx *sql.Tx, session string, turn ChatResponseUsage, success bool) error {
	usage, err := readChatUsage(ctx, tx, session)
	if err != nil || usage == nil {
		return err
	}
	usage.Current.add(turn.ChatTotals)
	usage.Historical.add(turn.ChatTotals)
	if success {
		usage.Last = &turn
	}
	return saveChatUsage(ctx, tx, session, usage)
}

// FinishChatFailure closes a single running root and includes its known
// spending exactly once. A later failure must not replace the last answer.
func (s *Store) FinishChatFailure(ctx context.Context, session, root, status, reason string, turn ChatResponseUsage) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit is harmless
	if err := recordChatUsage(ctx, tx, session, turn, false); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE executions SET status=?, error=?, finished_at=?,
		tokens_in=tokens_in+?, tokens_out=tokens_out+?
		WHERE id=? AND session_id=? AND status='running'`, status, reason, now(), turn.Usage.Input.Value, turn.Usage.Output.Value, root, session)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("store: chat execution already closed")
	}
	return tx.Commit()
}
