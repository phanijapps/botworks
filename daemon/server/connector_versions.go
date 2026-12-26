package server

import (
	"net/http"
	"zbot/daemon/server/apigen"
)

// ListConnectorVersions lists current and retained package copies.
func (s *Server) ListConnectorVersions(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	view, err := s.connectorLifecycle.Versions(r.Context(), id)
	writeConnectorLifecycle(w, view, err)
}

// ReviewInstalledConnectorVersion stages a retained package without executing it.
func (s *Server) ReviewInstalledConnectorVersion(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId, revision string) {
	var input apigen.ConnectorVersionConfirmation
	if !s.authorizeConnectorOperator(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	view, err := s.connectorLifecycle.ReviewRetainedVersion(r.Context(), id, revision, input.Revision)
	writeConnectorPackage(w, view, err)
}

// RemoveInactiveConnectorVersion removes one explicitly confirmed inactive copy.
func (s *Server) RemoveInactiveConnectorVersion(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId, revision string) {
	var input apigen.ConnectorVersionConfirmation
	if !s.authorizeConnectorOperator(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	view, err := s.connectorLifecycle.RemoveRetainedVersion(r.Context(), id, revision, input.Revision)
	writeConnectorLifecycle(w, view, err)
}
