package server

import (
	"errors"
	"io"
	"mime"
	"net/http"

	"zbot/daemon/connectorworker"
	"zbot/daemon/server/apigen"
)

// ReviewConnectorPackage stages an exact Git commit for operator review.
func (s *Server) ReviewConnectorPackage(w http.ResponseWriter, r *http.Request) {
	var input apigen.ConnectorPackageSource
	if !s.authorizeConnectorOperator(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	view, err := s.connectorLifecycle.ReviewPackage(r.Context(), input.GitUrl)
	writeConnectorPackage(w, view, err)
}

// ReviewConnectorArchive reads only the selected ZIP bytes from an authorized local client.
func (s *Server) ReviewConnectorArchive(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/zip" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "a connector ZIP file is required")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, connectorworker.MaxPackageArchiveBytes))
	var exceeded *http.MaxBytesError
	switch {
	case errors.As(err, &exceeded):
		writeError(w, http.StatusRequestEntityTooLarge, "connector_archive_too_large", "connector ZIP exceeds 18 MiB")
	case err != nil:
		writeError(w, http.StatusBadRequest, "connector_archive_invalid", "connector ZIP could not be read")
	default:
		view, err := s.connectorLifecycle.ReviewArchive(r.Context(), raw)
		var metadata *connectorworker.PackageValidationError
		if errors.As(err, &metadata) {
			writeConnectorPackage(w, view, err)
			return
		}
		if errors.Is(err, connectorworker.ErrPackageInvalid) {
			writeError(w, http.StatusBadRequest, "connector_archive_invalid", "invalid connector ZIP or package")
			return
		}
		writeConnectorPackage(w, view, err)
	}
}

// InstallConnectorPackage registers an operator-approved reviewed commit.
func (s *Server) InstallConnectorPackage(w http.ResponseWriter, r *http.Request, reviewID apigen.ConnectorWorkerId) {
	var input apigen.ConnectorPackageApproval
	if !s.authorizeConnectorOperator(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	view, err := s.connectorLifecycle.InstallApprovedVersion(r.Context(), reviewID, input.Commit, derefStr(input.ReplaceRevision), input.Activation)
	writeConnectorPackage(w, view, err)
}

// ActivateConnector starts a reviewed local worker with an explicit agent and scope grant.
func (s *Server) ActivateConnector(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	var input apigen.ConnectorActivation
	if !s.authorizeConnectorOperator(w, r) || !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	s.activateConnector(w, r, id, input)
}

func (s *Server) activateConnector(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId, input apigen.ConnectorActivation) {
	s.writeActivation(w, s.connectorLifecycle.Activate(r.Context(), id, input))
}

func (s *Server) writeActivation(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, connectorworker.ErrResumeIdentity):
		writeError(w, http.StatusConflict, "connector_resume_identity_required", err.Error())
	case errors.Is(err, connectorworker.ErrPackageIntegrity):
		writeError(w, http.StatusConflict, "connector_integrity_failed", err.Error())
	case errors.Is(err, connectorworker.ErrActivationFailed):
		writeError(w, http.StatusConflict, "connector_activation_failed", err.Error())
	case errors.Is(err, connectorworker.ErrActivationConflict) || errors.Is(err, connectorworker.ErrActivationUnsupported):
		writeError(w, http.StatusConflict, "connector_activation_blocked", err.Error())
	default:
		writeConnectorLifecycle(w, struct{}{}, err)
	}
}

func writeConnectorPackage(w http.ResponseWriter, view apigen.ConnectorPackageReview, err error) {
	var metadata *connectorworker.PackageValidationError
	if errors.As(err, &metadata) {
		writeJSON(w, http.StatusBadRequest, apigen.Error{Code: metadata.Code, Message: metadata.Error(), Path: &metadata.Path})
		return
	}
	switch {
	case errors.Is(err, connectorworker.ErrPackageConflict):
		writeError(w, http.StatusConflict, "connector_import_conflict", connectorworker.ErrPackageConflict.Error())
	case errors.Is(err, connectorworker.ErrPackageInvalid):
		writeError(w, http.StatusBadRequest, "connector_package_invalid", connectorworker.ErrPackageInvalid.Error())
	case errors.Is(err, connectorworker.ErrPackageFetch):
		writeError(w, http.StatusBadGateway, "connector_git_unavailable", connectorworker.ErrPackageFetch.Error())
	default:
		writeConnectorLifecycle(w, view, err)
	}
}
