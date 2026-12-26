package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
)

// HistoryWindow separates the bounded recent view from older exact evidence.
// BaseSeq is the last source row covered by a validated in-scope marker.
type HistoryWindow struct {
	Summary          *Message
	BaseSeq          int64
	Prior            []Message
	Rows             []Message
	Bound            int
	NeedsCompaction  bool
	HistoricalNotice string // host-authored warning; never a summary or a saved conversation row
}

// SummaryReference is untrusted history. Later user corrections and the
// original source rows remain authoritative over this legacy reference.
func (w HistoryWindow) SummaryReference() string {
	return fmt.Sprintf("[Historical reference through sequence %d. Follow the original instructions and later corrections.]\n%s", w.BaseSeq, w.Summary.Content)
}

// ProviderRows preserves chronology across the recent-window boundary.
func (w HistoryWindow) ProviderRows() []Message {
	return completeExchanges(slices.Concat(w.Prior, w.Rows))
}

// HistoryWindow returns the bounded, marker-aware chat view. A blank
// execution selects the session's root, including before its first send.
func (s *Store) HistoryWindow(ctx context.Context, sessionID, executionID string, bound int) (HistoryWindow, error) {
	return s.readWindow(ctx, sessionID, executionID, 0, bound, false)
}

// ContinuityWindow takes one snapshot through the current turn. A positive
// before is the exclusive goal sequence for agent runs. Chat uses zero and
// includes its current user row. Exact evidence must survive a tail cut,
// including the source rows of legacy summaries.
func (s *Store) ContinuityWindow(ctx context.Context, sessionID, executionID string, before int64, bound int) (HistoryWindow, error) {
	return s.readWindow(ctx, sessionID, executionID, before, bound, true)
}

func (s *Store) readWindow(ctx context.Context, sessionID, executionID string, before int64, bound int, exact bool) (HistoryWindow, error) {
	hw := HistoryWindow{Bound: bound}
	if bound <= 0 {
		return hw, fmt.Errorf("store: history requires a positive bound")
	}
	agent := before > 0
	if before == 0 {
		before = math.MaxInt64
	}
	if executionID == "" {
		executionID = "exec-root-" + sessionID
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return hw, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only snapshot
	var summaryID, summaryContent string
	var summarySeq int64
	err = tx.QueryRowContext(ctx, `SELECT c.base_seq, m.id, m.seq, m.content
		FROM compactions c JOIN messages m ON m.id=c.summary_message_id
		JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id
		WHERE c.session_id=? AND m.session_id=c.session_id AND m.execution_id=?
		AND (c.execution_id=e.id OR (c.execution_id IS NULL AND e.parent_id IS NULL))
		AND m.role='summary' AND m.seq<? AND m.seq>c.base_seq AND c.base_seq>0
		AND EXISTS (SELECT 1 FROM messages src WHERE src.session_id=c.session_id
		    AND src.execution_id=e.id AND src.seq=c.base_seq AND src.role!='summary')
		ORDER BY c.base_seq DESC, m.seq DESC LIMIT 1`, sessionID, executionID, before).
		Scan(&hw.BaseSeq, &summaryID, &summarySeq, &summaryContent)
	if err == nil {
		hw.Summary = &Message{ID: summaryID, SessionID: sessionID, ExecutionID: executionID, Seq: summarySeq, Role: "summary", Content: summaryContent}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return hw, fmt.Errorf("store: marker lookup: %w", err)
	}
	floor := hw.BaseSeq
	if exact {
		floor = 0
	}
	// The normal read stays bounded even on a long session. Only an
	// overflow requires the separate exact-evidence projection.
	rows, err := tx.QueryContext(ctx, messageSelect+`FROM messages
		WHERE session_id=? AND execution_id=? AND seq>? AND seq<? AND (? OR role!='summary')
		ORDER BY seq DESC LIMIT ?`, sessionID, executionID, floor, before, agent, bound+1)
	if err != nil {
		return HistoryWindow{}, err
	}
	page, err := scanMessages(rows)
	if err != nil {
		return HistoryWindow{}, err
	}
	slices.Reverse(page)
	hw.NeedsCompaction = len(page) > bound
	tail := page
	if hw.NeedsCompaction {
		tail = tail[1:]
	}
	if agent && hw.NeedsCompaction {
		for len(tail) > 0 && tail[0].Role != "user" {
			tail = tail[1:]
		}
	} else if !agent {
		tail = trimToExchangeBoundary(tail)
	}
	if len(tail) != 0 {
		hw.Rows = tail
	}
	if exact && hw.NeedsCompaction {
		prior, err := priorEvidence(ctx, tx, sessionID, executionID, page[0].Seq)
		if err != nil {
			return HistoryWindow{}, err
		}
		hw.Prior = append(prior, page[:len(page)-len(tail)]...)
	}
	return hw, ctx.Err()
}

// Bound the additional projection independently of the recent window. The
// exact-evidence policy cannot silently omit protected rows. Check lengths
// in SQLite before materializing the prefix, including on unknown models.
const (
	maxPriorRows  = 10000
	maxPriorBytes = 16 << 20
)

func priorEvidence(ctx context.Context, tx *sql.Tx, sessionID, executionID string, before int64) ([]Message, error) {
	const scope = ` FROM messages WHERE session_id=? AND execution_id=? AND seq<? AND role!='summary'`
	var count, bytes int
	err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(sum(size),0) FROM (
		SELECT length(CAST(content AS BLOB)) + coalesce(length(CAST(reasoning AS BLOB)),0)
			+ coalesce(length(CAST(tool_calls AS BLOB)),0) + coalesce(length(CAST(response_replay AS BLOB)),0)
			+ coalesce(length(CAST(attachment_meta AS BLOB)),0) AS size`+scope+` LIMIT ?)`,
		sessionID, executionID, before, maxPriorRows+1).Scan(&count, &bytes)
	if err != nil || count == 0 {
		return nil, err
	}
	if count > maxPriorRows || bytes > maxPriorBytes {
		return nil, fmt.Errorf("store: protected history exceeds local preparation limit (%d rows or %d bytes)", maxPriorRows, maxPriorBytes)
	}
	rows, err := tx.QueryContext(ctx, messageSelect+scope+` ORDER BY seq LIMIT ?`, sessionID, executionID, before, count)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

// RootWindow returns the ROOT execution's own rows for provider context,
// compaction-aware: the session's latest root marker (base_seq + summary)
// applies as the window floor, and only rows of the ROOT execution above
// it are returned (child transcripts excluded). The summary rides on the
// returned slice's Summary field via RootWindowFull when callers want it.
func (s *Store) RootWindow(sessionID, rootExecID string, bound int) ([]Message, error) {
	hw, err := s.RootWindowFull(sessionID, rootExecID, bound)
	if err != nil {
		return nil, err
	}
	return hw.Rows, nil
}

// RootWindowFull is RootWindow with the compaction summary attached.
func (s *Store) RootWindowFull(sessionID, rootExecID string, bound int) (HistoryWindow, error) {
	hw := HistoryWindow{Bound: bound}
	var baseSeq int64
	var summaryID string
	err := s.db.QueryRow(`SELECT base_seq, summary_message_id FROM compactions
		WHERE session_id = ? AND execution_id IS NULL ORDER BY base_seq DESC LIMIT 1`, sessionID).
		Scan(&baseSeq, &summaryID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return hw, fmt.Errorf("store: root window marker: %w", err)
	}
	if summaryID != "" {
		sum, err := s.messageByID(summaryID)
		if err != nil {
			// A marker whose summary row is unreadable would silently
			// DROP compacted context — surface it instead.
			return hw, fmt.Errorf("store: root window summary %s: %w", summaryID, err)
		}
		hw.Summary = &sum
	}
	rows, err := s.db.Query(`SELECT id, session_id, execution_id, seq, role, content, COALESCE(agent, ''),
		COALESCE(reasoning, ''), COALESCE(tool_calls, ''), COALESCE(tool_call_id, ''), COALESCE(tool_name, ''),
		COALESCE(provider, ''), COALESCE(model, ''), prompt_tokens, completion_tokens, reasoning_tokens, cached_tokens, COALESCE(skills, ''), created_at, COALESCE(surface, ''), attachment_meta, submission_id, COALESCE(response_replay, '')
		FROM messages WHERE session_id = ? AND (execution_id = ? OR (role = 'assistant' AND execution_id IN (SELECT e.id FROM executions e JOIN synthesis_attempts a ON a.execution_id = e.id WHERE e.session_id = ? AND e.parent_id = ?))) AND role != 'summary' AND seq > ?
		ORDER BY seq DESC LIMIT ?`, sessionID, rootExecID, sessionID, rootExecID, baseSeq, bound+1)
	if err != nil {
		return hw, fmt.Errorf("store: root window: %w", err)
	}
	tail, err := scanMessages(rows)
	if err != nil {
		return hw, err
	}
	if len(tail) > bound {
		hw.NeedsCompaction = true
		tail = tail[:bound]
	}
	// scan order is DESC (tail selection); reverse to chronological, then
	// trim the front to an exchange boundary (no orphan tool results at
	// the context start).
	for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
		tail[i], tail[j] = tail[j], tail[i]
	}
	hw.Rows = trimToExchangeBoundary(tail)
	return hw, nil
}

func (s *Store) messageByID(id string) (Message, error) {
	rows, err := s.db.Query(`SELECT id, session_id, execution_id, seq, role, content, COALESCE(agent, ''),
		COALESCE(reasoning, ''), COALESCE(tool_calls, ''), COALESCE(tool_call_id, ''), COALESCE(tool_name, ''),
		COALESCE(provider, ''), COALESCE(model, ''), prompt_tokens, completion_tokens, reasoning_tokens, cached_tokens, COALESCE(skills, ''), created_at, COALESCE(surface, ''), attachment_meta, submission_id, COALESCE(response_replay, '')
		FROM messages WHERE id = ?`, id)
	if err != nil {
		return Message{}, fmt.Errorf("store: message by id: %w", err)
	}
	msgs, err := scanMessages(rows)
	if err != nil {
		return Message{}, err
	}
	if len(msgs) == 0 {
		return Message{}, fmt.Errorf("store: summary message %q not found", id)
	}
	return msgs[0], nil
}

// trimToExchangeBoundary drops leading rows that would start the window
// mid-exchange: tool rows whose assistant call is outside the window,
// and an assistant row carrying tool_calls whose results are outside.
func trimToExchangeBoundary(rows []Message) []Message {
	for len(rows) > 0 {
		first := rows[0]
		switch {
		case first.Role == "tool":
			// Its assistant intent row is outside — drop the orphan.
			rows = rows[1:]
		case first.Role == "assistant" && hasToolCalls(first.ToolCalls):
			// Intent row retained but its tool results are outside the
			// window (next row is not its tool result) — drop the group head.
			if len(rows) < 2 || rows[1].Role != "tool" {
				rows = rows[1:]
				continue
			}
			return rows
		default:
			return rows
		}
	}
	return rows
}

// completeExchanges filters interrupted or orphaned calls at the join
// between the protected prefix and the recent window. Script events have
// their own durable rows and never form part of the provider exchange.
func completeExchanges(rows []Message) []Message {
	out := rows[:0]
	for i := 0; i < len(rows); i++ {
		intent := rows[i]
		if intent.Role == "tool" || intent.Role == "summary" {
			continue
		}
		if intent.Role != "assistant" || !hasToolCalls(intent.ToolCalls) {
			out = append(out, intent)
			continue
		}
		var calls []struct {
			ID string `json:"id"`
		}
		err := json.Unmarshal([]byte(intent.ToolCalls), &calls)
		pending := map[string]bool{}
		for _, call := range calls {
			pending[call.ID] = true
		}
		start := len(out)
		out = append(out, intent)
		for i+1 < len(rows) && rows[i+1].Role == "tool" {
			i++
			result := rows[i]
			if result.ToolCallID != "" && pending[result.ToolCallID] {
				out = append(out, result)
				delete(pending, result.ToolCallID)
			}
		}
		if err != nil || len(pending) > 0 || len(out)-start-1 != len(calls) {
			out = out[:start]
			if intent.Content != "" {
				intent.ToolCalls = ""
				intent.ResponseReplay = ""
				out = append(out, intent)
			}
		}
	}
	return out
}

// hasToolCalls reports whether a row's tool_calls JSON names at least
// one call; the literal "[]" (an engine answer row marked as a non-final
// intent, e.g. a nudged narrated answer) carries none.
func hasToolCalls(raw string) bool {
	if raw == "" {
		return false
	}
	var calls []json.RawMessage
	if json.Unmarshal([]byte(raw), &calls) != nil {
		return true // unparseable but non-empty: treat as an intent (status quo)
	}
	return len(calls) > 0
}
