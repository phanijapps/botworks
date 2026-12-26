package server

import (
	"errors"
	"net/http"

	"zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

// GetManagedJob reads a job in the current session's authorized scope.
func (s *Server) GetManagedJob(w http.ResponseWriter, _ *http.Request, sessionID apigen.SessionId, jobID apigen.Id) {
	s.managedJob(w, string(sessionID), string(jobID), false)
}

// CancelManagedJob requests cancellation without claiming the process exited.
func (s *Server) CancelManagedJob(w http.ResponseWriter, r *http.Request, sessionID apigen.SessionId, jobID apigen.Id) {
	var body *apigen.CancelManagedJobJSONBody
	if decodeJSON(w, r, &body) != nil {
		return
	}
	if body == nil || len(*body) != 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "An empty JSON object is required.")
		return
	}
	s.managedJob(w, string(sessionID), string(jobID), true)
}

func (s *Server) managedJob(w http.ResponseWriter, sessionID, jobID string, cancel bool) {
	w.Header().Set("Cache-Control", "no-store")
	service, ok := s.engine.(domain.ManagedJobs)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Managed jobs unavailable.")
		return
	}
	job, err := service.ManagedJob(sessionID, jobID, cancel)
	if errors.Is(err, domain.ErrJobUnavailable) {
		writeError(w, http.StatusNotFound, "not_found", "No such job.")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Managed jobs unavailable.")
		return
	}
	writeJSON(w, http.StatusOK, apigen.ManagedJob{Id: job.ID, ExecutionId: job.ExecutionID, Status: apigen.ManagedJobStatus(job.Status), Sequence: job.Sequence, ElapsedMs: job.ElapsedMS, OutputBytes: job.OutputBytes})
}

func (s *Server) canReadJob(sessionID string, job *domain.ManagedJob) bool {
	if job == nil {
		return false
	}
	service, ok := s.engine.(domain.ManagedJobs)
	if !ok {
		return false
	}
	current, err := service.ManagedJob(sessionID, job.ID, false)
	return err == nil && current.ExecutionID == job.ExecutionID && current.Sequence >= job.Sequence
}
