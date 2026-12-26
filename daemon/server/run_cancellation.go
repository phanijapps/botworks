package server

import (
	"net/http"
	"time"

	"zbot/daemon/server/apigen"
	zbotstore "zbot/engine/einohand/lib/store"
)

// runCancellation is the optional engine capability for guarded cancellation.
type runCancellation interface {
	CancellableRunID(sessionID string) string
	CancelRun(sessionID, attemptID string) bool
}

// CancelSession stops a session's active run.
func (s *Server) CancelSession(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId, params apigen.CancelSessionParams) {
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "engine not wired")
		return
	}
	if params.RunId != nil {
		if *params.RunId == "" || len(*params.RunId) > 128 {
			writeError(w, http.StatusBadRequest, "invalid_request", "Invalid run ID.")
			return
		}
		owner, ok := s.engine.(runCancellation)
		if !ok || !owner.CancelRun(string(sessionId), *params.RunId) {
			writeError(w, http.StatusConflict, "stale_run", "This run is no longer cancellable.")
			return
		}
	} else if err := s.engine.Cancel(r.Context(), string(sessionId)); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, apigen.Session{
		Id: sessionId, Status: apigen.SessionStatusCancelled,
		IsWarden:  zbotstore.IsWardenID(string(sessionId)),
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	})
}
