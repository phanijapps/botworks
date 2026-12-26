package server

// The session SSE stream's frame helpers: the event shape, the
// durable-replay row → frame mapping (the pre-run analyst's retired rows
// are skipped, 38c), and the writer.
// Extracted from engine_handlers.go (LOC budget).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"zbot/zh/domain"
)

// sseEvent is one frame of the session stream.
type sseEvent struct {
	Artifact         *domain.ArtifactReceipt
	SurfaceMessageID string `json:"surface_message_id,omitempty"`
	AgentAnswer      *domain.AgentAnswerPreview
	ManagedJob       *domain.ManagedJob
	MemoryRecall     *domain.MemoryRecallContext
	ID               string
	SessionID        string
	Kind             string
	Text             string
	// Timestamp is the event's time (the row's created_at on replay,
	// the event's own time live) — the contract requires it.
	Timestamp time.Time
	// Agent + ExecutionID attribute every frame (replayed or live) to the
	// acting agent and its execution — run-legibility.
	Agent       string
	ExecutionID string
	// ParentID nests a frame under the one it belongs to (a delegated
	// child's frames under their `delegation_started`, 40c): "" at root.
	ParentID string
	// ward_created events.
	Ward *domain.WardEventPayload
	// ToolCall carries the inner tool metadata for tool_call events.
	ToolCall *domain.ToolCallPayload
	// Hook carries the hook decision metadata for hook_decision events.
	Hook *domain.HookDecision
	// Compaction carries the compaction stats for compaction_triggered events.
	Compaction *domain.CompactionStats
	// AlayaToolInvoked carries observability metadata for alaya_tool_invoked events.
	AlayaToolInvoked *domain.AlayaToolInvokedPayload
	// Delegation carries the lifecycle payload for delegation_started /
	// delegation_completed.
	Delegation         *domain.DelegationPayload
	ExecutionTelemetry *domain.ExecutionTelemetry
	GoalPlan           *domain.GoalPlanEvent
	GoalProgress       *domain.GoalProgress
	EvidenceReview     *domain.EvidenceReview
	Steering           *domain.SteeringEvent
	// SessionState carries post/feed/actor metadata for the post_* and
	// follow_granted kinds; never a body.
	SessionState *domain.SessionStatePayload `json:"session_state,omitempty"`
}

// legacyIntentAnalysisKind is the pre-intent-analyst-agent event kind;
// durable rows still carry it.
const legacyIntentAnalysisKind = "intent_analysis"

// isRetiredKind reports whether a stored kind belongs to the pre-run
// analyst's trail — its four `analysis_*` kinds and the legacy
// `intent_analysis` one. Retired (38c): such rows stay in the database
// and are never replayed; the rest of a session's Timeline is.
func isRetiredKind(kind string) bool {
	switch kind {
	case string(domain.EventAnalysisStarted), string(domain.EventAnalysisCompleted), string(domain.EventAnalysisBypassed), string(domain.EventAnalysisFailed), legacyIntentAnalysisKind:
		return true
	}
	return false
}

// writeSSE emits one SSE frame (the kind is the event name).
func writeSSE(w http.ResponseWriter, e sseEvent) {
	body := map[string]any{
		"id": e.ID, "session_id": e.SessionID, "kind": e.Kind, "text": e.Text,
	}
	if e.Artifact != nil {
		body["artifact"] = e.Artifact
	}
	if e.SurfaceMessageID != "" {
		body["surface_message_id"] = e.SurfaceMessageID
	}
	if e.AgentAnswer != nil {
		body["agent_answer"] = e.AgentAnswer
	}
	if e.ManagedJob != nil {
		body["managed_job"] = e.ManagedJob
	}
	if e.MemoryRecall != nil {
		body["memory_recall_context"] = e.MemoryRecall
	}
	if !e.Timestamp.IsZero() {
		body["timestamp"] = e.Timestamp
	}
	if e.Agent != "" {
		body["agent"] = e.Agent
	}
	if e.ExecutionID != "" {
		body["execution_id"] = e.ExecutionID
	}
	if e.ParentID != "" {
		body["parent_id"] = e.ParentID
	}
	if e.Delegation != nil {
		body["delegation"] = e.Delegation
	}
	if e.Ward != nil {
		body["ward"] = e.Ward
	}
	if e.ToolCall != nil {
		body["tool_call"] = e.ToolCall
	}
	if e.Hook != nil {
		body["hook"] = e.Hook
	}
	if e.Compaction != nil {
		body["compaction"] = e.Compaction
	}
	if e.AlayaToolInvoked != nil {
		body["alaya_tool_invoked"] = e.AlayaToolInvoked
	}
	if e.SessionState != nil {
		body["session_state"] = e.SessionState
	}
	if e.ExecutionTelemetry != nil {
		body["execution_telemetry"] = e.ExecutionTelemetry
	}
	if e.GoalPlan != nil {
		body["goal_plan"] = e.GoalPlan
	}
	if e.GoalProgress != nil {
		body["goal_progress"] = e.GoalProgress
	}
	if e.EvidenceReview != nil {
		body["evidence_review"] = e.EvidenceReview
	}
	if e.Steering != nil {
		body["steering"] = e.Steering
	}
	data, _ := json.Marshal(body)
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Kind, data)
}

// replayDone is the control frame the events stream emits ONCE after the
// durable replay and before the live tail (web-replay-parity D-W1): not a
// TimelineEvent — its own SSE event name, so per-kind listeners never see
// it and a client ends its replay mode the moment it arrives.
type replayDone struct {
	Type        string `json:"type"`
	LastEventID string `json:"last_event_id"`
	Count       int    `json:"count"`
}

func writeReplayDone(w http.ResponseWriter, lastID string, count int) {
	data, _ := json.Marshal(replayDone{Type: "replay_done", LastEventID: lastID, Count: count})
	_, _ = fmt.Fprintf(w, "event: replay_done\ndata: %s\n\n", data)
}

// dbSessionEventsPage maps one page of persisted rows to frames, skipping
// the analyst's retired rows (38c): the four `analysis_*` kinds and the
// legacy `intent_analysis` one stay in the database and never reach a
// client. The cursor is the last row READ (delivered or skipped) and
// `more` says the store may hold further rows — a page that is all
// retired rows must not end a replay (the rows after it still replay).
func (s *Server) dbSessionEventsPage(sessionID, afterID string, limit int) (out []sseEvent, cursor string, more bool, err error) {
	storeEvents, err := s.db.Events(sessionID, afterID, limit)
	if err != nil {
		return nil, afterID, false, err
	}
	out = make([]sseEvent, 0, len(storeEvents))
	cursor = afterID // an empty tail page keeps the cursor it was given
	for _, e := range storeEvents {
		cursor = e.ID // every row read advances the cursor, retired ones too
		var payload struct {
			Artifact           *domain.ArtifactReceipt         `json:"artifact"`
			SurfaceMessageID   string                          `json:"surface_message_id"`
			ManagedJob         *domain.ManagedJob              `json:"managed_job"`
			MemoryRecall       *domain.MemoryRecallContext     `json:"memory_recall_context"`
			Text               string                          `json:"text"`
			Agent              string                          `json:"agent"`
			Ward               *domain.WardEventPayload        `json:"ward"`
			ToolCall           *domain.ToolCallPayload         `json:"tool_call"`
			LegacyTool         json.RawMessage                 `json:"tool"`
			LegacyOutput       string                          `json:"output"`
			LegacyError        string                          `json:"error"`
			Hook               *domain.HookDecision            `json:"hook"`
			Compaction         *domain.CompactionStats         `json:"compaction"`
			AlayaToolInvoked   *domain.AlayaToolInvokedPayload `json:"alaya_tool_invoked"`
			Delegation         *domain.DelegationPayload       `json:"delegation"`
			SessionState       *domain.SessionStatePayload     `json:"session_state"`
			ExecutionTelemetry *domain.ExecutionTelemetry      `json:"execution_telemetry"`
			GoalPlan           *domain.GoalPlanEvent           `json:"goal_plan"`
			GoalProgress       *domain.GoalProgress            `json:"goal_progress"`
			EvidenceReview     *domain.EvidenceReview          `json:"evidence_review"`
			Steering           *domain.SteeringEvent           `json:"steering"`
		}
		if isRetiredKind(e.Kind) {
			continue
		}
		_ = json.Unmarshal([]byte(e.Payload), &payload)
		if e.Kind == string(domain.EventManagedJob) && !s.canReadJob(sessionID, payload.ManagedJob) {
			continue
		}
		if payload.ToolCall == nil && len(payload.LegacyTool) > 0 && e.Kind == string(domain.EventToolCall) {
			var obj domain.ToolCallPayload
			if json.Unmarshal(payload.LegacyTool, &obj) == nil && obj.Tool != "" {
				payload.ToolCall = &obj
			} else {
				var name string
				if json.Unmarshal(payload.LegacyTool, &name) == nil && name != "" {
					payload.ToolCall = &domain.ToolCallPayload{Tool: name, Output: payload.LegacyOutput, Error: payload.LegacyError}
				}
			}
			if payload.Text == "" && payload.ToolCall != nil {
				payload.Text = payload.ToolCall.Tool
			}
		}
		kind := e.Kind
		// Attribution: the payload's agent when it carries one, else the
		// execution's agent from the join (rows that predate it).
		agent := payload.Agent
		if agent == "" {
			agent = e.Agent
		}
		ts, _ := time.Parse(time.RFC3339Nano, e.CreatedAt)
		ev := sseEvent{ID: e.ID, SessionID: e.SessionID, Kind: kind, Text: payload.Text, Artifact: payload.Artifact, SurfaceMessageID: payload.SurfaceMessageID, ManagedJob: payload.ManagedJob, MemoryRecall: payload.MemoryRecall, Ward: payload.Ward, ToolCall: payload.ToolCall, Hook: payload.Hook, Compaction: payload.Compaction, AlayaToolInvoked: payload.AlayaToolInvoked, Agent: agent, ExecutionID: e.ExecutionID, ParentID: e.ParentID, Delegation: payload.Delegation, SessionState: payload.SessionState, ExecutionTelemetry: payload.ExecutionTelemetry, GoalPlan: payload.GoalPlan, GoalProgress: payload.GoalProgress, EvidenceReview: payload.EvidenceReview, Steering: payload.Steering, Timestamp: ts}
		out = append(out, ev)
	}
	return out, cursor, len(storeEvents) == limit, nil
}

// dbSessionEvents is one page's frames.
func (s *Server) dbSessionEvents(sessionID, afterID string, limit int) ([]sseEvent, error) {
	out, _, _, err := s.dbSessionEventsPage(sessionID, afterID, limit)
	return out, err
}
