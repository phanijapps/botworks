package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"unicode/utf8"
)

// ReviewSteering retains an accepted instruction even if it has no transcript
// row. SubmissionProven applies to acceptance and ordering only; StatusProven
// means the recorded observation has an independent host receipt.
type ReviewSteering struct {
	ID               string `json:"submission_id"`
	Text             string `json:"text"`
	Status           string `json:"status"`
	StatusProven     bool   `json:"status_proven"`
	SubmissionProven bool   `json:"submission_proven"`
	AnchorSeq        int64  `json:"anchor_seq,omitempty"`
	Ordinal          int64  `json:"ordinal,omitempty"`
	AttemptID        string `json:"attempt_id,omitempty"`
}

func readReviewSteering(ctx context.Context, db reviewQueryer, sessionID, rootID string, messages []ReviewInstruction, remaining int) ([]ReviewSteering, error) {
	receipts, err := readReviewSteeringReceipts(ctx, db, sessionID, rootID)
	if err != nil {
		return nil, err
	}
	outcomes, err := readReviewSteeringOutcomes(ctx, db, sessionID, rootID, receipts)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN length(CAST(payload AS BLOB))<=? THEN payload END FROM timeline_events WHERE session_id=? AND execution_id=? AND CASE WHEN json_valid(payload) THEN json_type(payload,'$.steering') IS NOT NULL ELSE instr(payload, '"steering"')>0 END ORDER BY rowid LIMIT ?`, reviewInstructionMaxBytes, sessionID, rootID, reviewInstructionMaxRows*3+1)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ReviewSteering
	indices := make(map[string]int)
	messageText := make(map[string]string, len(messages))
	for _, message := range messages {
		messageText[message.ID] = message.Text
	}
	count := 0
	for rows.Next() {
		count++
		var raw sql.NullString
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if count > reviewInstructionMaxRows*2 || !raw.Valid || !utf8.ValidString(raw.String) {
			return nil, ErrIncompleteGoalEvidence
		}
		var event struct {
			ID       string `json:"id"`
			Steering *struct {
				ID     string `json:"submission_id"`
				Text   string `json:"text"`
				Status string `json:"status"`
			} `json:"steering"`
		}
		if json.Unmarshal([]byte(raw.String), &event) != nil || event.Steering == nil || event.Steering.ID == "" || len(event.Steering.ID) > 512 {
			return nil, ErrIncompleteGoalEvidence
		}
		s := event.Steering
		if s.Status == "queued" {
			if _, exists := indices[s.ID]; exists || event.ID != s.ID || s.Text == "" || len(out) >= reviewInstructionMaxRows || len(s.Text) > remaining {
				return nil, ErrIncompleteGoalEvidence
			}
			if text, exists := messageText[s.ID]; exists && text != s.Text {
				return nil, ErrIncompleteGoalEvidence
			}
			remaining -= len(s.Text)
			indices[s.ID] = len(out)
			item := ReviewSteering{ID: s.ID, Text: s.Text, Status: s.Status}
			if receipt, ok := receipts[s.ID]; ok {
				item.SubmissionProven, item.AnchorSeq, item.Ordinal, item.AttemptID = receipt.proven, receipt.anchor, receipt.ordinal, receipt.attempt
				delete(receipts, s.ID)
			}
			out = append(out, item)
			continue
		}
		index, ok := indices[s.ID]
		if !ok || s.Text != "" {
			return nil, ErrIncompleteGoalEvidence
		}
		// queued → dispatched (in flight) → one terminal outcome. undelivered
		// follows queued only; a second terminal outcome is incomplete.
		switch s.Status {
		case "dispatched", "undelivered":
			if out[index].Status != "queued" {
				return nil, ErrIncompleteGoalEvidence
			}
		case "confirmed", "unknown":
			if out[index].Status != "queued" && out[index].Status != "dispatched" {
				return nil, ErrIncompleteGoalEvidence
			}
		default:
			return nil, ErrIncompleteGoalEvidence
		}
		if s.Status == "dispatched" || s.Status == "confirmed" || s.Status == "unknown" {
			if text, exists := messageText[s.ID]; !exists || text != out[index].Text {
				return nil, ErrIncompleteGoalEvidence
			}
		}
		// Each outcome event must match the next independent receipt in
		// sequence; a receipt for a different event is tampering or a gap.
		// The receipt tracks the latest outcome, so an in-flight dispatched
		// event leaves a receipt that belongs to a later terminal event alone
		// (a legacy dispatched event carries its own receipt and consumes it).
		out[index].StatusProven = false
		if pending := outcomes[s.ID]; len(pending) > 0 {
			if pending[0].eventID == event.ID && pending[0].status == s.Status {
				out[index].StatusProven = true
				if pending = pending[1:]; len(pending) > 0 {
					outcomes[s.ID] = pending
				} else {
					delete(outcomes, s.ID)
				}
			} else if s.Status != "dispatched" {
				return nil, ErrIncompleteGoalEvidence
			}
		}
		out[index].Status = s.Status
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(receipts) != 0 || len(outcomes) != 0 {
		return nil, ErrIncompleteGoalEvidence
	}
	return out, nil
}
