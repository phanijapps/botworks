package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	apigen "zbot/daemon/server/apigen"
	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// runSteering is the optional engine capability for attempt-bound updates.
type runSteering interface {
	SteerRun(ctx context.Context, sessionID, text, attemptID string) (int, error)
}

// SteerSession queues a user message into the session's active run. The
// engine injects it as a user turn before the next model call; the
// response reports the queue depth. A blank message is a 400; an unknown
// session is the engine's typed error (404).
func (s *Server) SteerSession(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId) {
	var input apigen.UserInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 448<<10)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "body must be a UserInput")
		return
	}
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "engine not wired")
		return
	}
	if input.RunId != nil && (*input.RunId == "" || len(*input.RunId) > 128) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Invalid run ID.")
		return
	}
	ctx, valid := s.attachmentSend(w, r.Context(), input.Text, input.AttachmentIds, input.SubmissionId)
	if !valid {
		return
	}
	if send := zbotstore.AttachmentSendFrom(ctx); send.ID != "" {
		_, status, err := s.db.AttachmentRetry(ctx, string(sessionId), send)
		if err != nil {
			s.writeAttachmentError(w, err)
			return
		}
		if status == "accepted" || status == "queued" || status == "unknown" {
			writeJSON(w, http.StatusOK, apigen.SteerResult{Queued: 1})
			return
		}
	}
	var queued int
	var err error
	if input.RunId != nil {
		owner, ok := s.engine.(runSteering)
		if !ok {
			writeError(w, http.StatusConflict, "no_live_run", "This run is no longer available for updates.")
			return
		}
		queued, err = owner.SteerRun(ctx, string(sessionId), input.Text, *input.RunId)
	} else {
		queued, err = s.engine.Steer(ctx, string(sessionId), input.Text)
	}
	if err != nil {
		// No live run is a CONFLICT with the client's belief, not a bad
		// request: guarded clients keep the draft for an explicit new send.
		if errors.Is(err, domain.ErrNoLiveRun) {
			writeError(w, http.StatusConflict, "no_live_run", err.Error())
			return
		}
		if errors.Is(err, zbotstore.ErrAttachmentMissing) || errors.Is(err, zbotstore.ErrAttachmentLimit) || errors.Is(err, zbotstore.ErrAttachmentConflict) {
			s.writeAttachmentError(w, err)
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, apigen.SteerResult{Queued: queued})
}
