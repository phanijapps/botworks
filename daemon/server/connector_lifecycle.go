package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"

	"zbot/daemon/connectorworker"
	"zbot/daemon/server/apigen"
)

// SetConnectorLifecycle attaches the dedicated listener's shared operator control.
func (s *Server) SetConnectorLifecycle(manager *connectorworker.Lifecycle) {
	s.connectorLifecycle = manager
}

// ListConnectorSummaries exposes only app identity and enabled state under the ordinary daemon access policy.
func (s *Server) ListConnectorSummaries(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.connectorLifecycle == nil {
		if connectorworker.StatePresent(s.homeDir()) {
			writeError(w, http.StatusServiceUnavailable, "unavailable", "connector inventory is unavailable")
			return
		}
		writeJSON(w, http.StatusOK, apigen.ConnectorSummaryList{Apps: []apigen.ConnectorSummary{}})
		return
	}
	view, err := s.connectorLifecycle.Summaries(r.Context())
	writeConnectorLifecycle(w, view, err)
}

// ListConnectorInventory reads registered connector summaries for an authorized operator.
func (s *Server) ListConnectorInventory(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	view, err := s.connectorLifecycle.Inventory(r.Context())
	writeConnectorLifecycle(w, view, err)
}

// PreviewConnectorLifecycle assesses the requested operator scope.
func (s *Server) PreviewConnectorLifecycle(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	var input apigen.ConnectorLifecycleInput
	if !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	view, err := s.connectorLifecycle.Preview(r.Context(), input)
	writeConnectorLifecycle(w, view, err)
}

// ApplyConnectorLifecycle checks the preview and records an idempotent local cutoff.
func (s *Server) ApplyConnectorLifecycle(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	var request apigen.ConnectorLifecycleApply
	if !decodeConnectorLifecycle(w, r, &request) {
		return
	}
	view, err := s.connectorLifecycle.Apply(r.Context(), id, request)
	if err == nil && s.connectorSetup != nil {
		s.connectorSetup.SweepReferences(r.Context())
	}
	writeConnectorLifecycle(w, view, err)
}

// GetConnectorLifecycle reads an operator cutoff and refreshed unsettled job counts.
func (s *Server) GetConnectorLifecycle(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	view, err := s.connectorLifecycle.Get(r.Context(), id)
	writeConnectorLifecycle(w, view, err)
}

// SettleConnectorLifecycleOutcome records evidence for a fenced attempt without authorizing delivery.
func (s *Server) SettleConnectorLifecycleOutcome(w http.ResponseWriter, r *http.Request, operationID, jobID apigen.ConnectorWorkerId) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	var evidence apigen.ConnectorLifecycleEvidence
	if !decodeConnectorLifecycle(w, r, &evidence) {
		return
	}
	view, err := s.connectorLifecycle.SettleOutcome(r.Context(), operationID, jobID, evidence)
	writeConnectorLifecycle(w, view, err)
}

func connectorLocalRequest(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(peer).IsLoopback() && r.Host != "" && trustedHost(r.Host)
}

func (s *Server) authorizeConnectorOperator(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	desktop := s.connectorDesktopAuthorized(r)
	switch {
	case !connectorLocalRequest(r):
		writeError(w, http.StatusForbidden, "loopback_required", "connector lifecycle requires a direct loopback connection")
	case !desktop && strings.TrimSpace(s.apiToken) == "":
		writeError(w, http.StatusForbidden, "token_required", "connector lifecycle requires server.api_token")
	case !desktop && (len(r.Header.Values("Authorization")) != 1 || !s.v1Authorized(r)):
		w.Header().Set("WWW-Authenticate", `Bearer realm="karta-operator"`)
		writeError(w, http.StatusUnauthorized, "unauthorized", "a current operator token is required")
	case s.connectorLifecycle == nil:
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the connector runtime ledger is not available")
	default:
		return true
	}
	return false
}

func decodeConnectorLifecycle(w http.ResponseWriter, r *http.Request, dst any) bool {
	media, params, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || media != "application/json" || len(params) > 0 && (len(params) != 1 || !strings.EqualFold(params["charset"], "utf-8")) {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "connector lifecycle requires UTF-8 application/json")
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<10))
	if err != nil || !connectorworker.ValidLifecycleDocument(body, dst) || json.Unmarshal(body, dst) != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "expected one connector lifecycle object")
		return false
	}
	return true
}

func writeConnectorLifecycle[T any](w http.ResponseWriter, view T, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, view)
	case errors.Is(err, connectorworker.ErrLifecycleEvidence):
		writeError(w, http.StatusForbidden, "invalid_evidence", err.Error())
	case errors.Is(err, connectorworker.ErrLifecycleInvalid):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, connectorworker.ErrLifecycleMissing):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, connectorworker.ErrLifecycleStale):
		writeError(w, http.StatusConflict, "stale_preview", err.Error())
	case errors.Is(err, connectorworker.ErrLifecycleBlocked):
		writeError(w, http.StatusConflict, "operation_blocked", err.Error())
	case errors.Is(err, connectorworker.ErrLifecycleConflict):
		writeError(w, http.StatusConflict, "operation_conflict", err.Error())
	default:
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the connector lifecycle operation could not be completed")
	}
}
