package chat

import (
	"context"
	"encoding/json"
	"time"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// emitEvent persists a session timeline event BEFORE volatile publish.
// emitEvent persists a session timeline event and (F-15, pinned by
// characterization tests) publishes ONLY on successful persistence — the
// OPPOSITE of the engine adapter's emit, which publishes despite append
// failure. Bus publish errors (e.g. ErrClosed on a closed bus) are
// swallowed; durability is never lost. Policy follow-up:
// backend-engine-run-ownership.
func (s *Service) emitEvent(m store.Message, execID, toolName string) {
	kind := "session"
	payload := map[string]any{"role": m.Role, "content": m.Content, "message_id": m.ID, "seq": m.Seq}
	if toolName != "" {
		payload["tool"] = toolName
	}
	payloadJSON, _ := json.Marshal(payload)
	evt := store.Event{ID: s.idGen(), SessionID: m.SessionID, ExecutionID: execID, Kind: kind, Payload: string(payloadJSON)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		// The stored identity rides the live frame (web-replay-parity): an
		// empty id would defeat every client's repeat-by-id dedupe.
		_ = s.bus.Publish(context.Background(), domain.TimelineEvent{ID: evt.ID, SessionID: m.SessionID, ExecutionID: execID, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.TimelineEventKind(kind), Text: m.Content}) // ctx-ok: F-15 fire-and-forget emit
	}
}

// emitToolEvent is emitEvent for tool-call events (same F-15 semantics).
func (s *Service) emitToolEvent(sessionID, execID, name string, result domain.Result) {
	// emitToolEvent persists and publishes canonical `tool_call` frames
	// (live + replay parity with contracts/openapi.yaml).
	tc := &domain.ToolCallPayload{Tool: name, Output: result.Output, Error: errString(result.Err)}
	payload, _ := json.Marshal(map[string]any{"text": name, "agent": "root", "tool_call": tc})
	evt := store.Event{ID: s.idGen(), SessionID: sessionID, ExecutionID: execID, Kind: "tool_call", Payload: string(payload)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		_ = s.bus.Publish(context.Background(), domain.TimelineEvent{ID: evt.ID, SessionID: sessionID, ExecutionID: execID, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.EventToolCall, Text: name, ToolCall: tc}) // ctx-ok: F-15 fire-and-forget emit
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *Service) emitStep(ctx context.Context, sessionID, execID, text string) {
	payload, _ := json.Marshal(map[string]any{"text": text, "agent": "root"})
	evt := store.Event{ID: s.idGen(), SessionID: sessionID, ExecutionID: execID, Kind: string(domain.EventAgentStep), Payload: string(payload)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		_ = s.bus.Publish(context.WithoutCancel(ctx), domain.TimelineEvent{ID: evt.ID, SessionID: sessionID, ExecutionID: execID, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.EventAgentStep, Text: text})
	}
}
