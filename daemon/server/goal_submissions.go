package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"

	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func drainGoal(events <-chan domain.TimelineEvent, release func()) {
	defer release()
	for range events {
		// The engine has already persisted and published these events.
	}
}

var goalSubmissionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func (s *Server) checkGoalSubmission(w http.ResponseWriter, r *http.Request, id string) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() {
		writeError(w, http.StatusForbidden, "loopback_required", "goal submissions require a loopback connection")
		return false
	}
	if !goalSubmissionID.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid submission ID")
		return false
	}
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "goal submissions require the conversation store")
		return false
	}
	return true
}

// GetGoalSubmission reads one attempt independently of the session's current run.
func (s *Server) GetGoalSubmission(w http.ResponseWriter, r *http.Request, sessionID, submissionID string) {
	if s.checkGoalSubmission(w, r, submissionID) {
		row, err := s.db.ReadGoalSubmission(sessionID, submissionID)
		s.writeGoalSubmission(w, sessionID, submissionID, row, err)
	}
}

// SubmitSessionGoal starts an identified run or returns its prior admission.
func (s *Server) SubmitSessionGoal(w http.ResponseWriter, r *http.Request, sessionID, submissionID string) {
	if !s.checkGoalSubmission(w, r, submissionID) {
		return
	}
	if s.engine == nil || s.chat == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "goal admission is unavailable")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
	var input apigen.GoalSubmissionInput
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&input); err != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_request", "expected one goal submission object")
		return
	}
	if strings.TrimSpace(input.Goal) == "" || len(input.Goal) > 65536 {
		writeError(w, http.StatusBadRequest, "invalid_request", "goal must contain at most 65536 bytes of text")
		return
	}
	model := ""
	if input.Model != nil {
		model = strings.TrimSpace(*input.Model)
	}
	if len(model) > 256 {
		writeError(w, http.StatusBadRequest, "invalid_request", "model is too long")
		return
	}
	budget, err := goalBudget(input.Budget)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	goal := domain.GoalRequest{SessionID: sessionID, Goal: input.Goal, Model: model, Budget: budget}
	row, err := s.admitGoal(context.WithoutCancel(r.Context()), goal, submissionID, goalAdmission{})
	s.writeGoalSubmission(w, sessionID, submissionID, row, err)
}

func (s *Server) writeGoalSubmission(w http.ResponseWriter, sessionID, submissionID string, row *store.GoalSubmission, err error) {
	switch {
	case errors.Is(err, errGoalBusy):
		writeError(w, http.StatusConflict, "session_busy", "the named session is busy")
	case errors.Is(err, errGoalConflict):
		writeError(w, http.StatusConflict, "submission_conflict", "submission ID was used for different input")
	case errors.Is(err, errGoalWrongType):
		writeError(w, http.StatusBadRequest, "invalid_request", "goal submissions require a research session")
	case errors.Is(err, errGoalNormalize):
		writeError(w, http.StatusBadRequest, "invalid_request", "could not normalize the submission")
	case errors.Is(err, errGoalUnavailable):
		writeError(w, http.StatusServiceUnavailable, "unavailable", err.Error())
	case err != nil:
		var admission *goalEngineError
		if errors.As(err, &admission) {
			writeGoalAdmissionError(w, admission.err)
		} else {
			writeError(w, http.StatusServiceUnavailable, "unavailable", "could not read the goal submission")
		}
	case row == nil:
		writeError(w, http.StatusNotFound, "not_found", "no such goal submission")
	default:
		view := apigen.GoalSubmission{SessionId: sessionID, SubmissionId: submissionID, RunId: row.RunID,
			Status: apigen.GoalSubmissionStatus(row.Status), Error: nilStrPtr(row.Error)}
		if row.ResultMessageID != "" {
			view.Result = &struct {
				MessageId apigen.Id `json:"message_id"`
				Text      string    `json:"text"`
			}{MessageId: row.ResultMessageID, Text: row.ResultText}
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, view)
	}
}
