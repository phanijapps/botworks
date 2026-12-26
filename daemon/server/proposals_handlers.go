package server

import (
	"net/http"

	"zbot/daemon/server/apigen"
)

// ListMemoryProposals — GET /api/memory/proposals: the open proposals with
// their evidence, for the operator to decide on.
func (s *Server) ListMemoryProposals(w http.ResponseWriter, r *http.Request) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if s.alayaForget == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return
	}
	list, err := s.alayaForget.ListProposals(r.Context())
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	out := apigen.ProposalList{Corrections: []apigen.ProposalCorrection{}, Merges: []apigen.ProposalMerge{}}
	for _, c := range list.Corrections {
		out.Corrections = append(out.Corrections, apigen.ProposalCorrection{Record: toWireRecord(c.Record), Evidence: toWireRecords(c.Evidence)})
	}
	for _, m := range list.Merges {
		out.Merges = append(out.Merges, apigen.ProposalMerge{Record: toWireRecord(m.Record), DuplicateOf: toWireRecord(m.DuplicateOf)})
	}
	writeJSON(w, http.StatusOK, out)
}

// DecideMemoryProposal — POST /api/memory/proposals/{id}/decide { decision }:
// the operator's half of the dream's reconcile phase. A correction candidate
// applied becomes the correction (it supersedes the older of its two records);
// dismissed, it is forgotten. A merge candidate applied folds the pair;
// dismissed, its tags go. The record after the decision, or null for a
// dismissed candidate. Guarded like every mutation.
func (s *Server) DecideMemoryProposal(w http.ResponseWriter, r *http.Request, id apigen.MemoryRecordId) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if remoteMutation(r) && s.apiToken == "" {
		writeError(w, http.StatusForbidden, "token_required", "an exposed daemon needs server.api_token before proposals can be decided remotely")
		return
	}
	if s.alayaForget == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return
	}
	var req apigen.ProposalDecision
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if req.Decision != apigen.Apply && req.Decision != apigen.Dismiss {
		writeError(w, http.StatusBadRequest, "invalid_input", "decision must be apply or dismiss")
		return
	}
	rec, err := s.alayaForget.DecideProposal(r.Context(), string(id), req.Decision == apigen.Apply)
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	if rec == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, toWireRecord(*rec))
}
