package server

import (
	"fmt"
	"net/http"
	"time"

	"zbot/daemon/server/apigen"
)

// StreamSessionEvents streams the session's timeline as SSE:
// durable replay first, then live from the bus.
func (s *Server) StreamSessionEvents(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId) {
	// The existence check is the FIRST statement: a writeError after the
	// SSE headers would append JSON to a 200 stream. Same check as the
	// detail endpoint, so an unknown session is a typed 404 here too
	// (contract-parity) — never an open, empty stream.
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "no session store")
		return
	}
	// The store reports a missing row as (nil, nil) — the detail handler's check, verbatim.
	if sess, err := s.db.Session(string(sessionId)); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	} else if sess == nil {
		writeError(w, http.StatusNotFound, "not_found", "no such session")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal", "streaming not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	// Subscribe to live events BEFORE replay (no gap at the seam).
	busSub := s.bus.Subscribe(r.Context(), string(sessionId))
	busCh := busSub.Events()

	// Durable replay, then the boundary frame (web-replay-parity D-W1).
	afterID := ""
	replayed := 0
	for {
		events, err := s.dbSessionEvents(string(sessionId), afterID, 100)
		if err != nil {
			break
		}
		for _, evt := range events {
			writeSSE(w, evt)
			afterID = evt.ID
			replayed++
		}
		if len(events) < 100 {
			break
		}
	}
	writeReplayDone(w, afterID, replayed)
	flusher.Flush()

	// Heartbeat + live tail until disconnect.
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": heartbeat\n\n")
			flusher.Flush()
		case evt := <-busCh:
			live := sseEvent{ID: evt.ID, SessionID: evt.SessionID, Kind: string(evt.Kind), Text: evt.Text, Ward: evt.Ward, Agent: evt.Agent, ExecutionID: evt.ExecutionID, Delegation: evt.Delegation, SessionState: evt.SessionState, ExecutionTelemetry: evt.ExecutionTelemetry, GoalPlan: evt.GoalPlan, GoalProgress: evt.GoalProgress, EvidenceReview: evt.EvidenceReview, Steering: evt.Steering, Timestamp: evt.Timestamp}
			if isAnalysisKind(evt.Kind) {
				live.Intent = evt.IntentAnalysis
			}
			writeSSE(w, live)
			flusher.Flush()
		}
	}
}
