package server

import (
	"errors"
	"net/http"

	"zbot/daemon/connectorworker"
	"zbot/daemon/server/apigen"
)

// SetConnectorSetup enables descriptor and credential management on operator routes.
func (s *Server) SetConnectorSetup(setup *connectorworker.Setup) { s.connectorSetup = setup }

// GetConnectorSetup reads a redacted setup view.
func (s *Server) GetConnectorSetup(w http.ResponseWriter, r *http.Request, scope, id apigen.ConnectorWorkerId) {
	if !s.requireConnectorSetup(w, r) {
		return
	}
	reply, err := s.connectorSetup.View(r.Context(), scope, id)
	writeConnectorSetup(w, reply, err)
}

// PutConnectorSetup applies declared ordinary settings.
func (s *Server) PutConnectorSetup(w http.ResponseWriter, r *http.Request, scope, id apigen.ConnectorWorkerId) {
	var input apigen.ConnectorSetupSettings
	if !s.requireConnectorSetup(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	reply, err := s.connectorSetup.SaveValues(r.Context(), scope, id, input)
	writeConnectorSetup(w, reply, err)
}

// PutConnectorSetupSecret writes or clears one declared keyring credential.
func (s *Server) PutConnectorSetupSecret(w http.ResponseWriter, r *http.Request, scope, id, field apigen.ConnectorWorkerId) {
	var input apigen.ConnectorSetupSecretInput
	if !s.requireConnectorSetup(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	if input.Value == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "a secret value is required")
		return
	}
	view, err := s.connectorSetup.SaveSecret(r.Context(), scope, id, field, *input.Value, input.Revision)
	writeConnectorSetup(w, view, err)
}

// StartConnectorOAuth starts a bound synthetic OAuth operation.
func (s *Server) StartConnectorOAuth(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	if !s.readOAuthOptions(w, r) {
		return
	}
	reply, err := s.connectorSetup.StartOAuth(r.Context(), id)
	writeConnectorSetup(w, reply, err)
}

// CompleteConnectorOAuth exchanges a one-use callback bound to this account.
func (s *Server) CompleteConnectorOAuth(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	var input apigen.ConnectorOAuthCompletion
	if !s.requireConnectorSetup(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	reply, err := s.connectorSetup.CompleteOAuth(r.Context(), id, derefStr(input.RedirectUrl))
	writeConnectorSetup(w, reply, err)
}

// RefreshConnectorOAuth rotates the keyring-backed token bundle.
func (s *Server) RefreshConnectorOAuth(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	if !s.readOAuthOptions(w, r) {
		return
	}
	reply, err := s.connectorSetup.RefreshOAuth(r.Context(), id)
	writeConnectorSetup(w, reply, err)
}

// RevokeConnectorOAuth removes the local OAuth authorization.
func (s *Server) RevokeConnectorOAuth(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	if !s.readOAuthOptions(w, r) {
		return
	}
	reply, err := s.connectorSetup.RevokeOAuth(r.Context(), id)
	writeConnectorSetup(w, reply, err)
}

func (s *Server) readOAuthOptions(w http.ResponseWriter, r *http.Request) bool {
	var input apigen.ConnectorOAuthOptions
	if !s.requireConnectorSetup(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return false
	}
	if len(input) != 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "expected an empty OAuth request")
		return false
	}
	return true
}

func (s *Server) requireConnectorSetup(w http.ResponseWriter, r *http.Request) bool {
	if !s.authorizeConnectorOperator(w, r) {
		return false
	}
	if s.connectorSetup == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "connector setup is unavailable")
		return false
	}
	return true
}

func writeConnectorSetup[T any](w http.ResponseWriter, view T, err error) {
	var field *connectorworker.SetupFieldError
	if errors.As(err, &field) {
		writeJSON(w, http.StatusBadRequest, apigen.Error{Code: "invalid_request", Message: field.Error(), Path: &field.Path})
		return
	}
	switch {
	case errors.Is(err, connectorworker.ErrSetupInvalid):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, connectorworker.ErrSetupAuthority):
		writeError(w, http.StatusForbidden, "account_mismatch_or_disabled", err.Error())
	case errors.Is(err, connectorworker.ErrSetupAccountInUse):
		writeError(w, http.StatusConflict, "account_already_linked", err.Error())
	case errors.Is(err, connectorworker.ErrSetupStale):
		writeError(w, http.StatusConflict, "stale_authorization", err.Error())
	case errors.Is(err, connectorworker.ErrSetupProvider):
		writeError(w, http.StatusBadGateway, "provider_unavailable", err.Error())
	case errors.Is(err, connectorworker.ErrSetupSecret):
		writeError(w, http.StatusServiceUnavailable, "credential_unavailable", err.Error())
	default:
		writeConnectorLifecycle(w, view, err)
	}
}
