package server

import (
	"net/http"

	"zbot/daemon/server/apigen"
)

// RetrySynthesis answers the contract's documented unavailable response:
// synthesis recovery retired with the legacy eino engine.
func (s *Server) RetrySynthesis(w http.ResponseWriter, _ *http.Request, _ apigen.SessionId) {
	writeError(w, http.StatusServiceUnavailable, "unavailable", "synthesis recovery is not available")
}
