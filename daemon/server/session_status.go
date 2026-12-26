package server

import (
	"time"

	"zbot/daemon/server/apigen"
)

func parseTime(v string) time.Time {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}
	}
	return t
}

// sessionStatusForView reports a partial most-recent root execution without
// turning a missing root row (for an empty session) into an error.
func (s *Server) sessionStatusForView(sessionID string, hasMessages bool) apigen.SessionStatus {
	status := ""
	if s.db != nil {
		status, _, _ = s.db.ExecutionResult("exec-root-" + sessionID) //nolint:errcheck // no root is normal for empty or chat sessions
	}
	return sessionStatus(hasMessages, status)
}
