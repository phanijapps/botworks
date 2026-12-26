package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"zbot/shard/memory/alaya"

	"zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

// Operator forget and retype (knowledge-graph R4, B2): four DELETE routes
// and one PATCH over one AlayaForgetter bound by daemon/boot (nil = 503).
// A forget is a hard delete; the service refuses an unknown id (404) and a
// protected realm (400), and emits one event per action. Guarded like
// every mutation.

// AlayaForgetter is what the forget routes may do.
type AlayaForgetter interface {
	ForgetRecord(ctx context.Context, id string) (domain.ForgetCounts, error)
	ForgetEntity(ctx context.Context, id string) (domain.ForgetCounts, error)
	ForgetRelationship(ctx context.Context, id string) (domain.ForgetCounts, error)
	ForgetRealm(ctx context.Context, realm domain.MemoryRealm) (domain.ForgetCounts, error)
	// RetypeEntity is the operator's correction surface for a mistyped
	// entity (knowledge-graph B2); a typed refusal is a *OntologyRefusal.
	RetypeEntity(ctx context.Context, id, ontologyType, decidedBy string) (domain.Entity, error)
	// EntityDuplicates lists the rows a merge would fold `id` into (B1 v3).
	EntityDuplicates(ctx context.Context, id string) ([]domain.EntityDuplicate, error)
	// MergeEntity folds `from` into `to` in one transaction (B1 v3).
	MergeEntity(ctx context.Context, from, to string) (domain.MergeOutcome, error)
	// DecideProposal applies or dismisses a dream's proposal — a correction
	// candidate or a merge candidate (the reconcile phase). Nil record: a
	// dismissed candidate, which is forgotten.
	DecideProposal(ctx context.Context, id string, apply bool) (*domain.MemoryRecord, error)
	// ListProposals lists the open proposals with their evidence.
	ListProposals(ctx context.Context) (alaya.ProposalList, error)
	// The flagged list (Memory › Flagged): what the dream flagged, the bulk
	// forget, and "Keep" — one flag removed. The dream never deletes.
	ListFlagged(ctx context.Context) (alaya.FlaggedList, error)
	ForgetRecords(ctx context.Context, ids []string) (alaya.ForgottenBatch, error)
	UnflagRecords(ctx context.Context, ids []string, flag alaya.MemoryFlag) (unflagged, unknown int, err error)
}

// SetAlayaForgetter binds the forget routes (nil = 503).
func (s *Server) SetAlayaForgetter(f AlayaForgetter) { s.alayaForget = f }

// validRealm is a realm the dream can run over: one of the three named
// realms or a ward with a non-empty name.
func validRealm(r domain.MemoryRealm) bool {
	switch r {
	case domain.RealmUser, domain.RealmShared, domain.RealmLegacy:
		return true
	}
	return strings.HasPrefix(string(r), domain.RealmWardPrefix) && len(string(r)) > len(domain.RealmWardPrefix)
}

// Dreamer is the dream cycle's operator surface (knowledge-graph F): run
// one dream over a realm now. The outcome is what the dream did.
type Dreamer interface {
	DreamNow(ctx context.Context, realm string) (DreamResult, error)
	// EmitOperator records an operator action on the dream's behalf (the
	// schedule changed) — rule 4: no silent work. Best-effort, as every bus
	// publish: the schedule is saved whatever the bus does.
	EmitOperator(ctx context.Context, tool string)
}

// DreamResult is one dream's tally.
type DreamResult struct {
	Realm       string `json:"realm"`
	FocalPoints int    `json:"focal_points"`
	Briefings   int    `json:"briefings"`
	Records     int    `json:"records"`
	Truncated   bool   `json:"truncated"`
	// Consolidated counts duplicate briefings removed — folded into one.
	Consolidated int `json:"consolidated"`
	// The reconcile phase (knowledge-graph F): records flagged stale,
	// records flagged consolidated (redundant evidence — their knowledge
	// lives in the graph), correction candidates proposed, duplicate pairs
	// tagged for the operator. The dream merges and deletes nothing itself.
	Stale               int `json:"stale"`
	ConsolidatedRecords int `json:"consolidated_records"`
	// The dream's own correction candidates it withdrew — their cited pair
	// is no longer both active.
	ProposalsWithdrawn int `json:"proposals_withdrawn"`
	Contradictions     int `json:"contradictions"`
	MergeCandidates    int `json:"merge_candidates"`
	// A reconcile pass could not run (the model, the embedder) — said, not
	// silent: the dream itself succeeded.
	ReconcileFailed bool `json:"reconcile_failed"`
}

// SetDreamer binds the Dream now route (nil = 503).
func (s *Server) SetDreamer(d Dreamer) { s.dreamer = d }

// SetSkillSuggester binds the skill suggestions route (nil = 503).
func (s *Server) SetSkillSuggester(su SkillSuggester) { s.skillSuggest = su }

// DreamNow — POST /api/memory/dream: the operator's explicit dream over a realm.
func (s *Server) DreamNow(w http.ResponseWriter, r *http.Request) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if remoteMutation(r) && s.apiToken == "" {
		writeError(w, http.StatusForbidden, "token_required", "an exposed daemon needs server.api_token before memory can be dreamed remotely")
		return
	}
	if s.dreamer == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the dream worker is not running")
		return
	}
	var req apigen.DreamRequest
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			return
		}
	}
	realm := domain.RealmUser
	if req.Realm != nil && strings.TrimSpace(*req.Realm) != "" {
		realm = domain.MemoryRealm(strings.TrimSpace(*req.Realm))
		if !validRealm(realm) {
			writeError(w, http.StatusBadRequest, "invalid_input", "a realm name (user, shared, legacy or ward:<name>)")
			return
		}
	}
	out, err := s.dreamer.DreamNow(r.Context(), string(realm))
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func toWireForgotten(c domain.ForgetCounts) apigen.Forgotten {
	return apigen.Forgotten{Records: c.Records, Relationships: c.Relationships, Entities: c.Entities, Contributions: c.Contributions, Mentions: c.Mentions}
}

// forgetGuard is the mutation guard every forget route runs first; false
// means the response is written.
func (s *Server) forgetGuard(w http.ResponseWriter, r *http.Request) bool {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return false
	}
	if remoteMutation(r) && s.apiToken == "" {
		writeError(w, http.StatusForbidden, "token_required", "an exposed daemon needs server.api_token before memory can be forgotten remotely")
		return false
	}
	if s.alayaForget == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return false
	}
	return true
}

// ForgetMemoryRecord — DELETE /api/memory/records/{id}.
func (s *Server) ForgetMemoryRecord(w http.ResponseWriter, r *http.Request, id apigen.MemoryRecordId) {
	if !s.forgetGuard(w, r) {
		return
	}
	c, err := s.alayaForget.ForgetRecord(r.Context(), string(id))
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toWireForgotten(c))
}

// ForgetKnowledgeEntity — DELETE /api/knowledge/entities/{id}.
func (s *Server) ForgetKnowledgeEntity(w http.ResponseWriter, r *http.Request, id apigen.EntityId) {
	if !s.forgetGuard(w, r) {
		return
	}
	c, err := s.alayaForget.ForgetEntity(r.Context(), string(id))
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toWireForgotten(c))
}

// ForgetKnowledgeRelationship — DELETE /api/knowledge/relationships/{id}.
func (s *Server) ForgetKnowledgeRelationship(w http.ResponseWriter, r *http.Request, id apigen.RelationshipId) {
	if !s.forgetGuard(w, r) {
		return
	}
	c, err := s.alayaForget.ForgetRelationship(r.Context(), string(id))
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toWireForgotten(c))
}

// ForgetMemoryRealm — DELETE /api/memory/realms/{realm}.
func (s *Server) ForgetMemoryRealm(w http.ResponseWriter, r *http.Request, realm string) {
	if !s.forgetGuard(w, r) {
		return
	}
	if realm == "" || len(realm) > 128 { // the protected realms (user, shared) are refused by the service, by name
		writeError(w, http.StatusBadRequest, "invalid_input", "a realm name (legacy or ward:<name>)")
		return
	}
	c, err := s.alayaForget.ForgetRealm(r.Context(), domain.MemoryRealm(realm))
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toWireForgotten(c))
}

// forgetWardMemory removes a deleted ward's memory realm (knowledge-graph
// R3): bound when alaya is; a no-op otherwise (a daemon without memory has
// no realm to forget).
func (s *Server) forgetWardMemory(ctx context.Context, ward string) error {
	if s.alayaForget == nil {
		return nil
	}
	_, err := s.alayaForget.ForgetRealm(ctx, domain.RealmForWard(ward))
	return err
}

// RetypeKnowledgeEntity — PATCH /api/knowledge/entities/{id}: the operator's
// correction surface for a mistyped entity (knowledge-graph B2).
func (s *Server) RetypeKnowledgeEntity(w http.ResponseWriter, r *http.Request, id apigen.EntityId) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if remoteMutation(r) && s.apiToken == "" {
		writeError(w, http.StatusForbidden, "token_required", "an exposed daemon needs server.api_token before entities can be retyped remotely")
		return
	}
	if s.alayaForget == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return
	}
	var req apigen.EntityRetype
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if strings.TrimSpace(req.OntologyType) == "" {
		writeError(w, http.StatusBadRequest, "invalid_input", "ontology_type must name an accepted entity type")
		return
	}
	e, err := s.alayaForget.RetypeEntity(r.Context(), string(id), req.OntologyType, decidedBy(r))
	if err != nil {
		var rf refusal
		if errors.As(err, &rf) {
			code, current := rf.Refusal()
			body := apigen.KnowledgeTypeConflict{Code: apigen.KnowledgeTypeConflictCode(code), Message: err.Error()}
			if current != 0 {
				body.CurrentRevision = &current
			}
			writeJSON(w, http.StatusConflict, body)
			return
		}
		writeAlayaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toWireEntity(e))
}
