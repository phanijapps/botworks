package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

// The knowledge types surface (knowledge-ontology D-O10): the server
// talks to a narrow OntologyService the composition root injects — never
// to alaya (the plugin boundary holds); the contract's typed refusals
// come back as 409 bodies.

// OntologyService is what the daemon's registry offers the HTTP surface.
type OntologyService interface {
	ListTypes(ctx context.Context, kind, status string, limit int, cursor string) (domain.OntologyTypePage, error)
	GetType(ctx context.Context, id string) (domain.OntologyType, []domain.TypeProposal, error)
	Decide(ctx context.Context, id string, decision domain.OntologyDecision, expectedRevision int64, decidedBy string) (domain.OntologyType, error)
}

// refusal is a typed refusal of a decision (the 409 bodies): the code
// and, when it is a stale revision, the current one.
type refusal interface {
	Refusal() (code string, current int64)
}

// SetOntologyService registers the registry (nil = the surface answers
// 503, as in most tests).
func (s *Server) SetOntologyService(os OntologyService) { s.ontology = os }

// ListKnowledgeTypes — GET /api/knowledge/types.
func (s *Server) ListKnowledgeTypes(w http.ResponseWriter, r *http.Request, params apigen.ListKnowledgeTypesParams) {
	if s.ontology == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "no ontology registry is configured")
		return
	}
	kind, status, cursor := "", "", ""
	if params.Kind != nil {
		kind = string(*params.Kind)
	}
	if params.Status != nil {
		status = string(*params.Status)
	}
	if params.Cursor != nil {
		cursor = *params.Cursor
	}
	limit := 0
	if params.Limit != nil {
		limit = int(*params.Limit)
	}
	page, err := s.ontology.ListTypes(r.Context(), kind, status, limit, cursor)
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	items := make([]apigen.KnowledgeType, 0, len(page.Items))
	for _, t := range page.Items {
		items = append(items, toWireType(t))
	}
	out := apigen.KnowledgeTypePage{Items: items}
	if page.NextCursor != "" {
		out.NextCursor = &page.NextCursor
	}
	writeJSON(w, http.StatusOK, out)
}

// GetKnowledgeType — GET /api/knowledge/types/{id}.
func (s *Server) GetKnowledgeType(w http.ResponseWriter, r *http.Request, id string) {
	if s.ontology == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "no ontology registry is configured")
		return
	}
	t, props, err := s.ontology.GetType(r.Context(), id)
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	wire := toWireType(t)
	proposals := make([]apigen.TypeProposal, 0, len(props))
	for _, p := range props {
		proposals = append(proposals, toWireProposal(p))
	}
	writeJSON(w, http.StatusOK, apigen.KnowledgeTypeDetail{Type: wire, Proposals: proposals})
}

// DecideKnowledgeType — PATCH /api/knowledge/types/{id}: the bearer when
// server.api_token is set (the registry is the operator's to change), then
// the service's decision; a typed refusal is a 409 with its code.
func (s *Server) DecideKnowledgeType(w http.ResponseWriter, r *http.Request, id string) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if remoteMutation(r) && s.apiToken == "" { // the shutdown pattern: an exposed daemon never takes an operator decision from a REMOTE caller
		writeError(w, http.StatusForbidden, "token_required", "an exposed daemon needs server.api_token before the registry can be changed remotely")
		return
	}
	if s.ontology == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "no ontology registry is configured")
		return
	}
	var req apigen.KnowledgeTypeDecision
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	var action domain.OntologyDecision
	switch req.Action {
	case apigen.Accept:
		action = domain.DecisionAccept
	case apigen.Retire:
		action = domain.DecisionRetire
	default:
		writeError(w, http.StatusBadRequest, "invalid_input", "action must be accept or retire")
		return
	}
	t, err := s.ontology.Decide(r.Context(), id, action, req.ExpectedRevision, decidedBy(r))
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
	writeJSON(w, http.StatusOK, toWireType(t))
}

// decidedBy names the actor the request proves: the bearer's token
// presence is all the daemon knows (no users) — the loopback peer.
func decidedBy(r *http.Request) string { return "operator" }

// toWireType maps the registry's type onto the contract's.
func toWireType(t domain.OntologyType) apigen.KnowledgeType {
	// The relation's signature (B6) is seed-declared: filled by the service
	// before the type reaches the wire (ListTypes / GetType / Decide).
	out := apigen.KnowledgeType{
		Id: t.ID, Kind: apigen.KnowledgeTypeKind(t.Kind), Key: t.Key, Name: t.Name, Definition: t.Definition,
		ParentKey: t.ParentKey, Status: apigen.KnowledgeTypeStatus(t.Status), Origin: apigen.KnowledgeTypeOrigin(t.Origin),
		FromTypes: optStrings(t.FromTypes), ToTypes: optStrings(t.ToTypes),
		Support: int64(t.Support), Usage: int64(t.Usage), Revision: t.Revision,
	}
	if len(t.Aliases) > 0 {
		out.Aliases = t.Aliases
	} else {
		out.Aliases = []string{}
	}
	if t.DecidedBy != "" {
		out.DecidedBy = &t.DecidedBy
	}
	if t.DecidedAt != nil {
		at := *t.DecidedAt
		out.DecidedAt = &at
	}
	if !t.CreatedAt.IsZero() {
		out.CreatedAt = t.CreatedAt
	} else {
		out.CreatedAt = time.Time{}
	}
	if !t.UpdatedAt.IsZero() {
		out.UpdatedAt = t.UpdatedAt
	} else {
		out.UpdatedAt = time.Time{}
	}
	return out
}

func toWireProposal(p domain.TypeProposal) apigen.TypeProposal {
	out := apigen.TypeProposal{
		TypeId: p.TypeID, SessionId: p.SessionID, Definition: p.Definition, ParentKey: p.ParentKey,
		Valid: p.Valid, CreatedAt: p.CreatedAt,
	}
	if p.Reason != "" {
		out.Reason = &p.Reason
	}
	return out
}

// writeAlayaError maps a typed alaya error onto the contract's Error.
func writeAlayaError(w http.ResponseWriter, err error) {
	var ce *domain.AlayaError
	if !errors.As(err, &ce) {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	switch ce.Code {
	case domain.ErrNotFound:
		writeError(w, http.StatusNotFound, string(ce.Code), ce.Error())
	case domain.ErrInvalidInput:
		writeError(w, http.StatusBadRequest, string(ce.Code), ce.Error())
	case domain.ErrConflict:
		writeError(w, http.StatusConflict, string(ce.Code), ce.Error())
	default:
		writeError(w, http.StatusServiceUnavailable, string(ce.Code), ce.Error())
	}
}

// optStrings is a slice as an optional wire field (nil when empty).
func optStrings(xs []string) *[]string {
	if len(xs) == 0 {
		return nil
	}
	return &xs
}

// QueryKnowledgePaths — POST /api/knowledge/graph/paths: how is X connected
// to Y. The browser reads every realm (the browse surface's scope); the
// body's two endpoints and the hop bound are validated here.
func (s *Server) QueryKnowledgePaths(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.alaya == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return
	}
	var req apigen.KnowledgePathsQuery
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if req.From == "" || req.To == "" {
		writeError(w, http.StatusBadRequest, "invalid_input", "from and to are required")
		return
	}
	hops := 0
	if req.MaxHops != nil {
		hops = int(*req.MaxHops)
		if hops < 1 || hops > 4 { // the contract's bound; the service clamps, the route refuses
			writeError(w, http.StatusBadRequest, "invalid_input", "max_hops must be 1..4")
			return
		}
	}
	got, err := s.alaya.Paths(r.Context(), req.From, req.To, hops, []string{domain.ScopeOperator})
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	body := apigen.KnowledgePaths{Paths: make([]apigen.Subgraph, 0, len(got.Paths)), Truncated: got.Truncated}
	for _, p := range got.Paths {
		rels := make([]apigen.Relationship, 0, len(p.Edges))
		for _, e := range p.Edges {
			rels = append(rels, toWireRelationship(e))
		}
		body.Paths = append(body.Paths, apigen.Subgraph{Entities: toWireEntities(p.Nodes), Relationships: rels})
	}
	writeJSON(w, http.StatusOK, body)
}

// GetKnowledgeGraph — GET /api/knowledge/graph: the whole graph for the
// force-directed map. The browser reads every realm (the browse surface's
// scope); the bound keeps the most connected nodes.
func (s *Server) GetKnowledgeGraph(w http.ResponseWriter, r *http.Request, params apigen.GetKnowledgeGraphParams) {
	w.Header().Set("Cache-Control", "no-store")
	if s.alaya == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the memory is not available")
		return
	}
	limit := 0
	if params.Limit != nil {
		if *params.Limit < 1 || *params.Limit > 5000 {
			writeError(w, http.StatusBadRequest, "invalid_input", "limit must be 1–5000")
			return
		}
		limit = *params.Limit
	}
	include := params.IncludeCandidates != nil && *params.IncludeCandidates
	got, err := s.alaya.GraphView(r.Context(), limit, include, []string{domain.ScopeOperator})
	if err != nil {
		writeBrowseError(w, err)
		return
	}
	body := apigen.KnowledgeGraph{
		Items:         make([]apigen.GraphNode, 0, len(got.Items)),
		Relationships: make([]apigen.Relationship, 0, len(got.Relationships)),
		Stats: apigen.GraphStats{
			Entities: got.Stats.Entities, Relationships: got.Stats.Relationships, Isolated: got.Stats.Isolated,
			ByType: got.Stats.ByType, ByRealm: got.Stats.ByRealm, ByBasis: got.Stats.ByBasis,
			ProposalsPending: got.Stats.ProposalsPending, DeadLetteredSessions: got.Stats.DeadLetteredSessions,
		},
	}
	for _, n := range got.Items {
		body.Items = append(body.Items, wireGraphNode(n, toWireEntity(n.Entity)))
	}
	for _, e := range got.Relationships {
		body.Relationships = append(body.Relationships, toWireRelationship(e))
	}
	writeJSON(w, http.StatusOK, body)
}

// wireGraphNode is the map's node: the wire entity's fields flattened
// beside its degree and record count (the generated GraphNode is one
// struct — the contract's allOf is resolved at generation).
func wireGraphNode(n AlayaGraphNode, e apigen.Entity) apigen.GraphNode {
	// The dream's marks are always counted (zero when none); optional on the
	// wire for clients that type a graph by hand.
	stale, proposed := n.Stale, n.Proposed
	return apigen.GraphNode{
		Id: e.Id, Type: e.Type, OntologyType: e.OntologyType, Name: e.Name, NormalizedName: e.NormalizedName,
		Aliases: e.Aliases, Realm: e.Realm, VisibleIn: e.VisibleIn, Private: e.Private,
		Confidence: e.Confidence, MentionCount: e.MentionCount, LastMentionedAt: e.LastMentionedAt,
		DegreeIn: n.DegreeIn, DegreeOut: n.DegreeOut, Records: n.Records,
		StaleRecords: &stale, ProposedRecords: &proposed,
	}
}
