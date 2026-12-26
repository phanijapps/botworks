package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"
)

// MessagePage is one bounded page of an approved message.
type MessagePage struct {
	ID         string `json:"id"`
	Role       string `json:"role"`
	Content    string `json:"content"`
	NextOffset int    `json:"next_offset,omitempty"`
	// CallID is the provider tool-call ID this result answers (tool rows).
	CallID string `json:"call_id,omitempty"`
	// CounterpartID is the approved matching call/result row, when one
	// exists and the caller may read it.
	CounterpartID string `json:"counterpart_id,omitempty"`
}

// MessagePageBytes is the page cap for get_message_by_id. UTF-8 safe.
const MessagePageBytes = 4096

// ErrMessageUnreadable is returned for a foreign, denied, unknown, or
// unapproved message ID. It carries no metadata about the target.
var ErrMessageUnreadable = errors.New("store: message not readable")

// ReadApprovedMessage returns one UTF-8-safe page of the APPROVED
// model-visible projection of a message, for a caller in the same session.
//
// Authorization: the caller must be in the message's session. A child may
// read only its own execution's messages; the orchestrator (callerExec ""
// or any execution at depth 0 passed as orchestrator=true) may read any
// message in the session. Tool results are readable only through an
// approved projection (delegation_result_views row with readable=1); a
// missing or unreadable projection never falls back to the raw audit row.
// User and assistant rows need no projection — they were never redacted.
func (s *Store) ReadApprovedMessage(ctx context.Context, sessionID, callerExec string, orchestrator bool, id string, offset int) (MessagePage, error) {
	if offset < 0 {
		return MessagePage{}, ErrMessageUnreadable
	}
	var role, content, execID, callID, toolCalls, counterpart string
	err := s.db.QueryRowContext(ctx, `
SELECT m.role, m.content, m.execution_id, COALESCE(m.tool_call_id,''), COALESCE(m.tool_calls,''), m.id
FROM messages m WHERE m.id = ? AND m.session_id = ?`, id, sessionID).
		Scan(&role, &content, &execID, &callID, &toolCalls, &counterpart)
	if errors.Is(err, sql.ErrNoRows) {
		return MessagePage{}, ErrMessageUnreadable
	}
	if err != nil {
		return MessagePage{}, fmt.Errorf("store: read message: %w", err)
	}
	// Scope: a caller reads rows of its own execution. Across executions,
	// ONLY an approved projection (a tool result with a readable view) is
	// readable, and only by the orchestrator — never another execution's
	// user/assistant/system rows, which are that agent's private history.
	// The orchestrator's own execution is the session root: callerExec ""
	// means "the root". Root rows are its own; any other execution's rows
	// are cross-execution and governed by the rule above.
	own := execID == callerExec || (orchestrator && callerExec == "" && isRootExec(s.db, id))
	if !own {
		if !orchestrator || role != "tool" {
			return MessagePage{}, ErrMessageUnreadable
		}
	}
	// System instructions are never readable by ID: they are policy, not
	// history, and a model must not be able to quote them back as data.
	if role == "system" {
		return MessagePage{}, ErrMessageUnreadable
	}
	page := MessagePage{ID: id, Role: role}
	switch role {
	case "tool":
		// Only an approved projection is readable; raw audit never is.
		var view string
		err := s.db.QueryRowContext(ctx, `SELECT view FROM delegation_result_views WHERE message_id = ? AND readable = 1`, id).Scan(&view)
		if errors.Is(err, sql.ErrNoRows) {
			return MessagePage{}, ErrMessageUnreadable
		}
		if err != nil {
			return MessagePage{}, fmt.Errorf("store: read message view: %w", err)
		}
		content = view
		page.CallID = callID
		// The matching call: the assistant intent row in the same execution
		// whose tool_calls carry this call ID. Returned only when readable.
		if callID != "" {
			var intentID string
			if err := s.db.QueryRowContext(ctx, `
SELECT id FROM messages WHERE session_id = ? AND execution_id = ? AND role = 'assistant' AND tool_calls LIKE ? LIMIT 1`,
				sessionID, execID, `%"`+callID+`"%`).Scan(&intentID); err == nil {
				page.CounterpartID = intentID
			}
		}
	case "user", "assistant", "summary":
		if role == "assistant" && callID == "" && toolCalls != "" && toolCalls != "[]" {
			// An assistant intent row: surface its first result as the
			// counterpart when that result has an approved projection.
			var first string
			if err := s.db.QueryRowContext(ctx, `
SELECT m.id FROM messages m JOIN delegation_result_views v ON v.message_id = m.id AND v.readable = 1
WHERE m.session_id = ? AND m.execution_id = ? AND m.role = 'tool' AND m.tool_call_id IN (SELECT value FROM json_each(?)) LIMIT 1`,
				sessionID, execID, extractCallIDs(toolCalls)).Scan(&first); err == nil {
				page.CounterpartID = first
			}
		}
	default:
		return MessagePage{}, ErrMessageUnreadable
	}
	page.Content, page.NextOffset = pageUTF8(content, offset, MessagePageBytes)
	return page, nil
}

// isRootExec reports whether a message belongs to the session's root
// execution (parent_id IS NULL) — the orchestrator's own rows.
func isRootExec(db *sql.DB, id string) bool {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM messages m JOIN executions e ON e.id = m.execution_id
		WHERE m.id = ? AND e.parent_id IS NULL`, id).Scan(&n); err != nil {
		return false // unreadable on doubt
	}
	return n > 0
}

// pageUTF8 returns up to limit bytes of s from offset without splitting a
// rune, and the next offset (0 when the end of s is reached).
func pageUTF8(s string, offset, limit int) (string, int) {
	if offset >= len(s) {
		return "", 0
	}
	// Normalize a start inside a multibyte rune back to its boundary so a
	// caller-supplied offset can never yield invalid UTF-8.
	for offset > 0 && !utf8.RuneStart(s[offset]) {
		offset--
	}
	end := offset + limit
	if end >= len(s) {
		return s[offset:], 0
	}
	for end > offset && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[offset:end], end
}

// extractCallIDs pulls the "id" values out of a tool_calls JSON array. It is
// deliberately tolerant: a malformed array yields no IDs and no counterpart.
func extractCallIDs(toolCalls string) string {
	ids := []map[string]string{}
	if err := json.Unmarshal([]byte(toolCalls), &ids); err != nil {
		return "[]"
	}
	out := make([]string, 0, len(ids))
	for _, m := range ids {
		// Tolerate both the provider shape ("id") and Eino's schema.ToolCall
		// shape ("ID") so an intent row written by either path resolves.
		if id := m["id"]; id != "" {
			out = append(out, id)
		} else if id := m["ID"]; id != "" {
			out = append(out, id)
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}
