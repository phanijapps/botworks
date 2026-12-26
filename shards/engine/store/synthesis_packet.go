package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"zbot/zh/domain"
)

// ErrSynthesisUnavailable covers missing, stale, denied or empty evidence.
var ErrSynthesisUnavailable = errors.New("synthesis: approved evidence unavailable")

// ErrSynthesisContextLimit refuses to silently cut user instructions or evidence.
var ErrSynthesisContextLimit = errors.New("synthesis: exact instructions or evidence exceed the safe reconstruction limit; start a narrower research session")

// ErrSynthesisEncoding avoids replacing bytes when serializing model input.
var ErrSynthesisEncoding = errors.New("synthesis: saved instructions or evidence contain unsupported text encoding and cannot be preserved exactly")

const synthesisPacketMaxBytes = 32 * 1024 * 1024
const synthesisPacketMaxRows = 10000

// SynthesisEvidence is a bounded post-hook-approved result, not verified fact.
type SynthesisEvidence struct {
	ID, Tool, Text string
	FetchedAt      time.Time                    `json:"-"`
	Reusable       bool                         `json:"-"`
	NativeRef      *NativeFetchHistoryReference `json:"-"`
}

// SourceReuseTTL matches the session-local source index's freshness window.
const SourceReuseTTL = domain.SourceReuseTTL

// FreshSource requires explicit host-observed reuse eligibility and age.
func (e SynthesisEvidence) FreshSource(now time.Time) bool {
	return e.Reusable && !e.FetchedAt.IsZero() && !e.FetchedAt.After(now) && now.Sub(e.FetchedAt) < SourceReuseTTL
}

// SynthesisGap is an unverified criterion from the source attempt's plan.
type SynthesisGap struct {
	Criterion string `json:"criterion"`
	Status    string `json:"status"`
}

// SynthesisInstruction preserves a user message and its role in the attempt.
type SynthesisInstruction struct {
	Text                string `json:"text"`
	MatchesOriginalGoal bool   `json:"matches_original_goal,omitempty"`
	CurrentGoal         bool   `json:"current_goal,omitempty"`
}

// SynthesisPacket is confined to one recorded failed goal attempt.
type SynthesisPacket struct {
	Attempt           GoalAttempt
	Goal              string
	OriginalGoal      string
	OriginalGoalKnown bool
	Instructions      []SynthesisInstruction
	Agent             string
	Evidence          []SynthesisEvidence
	Gaps              []SynthesisGap
	Truncated         bool
}

// BuildSynthesisPacket selects only approved projections from the original
// execution and sequence range. Raw audit rows and child transcripts never
// enter the packet; ward files require a separate approved snapshot mechanism.
func (s *Store) BuildSynthesisPacket(ctx context.Context, sessionID, attemptID string) (SynthesisPacket, error) {
	var packet SynthesisPacket
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return packet, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	a := &packet.Attempt
	err = tx.QueryRowContext(ctx, `SELECT a.id, a.session_id, a.execution_id, a.goal_message_id, a.provider, a.model, a.status, a.start_seq, COALESCE(a.end_seq,0), p.fingerprint, COALESCE(l.restricted,1) FROM goal_attempts a JOIN goal_attempt_providers p ON p.attempt_id = a.id LEFT JOIN goal_attempt_locality l ON l.attempt_id = a.id WHERE a.id = ? AND a.session_id = ? AND a.status IN ('failed','partial') AND a.end_seq IS NOT NULL AND a.rowid = (SELECT MAX(rowid) FROM goal_attempts WHERE session_id = a.session_id)`, attemptID, sessionID).Scan(&a.ID, &a.SessionID, &a.ExecutionID, &a.GoalMessageID, &a.Provider, &a.Model, &a.Status, &a.StartSeq, &a.EndSeq, &a.ProviderFingerprint, &a.Local)
	if errors.Is(err, sql.ErrNoRows) {
		return packet, ErrSynthesisUnavailable
	}
	if err != nil {
		return packet, fmt.Errorf("store: synthesis attempt: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(agent,'') FROM messages WHERE id = ? AND session_id = ? AND execution_id = ? AND seq = ? AND role = 'user'`, a.GoalMessageID, sessionID, a.ExecutionID, a.StartSeq).Scan(&packet.Agent); err != nil {
		return packet, ErrSynthesisUnavailable
	}
	var original sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(goal AS BLOB))<=? THEN goal END FROM research_intents WHERE session_id=? AND analysis_availability!='ambiguous'`, synthesisPacketMaxBytes, sessionID).Scan(&original)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SynthesisPacket{}, err
	}
	if err == nil && !original.Valid {
		return SynthesisPacket{}, ErrSynthesisContextLimit
	}
	if original.Valid {
		if !utf8.ValidString(original.String) {
			return SynthesisPacket{}, ErrSynthesisEncoding
		}
		packet.OriginalGoal = original.String
		packet.OriginalGoalKnown = true
	}
	instructionRows, err := tx.QueryContext(ctx, `SELECT seq, CASE WHEN length(CAST(content AS BLOB))<=? THEN content END FROM messages WHERE session_id=? AND execution_id=? AND role='user' AND seq<=? ORDER BY seq LIMIT ?`, synthesisPacketMaxBytes, sessionID, a.ExecutionID, a.EndSeq, synthesisPacketMaxRows+1)
	if err != nil {
		return SynthesisPacket{}, fmt.Errorf("store: synthesis instructions: %w", err)
	}
	used := 0
	originalMatched := false
	currentMatched := false
	for instructionRows.Next() {
		var instruction sql.NullString
		var seq int64
		if err = instructionRows.Scan(&seq, &instruction); err != nil {
			_ = instructionRows.Close()
			return SynthesisPacket{}, err
		}
		if !instruction.Valid || len(packet.Instructions) >= synthesisPacketMaxRows || len(instruction.String) > synthesisPacketMaxBytes-used {
			_ = instructionRows.Close()
			return SynthesisPacket{}, ErrSynthesisContextLimit
		}
		if !utf8.ValidString(instruction.String) {
			_ = instructionRows.Close()
			return SynthesisPacket{}, ErrSynthesisEncoding
		}
		used += len(instruction.String)
		isOriginal := !originalMatched && packet.OriginalGoal != "" && instruction.String == packet.OriginalGoal
		originalMatched = originalMatched || isOriginal
		isCurrent := seq == a.StartSeq
		if isCurrent {
			packet.Goal = instruction.String
		}
		currentMatched = currentMatched || isCurrent
		packet.Instructions = append(packet.Instructions, SynthesisInstruction{Text: instruction.String, MatchesOriginalGoal: isOriginal, CurrentGoal: isCurrent})
	}
	err = instructionRows.Err()
	_ = instructionRows.Close()
	if err != nil {
		return SynthesisPacket{}, err
	}
	if !currentMatched {
		return SynthesisPacket{}, ErrSynthesisUnavailable
	}
	if !originalMatched {
		used += len(packet.OriginalGoal)
	}
	if used > synthesisPacketMaxBytes {
		return SynthesisPacket{}, ErrSynthesisContextLimit
	}
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(m.id AS BLOB))<=512 THEN m.id ELSE '' END, CASE WHEN length(CAST(COALESCE(m.tool_name,'') AS BLOB))<=256 THEN COALESCE(m.tool_name,'') ELSE '' END, CASE WHEN (COALESCE(v.readable,0)=1 OR substr(COALESCE(m.tool_name,''),1,9)='delegate_') AND length(CAST(COALESCE(v.view,'') AS BLOB))<=? THEN COALESCE(v.view,'') ELSE '' END, CASE WHEN (COALESCE(v.readable,0)=1 OR substr(COALESCE(m.tool_name,''),1,9)='delegate_') AND length(CAST(COALESCE(v.view,'') AS BLOB))>? THEN 1 ELSE 0 END, COALESCE(v.readable,0), r.fetched_at, r.reusable FROM messages m LEFT JOIN delegation_result_views v ON v.message_id = m.id LEFT JOIN source_reuse_metadata r ON r.message_id = m.id WHERE m.session_id = ? AND m.execution_id = ? AND m.seq > ? AND m.seq <= ? AND m.role = 'tool' ORDER BY m.seq LIMIT ?`, synthesisPacketMaxBytes, synthesisPacketMaxBytes, sessionID, a.ExecutionID, a.StartSeq, a.EndSeq, synthesisPacketMaxRows+1)
	if err != nil {
		return packet, fmt.Errorf("store: synthesis evidence: %w", err)
	}
	defer func() { _ = rows.Close() }()
	const maxItems = 128
	count := 0
	for rows.Next() {
		var item SynthesisEvidence
		var readable int
		var oversized bool
		var fetched sql.NullString
		var reusable sql.NullInt64
		if err := rows.Scan(&item.ID, &item.Tool, &item.Text, &oversized, &readable, &fetched, &reusable); err != nil {
			return SynthesisPacket{}, err
		}
		count++
		if count > synthesisPacketMaxRows || oversized || item.ID == "" || item.Tool == "" {
			return SynthesisPacket{}, ErrSynthesisContextLimit
		}
		if fetched.Valid && reusable.Valid {
			if parsed, err := time.Parse(time.RFC3339Nano, fetched.String); err == nil {
				item.FetchedAt, item.Reusable = parsed, reusable.Int64 != 0
			}
		}
		if !approvedSynthesisView(item.Tool, item.Text, readable != 0) {
			// Control receipts do not represent source evidence. All other
			// omissions may be evidence gaps, without revealing their contents.
			if item.Tool != "karta_plan_step" && item.Tool != "karta_plan_update" && item.Tool != "karta_request_synthesis" {
				packet.Truncated = true
			}
			continue
		}
		if len(packet.Evidence) >= maxItems || len(item.Text) > synthesisPacketMaxBytes-used {
			return SynthesisPacket{}, ErrSynthesisContextLimit
		}
		used += len(item.Text)
		packet.Evidence = append(packet.Evidence, item)
	}
	if err := rows.Err(); err != nil {
		return SynthesisPacket{}, err
	}
	if err := rows.Close(); err != nil {
		return SynthesisPacket{}, err
	}
	if len(packet.Evidence) == 0 {
		return SynthesisPacket{}, ErrSynthesisUnavailable
	}
	// The legacy projection and freshness metadata alone cannot prove a
	// concrete host fetch. Preserve a validated receipt when one exists;
	// policy rejects old results that have no such receipt.
	refs, err := nativeFetchSnapshotForAttempt(ctx, tx, sessionID, a.ExecutionID, attemptID)
	if err != nil {
		return SynthesisPacket{}, fmt.Errorf("store: synthesis source provenance: %w", err)
	}
	byID := make(map[string]NativeFetchHistoryReference, len(refs))
	for _, ref := range refs {
		byID[ref.MessageID] = ref
	}
	for i := range packet.Evidence {
		item := &packet.Evidence[i]
		if ref, ok := byID[item.ID]; ok && ref.AttemptID == attemptID && item.Tool == "karta_fetch_url" {
			item.NativeRef = &ref
		}
	}
	var payload string
	var boundedPayload sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(payload AS BLOB))<=? THEN payload END FROM timeline_events WHERE session_id = ? AND execution_id = ? AND kind = 'goal_progress' AND json_valid(payload) AND json_extract(payload, '$.goal_progress.attempt_id') = ? ORDER BY rowid DESC LIMIT 1`, synthesisPacketMaxBytes, sessionID, a.ExecutionID, attemptID).Scan(&boundedPayload)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SynthesisPacket{}, err
	}
	if err == nil {
		if !boundedPayload.Valid {
			return SynthesisPacket{}, ErrSynthesisContextLimit
		}
		payload = boundedPayload.String
		var event struct {
			Progress *domain.GoalProgress `json:"goal_progress"`
		}
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			return SynthesisPacket{}, err
		}
		if event.Progress != nil {
			for _, requirement := range event.Progress.Unresolved {
				if len(packet.Gaps) >= 16 {
					packet.Truncated = true
					break
				}
				criterion := clipUTF8(requirement.Criterion, 512)
				if criterion != requirement.Criterion {
					packet.Truncated = true
				}
				packet.Gaps = append(packet.Gaps, SynthesisGap{Criterion: criterion, Status: requirement.Status})
			}
			packet.Truncated = packet.Truncated || event.Progress.Truncated
		}
	}
	if err = tx.Commit(); err != nil {
		return SynthesisPacket{}, err
	}
	return packet, nil
}

func approvedSynthesisView(tool, view string, readable bool) bool {
	if strings.TrimSpace(view) == "" || strings.HasPrefix(view, "error:") {
		return false
	}
	if strings.HasPrefix(tool, "delegate_") {
		var handoff struct {
			Outcome string `json:"outcome"`
		}
		return json.Unmarshal([]byte(view), &handoff) == nil && (handoff.Outcome == "SUCCEEDED" || handoff.Outcome == "UNVERIFIED")
	}
	return readable && !strings.HasPrefix(tool, "karta_") || (readable && tool == "karta_fetch_url")
}

func clipUTF8(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}
