package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"

	"zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

type steeringWithdrawal interface {
	WithdrawSteering(context.Context, string, string) (bool, error)
}

// WithdrawSteering removes a not-yet-delivered text instruction.
func (s *Server) WithdrawSteering(w http.ResponseWriter, r *http.Request, sessionID apigen.SessionId, submissionID apigen.Id) {
	engine, ok := s.engine.(steeringWithdrawal)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "steering withdrawal is unavailable")
		return
	}
	withdrawn, err := engine.WithdrawSteering(r.Context(), sessionID, submissionID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "could not record the withdrawal")
		return
	}
	if !withdrawn {
		writeError(w, http.StatusConflict, "not_queued", "this instruction is no longer eligible for withdrawal")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SaveSessionOutput saves the exact stored result using the product's ward writer.
func (s *Server) SaveSessionOutput(w http.ResponseWriter, r *http.Request, sessionID apigen.SessionId, messageID apigen.Id) {
	writer, ok := s.wards.(domain.WardResultWriter)
	if !ok || s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "ward result storage is unavailable")
		return
	}
	_, release := s.wardMutation(w)
	if release == nil {
		return
	}
	defer release()
	result, ward, err := s.db.SavedSurface(r.Context(), sessionID, messageID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "result not found in this conversation")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "result could not be read")
		return
	}
	if ward == "" {
		writeError(w, http.StatusConflict, "ward_required", "this conversation has no ward")
		return
	}
	path, err := writer.SaveWardResult(r.Context(), ward, messageID, []byte(result))
	if errors.Is(err, os.ErrExist) {
		writeError(w, http.StatusConflict, "file_exists", "an existing ward file differs from this result")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "result could not be saved in the ward")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Path string `json:"path"`
	}{path})
}
