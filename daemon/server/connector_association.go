package server

import (
	"net/http"
	"zbot/daemon/server/apigen"
)

// GetConnectorAppAssociation exposes available launches for account registration.
func (s *Server) GetConnectorAppAssociation(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	view, err := s.connectorLifecycle.AppAssociation(r.Context(), id)
	writeConnectorLifecycle(w, view, err)
}

// CreateConnectorConnection registers an explicitly selected account without worker authority.
func (s *Server) CreateConnectorConnection(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	var input apigen.ConnectorConnectionRegistration
	if !s.authorizeConnectorOperator(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	view, err := s.connectorLifecycle.CreateConnection(r.Context(), id, input)
	writeConnectorLifecycle(w, view, err)
}

// GetConnectorAssociation reads the current assignment and blockers.
func (s *Server) GetConnectorAssociation(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	view, err := s.connectorLifecycle.Association(r.Context(), id)
	writeConnectorLifecycle(w, view, err)
}

// PreviewConnectorAssociation validates a proposed assignment.
func (s *Server) PreviewConnectorAssociation(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	var input apigen.ConnectorAssociationEdit
	if !s.authorizeConnectorOperator(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	view, err := s.connectorLifecycle.PreviewAssociation(r.Context(), id, input)
	writeConnectorLifecycle(w, view, err)
}

// ApplyConnectorAssociation commits a reviewed stopped-account assignment.
func (s *Server) ApplyConnectorAssociation(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	var input apigen.ConnectorAssociationEdit
	if !s.authorizeConnectorOperator(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	view, err := s.connectorLifecycle.ApplyAssociation(r.Context(), id, input)
	writeConnectorLifecycle(w, view, err)
}
