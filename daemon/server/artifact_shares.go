package server

import (
	"encoding/json"
	"net/http"

	"zbot/daemon/server/apigen"
)

func (s *Server) shareOperator(w http.ResponseWriter, r *http.Request) bool {
	if !s.artifactAvailable(w) {
		return false
	}
	if !connectorLocalRequest(r) {
		writeError(w, 403, "loopback_required", "guest sharing requires a local operator")
		return false
	}
	return true
}

// ListArtifactShares returns active guest grants for one artifact.
func (s *Server) ListArtifactShares(w http.ResponseWriter, r *http.Request, id string) {
	if !s.shareOperator(w, r) {
		return
	}
	list, err := s.artifacts.ListShares(id)
	if err != nil {
		artifactError(w, err)
		return
	}
	writeJSON(w, 200, list)
}

// CreateArtifactShare issues a one-time guest URL for an immutable revision.
func (s *Server) CreateArtifactShare(w http.ResponseWriter, r *http.Request, id string) {
	if !s.shareOperator(w, r) {
		return
	}
	var body apigen.CreateArtifactShareJSONBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeError(w, 400, "invalid", "invalid guest link")
		return
	}
	receipt, err := s.artifacts.CreateShare(id, body.RevisionId, body.Hours)
	if err != nil {
		artifactError(w, err)
		return
	}
	writeJSON(w, 201, receipt)
}

// RevokeArtifactShare revokes a guest grant.
func (s *Server) RevokeArtifactShare(w http.ResponseWriter, r *http.Request, id, share string) {
	if !s.shareOperator(w, r) {
		return
	}
	if err := s.artifacts.RevokeShare(id, share); err != nil {
		artifactError(w, err)
		return
	}
	w.WriteHeader(204)
}
