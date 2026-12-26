package server

import (
	"fmt"
	"net/http"
	"strings"

	"zbot/daemon/server/apigen"
	"zbot/shard/memory/alaya"
)

// FlagLimit is the most ids one operator action names — the contract's bound.
const FlagLimit = 200

// ListFlaggedMemory — GET /api/memory/flagged: what the dream flagged, for
// the operator to delete or keep. The dream never deletes a first-hand
// record itself.
func (s *Server) ListFlaggedMemory(w http.ResponseWriter, r *http.Request) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if s.alayaForget == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return
	}
	list, err := s.alayaForget.ListFlagged(r.Context())
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	out := apigen.FlaggedList{Items: []apigen.FlaggedRecord{}}
	out.Counts.Stale = list.Counts["stale"]
	out.Counts.Consolidated = list.Counts["consolidated"]
	out.Counts.MergeCandidate = list.Counts["merge_candidate"]
	out.Counts.Correction = list.Counts["correction"]
	for _, it := range list.Items {
		flags := make([]apigen.MemoryFlag, 0, len(it.Flags))
		for _, f := range it.Flags {
			flags = append(flags, apigen.MemoryFlag(f))
		}
		out.Items = append(out.Items, apigen.FlaggedRecord{Record: toWireRecord(it.Record), Flags: flags})
	}
	writeJSON(w, http.StatusOK, out)
}

// ForgetMemoryRecords — POST /api/memory/forget { ids }: the single forget
// in bulk, a hard delete of every listed record; unknown ids are skipped.
func (s *Server) ForgetMemoryRecords(w http.ResponseWriter, r *http.Request) {
	if !s.forgetGuard(w, r) {
		return
	}
	if s.alayaForget == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return
	}
	var req apigen.RecordIds
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	ids := forgetIds(w, req.Ids)
	if ids == nil {
		return
	}
	out, err := s.alayaForget.ForgetRecords(r.Context(), ids)
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ForgottenBatch{
		Forgotten: out.Forgotten, Unknown: out.Unknown,
		Records: out.Counts.Records, Relationships: out.Counts.Relationships, Entities: out.Counts.Entities,
		Contributions: out.Counts.Contributions, Mentions: out.Counts.Mentions,
	})
}

// UnflagMemoryRecords — POST /api/memory/unflag { ids, flag }: "Keep" — one
// flag's tags removed; the records stay as they were.
func (s *Server) UnflagMemoryRecords(w http.ResponseWriter, r *http.Request) {
	if !s.forgetGuard(w, r) {
		return
	}
	if s.alayaForget == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return
	}
	var req apigen.UnflagRequest
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	ids := forgetIds(w, req.Ids)
	if ids == nil {
		return
	}
	unflagged, unknown, err := s.alayaForget.UnflagRecords(r.Context(), ids, alaya.MemoryFlag(req.Flag))
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.Unflagged{Unflagged: unflagged, Unknown: unknown})
}

// forgetIds validates the id list an operator action names: 1 to FlagLimit,
// each a record id (never blank), de-duplicated in order. nil = refused, said.
func forgetIds(w http.ResponseWriter, ids []string) []string {
	if len(ids) == 0 || len(ids) > FlagLimit {
		writeError(w, http.StatusBadRequest, "invalid_input", fmt.Sprintf("name 1 to %d records", FlagLimit))
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_input", fmt.Sprintf("name 1 to %d records", FlagLimit))
		return nil
	}
	return out
}
