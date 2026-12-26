package server

import (
	"net/http"

	"zbot/daemon/server/apigen"
)

// SetConnectorStartupPolicy changes only the local durable startup preference.
func (s *Server) SetConnectorStartupPolicy(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	var input apigen.ConnectorStartupPolicy
	if !s.authorizeConnectorOperator(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	err := s.connectorLifecycle.SetStartupPolicy(r.Context(), id, input)
	s.writeActivation(w, err)
}

// RetryConnectorStartup starts the exact approved binding without new grants.
func (s *Server) RetryConnectorStartup(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	var input apigen.ConnectorResumeRevision
	if !s.authorizeConnectorOperator(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	err := s.connectorLifecycle.RetryStartup(r.Context(), id, input.Revision)
	s.writeActivation(w, err)
}
