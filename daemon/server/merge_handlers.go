package server

import (
	"net/http"

	"zbot/daemon/server/apigen"
)

// The operator's merge (knowledge-graph B1 v3): the system reports
// duplicates, the operator folds them — one transaction, one event.

// GetKnowledgeEntityDuplicates — GET /api/knowledge/entities/{id}/duplicates.
// Read-only; every other row that answers to this one's name or aliases.
func (s *Server) GetKnowledgeEntityDuplicates(w http.ResponseWriter, r *http.Request, id apigen.EntityId) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if s.alayaForget == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return
	}
	dups, err := s.alayaForget.EntityDuplicates(r.Context(), string(id))
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	items := make([]apigen.EntityDuplicate, 0, len(dups))
	for _, d := range dups {
		items = append(items, apigen.EntityDuplicate{Entity: toWireEntity(d.Entity), Shared: d.Shared})
	}
	writeJSON(w, http.StatusOK, apigen.EntityDuplicates{Items: items})
}

// MergeKnowledgeEntity — POST /api/knowledge/entities/{id}/merge { into }:
// the path's entity is folded into `into` and deleted.
func (s *Server) MergeKnowledgeEntity(w http.ResponseWriter, r *http.Request, id apigen.EntityId) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if remoteMutation(r) && s.apiToken == "" {
		writeError(w, http.StatusForbidden, "token_required", "an exposed daemon needs server.api_token before entities can be merged remotely")
		return
	}
	if s.alayaForget == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return
	}
	var req apigen.EntityMerge
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if req.Into == "" {
		writeError(w, http.StatusBadRequest, "invalid_input", "into must name the surviving entity")
		return
	}
	out, err := s.alayaForget.MergeEntity(r.Context(), string(id), req.Into)
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.EntityMergeOutcome{
		Into: out.Into, Folded: out.Folded, Records: int64(out.Records), Edges: int64(out.Edges), DroppedEdges: int64(out.Dropped), Aliases: int64(out.Aliases),
	})
}
