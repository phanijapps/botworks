package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"zbot/daemon/server/apigen"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// SynthesisService executes an explicit recovery without research tools.
type SynthesisService interface {
	Start(context.Context, string, string, string) (string, <-chan domain.TimelineEvent, error)
	Cancel(string) bool
	ActiveSessions() []string
	CanReuse(string, string, []store.SynthesisEvidence) error
}

// RetrySynthesis starts a separate synthesis attempt after session admission.
func (s *Server) RetrySynthesis(w http.ResponseWriter, r *http.Request, sessionID apigen.SessionId) {
	if s.synthesis == nil || s.chat == nil || s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "synthesis recovery is not available")
		return
	}
	var req apigen.SynthesisRetryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if strings.TrimSpace(req.SourceAttemptId) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "source attempt is required")
		return
	}
	release, ok := s.chat.TrySessionLease(sessionID)
	if !ok {
		writeError(w, http.StatusConflict, "session_busy", "wait for the current work to finish")
		return
	}
	session, err := s.db.Session(sessionID)
	if err != nil {
		release()
		writeError(w, http.StatusInternalServerError, "internal", "could not read session")
		return
	}
	if session == nil {
		release()
		writeError(w, http.StatusNotFound, "not_found", "no such session")
		return
	}
	model := ""
	if req.Model != nil {
		model = *req.Model
	}
	execID, events, err := s.synthesis.Start(r.Context(), sessionID, req.SourceAttemptId, model)
	if err != nil {
		release()
		if errors.Is(err, store.ErrSynthesisUnavailable) {
			writeError(w, http.StatusConflict, "evidence_unavailable", "approved evidence is unavailable for that attempt")
			return
		}
		writeError(w, http.StatusBadRequest, "synthesis_unavailable", err.Error())
		return
	}
	go func() {
		defer release()
		for range events {
		}
	}()
	writeJSON(w, http.StatusCreated, apigen.SynthesisRetryStarted{ExecutionId: execID, SourceAttemptId: req.SourceAttemptId})
}
