package alaya

import (
	"context"
	"fmt"
	"strings"

	"zbot/zh/domain"
)

// ---------------------------------------------------------------------------
// Knowledge service (knowledge domain)
// ---------------------------------------------------------------------------

// Connect is the agent's `knowledge_connect` (distill-relations D-R2,
// D-R5): the verb must be an accepted relation type (key, name or alias —
// a refusal lists the accepted ones); an `ent_…` id that does not resolve
// is a dangling reference (never a new entity named by an id); a NAME miss
// creates the endpoint under `other` (compatibility, reported). Endpoints,
// the edge and its contribution commit in ONE driver transaction; the
// `confidence` argument is ignored (host policy by basis). The result is
// the relationship plus the endpoints the call created.
func (s *System) Connect(ctx context.Context, req domain.ConnectRequest, host domain.AlayaHostContext) (domain.Relationship, error) {
	res, err := s.ConnectReporting(ctx, req, host)
	return res.Relationship, err
}

// checkEvidence validates the cited evidence records of a relationship
// (X4): every id must name a record; a dangling citation is an
// invalid_input refusal naming the id.
func (s *System) checkEvidence(ctx context.Context, req domain.ConnectRequest) error {
	if len(req.EvidenceRecordIds) == 0 {
		return nil
	}
	drv := s.storeSnapshot()
	if drv == nil {
		return closedErr
	}
	for _, id := range req.EvidenceRecordIds {
		if _, err := drv.GetRecord(ctx, id); err != nil {
			return domain.NewAlayaError(domain.ErrInvalidInput, "evidence_record_ids: no record %s", id)
		}
	}
	return nil
}

// ConnectReporting is Connect with the endpoints the call created (the
// tool's result); the domain seam keeps the bare relationship. A cited
// evidence record (X4) makes the edge stated; a dangling citation is an
// invalid_input refusal before anything is written.
func (s *System) ConnectReporting(ctx context.Context, req domain.ConnectRequest, host domain.AlayaHostContext) (ConnectResult, error) {
	if err := s.checkEvidence(ctx, req); err != nil {
		return ConnectResult{}, err
	}
	drv := s.storeSnapshot()
	if drv == nil {
		return ConnectResult{}, closedErr
	}
	if strings.TrimSpace(req.From) == "" || strings.TrimSpace(req.To) == "" || !validRelType(req.Type) {
		return ConnectResult{}, domain.NewAlayaError(domain.ErrInvalidInput, "from, to, and a snake_case relation type are required")
	}
	var out ConnectResult
	_, err := emitSeam(s, ctx, ToolConnect, host, func() (domain.Relationship, []string, error) {
		rel, created, err := drv.ConnectObserved(ctx, req, host)
		if err != nil {
			return domain.Relationship{}, nil, err // nothing committed: no ids on the event
		}
		ids := []string{rel.ID}
		for _, id := range created {
			if e, found, err := drv.ResolveEntity(ctx, id, scopesForWrite(realmOf(host))); err == nil && found {
				out.CreatedEndpoints = append(out.CreatedEndpoints, e)
			}
			ids = append(ids, id)
		}
		out.Relationship = rel
		out.CommittedIDs = ids
		return rel, ids, nil
	})
	if err != nil {
		return ConnectResult{}, err // a refusal's message carries the accepted relation types
	}
	return out, nil
}

// ConnectResult is what `knowledge_connect` returns: the relationship and
// the endpoints the call created (empty when both already existed). The
// committed ids ride along for the caller's event — the agent's
// `AlayaToolInvoked` is emitted by Dispatch (distill-relations D-R2).
type ConnectResult struct {
	domain.Relationship
	CreatedEndpoints []domain.Entity `json:"created_endpoints"`
	CommittedIDs     []string        `json:"-"`
}

// FindEntities searches names and aliases by prefix, by the coarse root
// and by the precise type (the type or any of its descendants).
func (s *System) FindEntities(ctx context.Context, req domain.EntitySearchRequest) (domain.Page[domain.Entity], error) {
	s.mu.Lock()
	drv := s.store
	s.mu.Unlock()
	if drv == nil {
		return domain.Page[domain.Entity]{}, closedErr
	}
	if req.Limit <= 0 || req.Limit > domain.RecallMaxLimit {
		req.Limit = domain.RecallDefaultLimit
	}
	if req.OntologyType != "" {
		keys, err := s.descendantKeys(ctx, drv, req.OntologyType)
		if err != nil {
			return domain.Page[domain.Entity]{}, err
		}
		req.Keys = keys
	}
	return s.store.SearchEntities(ctx, req)
}

// descendantKeys is the named accepted type's key plus every accepted
// descendant's (a root filter finds the subtypes).
func (s *System) descendantKeys(ctx context.Context, drv driver, named domain.EntityType) ([]string, error) {
	t, found, err := drv.ResolveOntologyType(ctx, domain.KindEntity, string(named))
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, domain.NewAlayaError(domain.ErrInvalidInput, "type %q is not an accepted entity type", named)
	}
	keys := []string{t.Key}
	page, err := drv.ListOntologyTypes(ctx, string(domain.KindEntity), string(domain.TypeAccepted), 500, "")
	if err != nil {
		return nil, err
	}
	for _, c := range page.Items {
		if c.ID == t.ID {
			continue
		}
		chain, err := drv.OntologyAncestors(ctx, c.ID)
		if err != nil {
			continue
		}
		for _, anc := range chain {
			if anc == t.ID {
				keys = append(keys, c.Key)
				break
			}
		}
	}
	return keys, nil
}

// Schema lists the ontology for the agent (the eighth tool): the same
// page a client sees, with definitions, parents, status, support and
// usage — read-only.
func (s *System) Schema(ctx context.Context, req domain.OntologyListRequest) (domain.OntologyTypePage, error) {
	return s.ListOntologyTypes(ctx, string(req.Kind), string(req.Status), req.Limit, req.Cursor)
}

// About returns the dossier bridge: knowledge anchor resolved first,
// else subject; active records referencing it; bounded neighborhood.
func (s *System) About(ctx context.Context, req domain.ExploreRequest) (domain.Dossier, error) {
	s.mu.Lock()
	drv := s.store
	s.mu.Unlock()
	if drv == nil {
		return domain.Dossier{}, closedErr
	}
	if strings.TrimSpace(req.Target) == "" {
		return domain.Dossier{}, domain.NewAlayaError(domain.ErrInvalidInput, "target is required")
	}
	depth := req.Depth
	if depth == 0 {
		depth = domain.ExploreDefaultDepth
	}
	if depth < 1 || depth > domain.ExploreMaxDepth {
		return domain.Dossier{}, domain.NewAlayaError(domain.ErrInvalidInput, "depth must be 1..%d", domain.ExploreMaxDepth)
	}
	limit := req.Limit
	if limit <= 0 || limit > domain.RecallMaxLimit {
		limit = domain.RecallDefaultLimit
	}
	d := domain.Dossier{Records: domain.Page[domain.MemoryRecord]{Items: []domain.MemoryRecord{}}, Neighborhood: domain.Subgraph{}}

	if e, found, err := drv.ResolveEntity(ctx, req.Target, req.Scopes); err != nil {
		return domain.Dossier{}, domain.NewAlayaError(domain.ErrUnavailable, "resolve target: %v", err)
	} else if found {
		d.Entity = &e
		page, err := drv.RecordsMentioning(ctx, e.ID, limit, "", req.Scopes)
		if err != nil {
			return domain.Dossier{}, domain.NewAlayaError(domain.ErrUnavailable, "dossier records: %v", err)
		}
		d.Records = page
		sub, err := drv.Neighborhood(ctx, e.ID, depth, req.Types, limit, req.Scopes)
		if err != nil {
			return domain.Dossier{}, domain.NewAlayaError(domain.ErrUnavailable, "dossier neighborhood: %v", err)
		}
		if len(sub.Edges) > 0 { // the edges carry their support summary — ONE batched query (distill-relations D-R5)
			if err := drv.FillRelationshipSummary(ctx, sub.Edges); err != nil {
				return domain.Dossier{}, domain.NewAlayaError(domain.ErrUnavailable, "dossier summary: %v", err)
			}
		}
		if !req.IncludeCandidates { // B10: inferred-only edges are candidates, hidden from the main read unless asked for
			kept := sub.Edges[:0]
			for _, e := range sub.Edges {
				if !e.Candidate {
					kept = append(kept, e)
				}
			}
			sub.Edges = kept
		}
		d.Neighborhood = sub
		return d, nil
	}
	// Subject fallback: the empty dossier of an unknown subject is a
	// valid, non-error answer.
	subj := strings.TrimSpace(req.Target)
	d.Subject = &subj
	// Dossier record pages order created_at DESC then id (spec
	// "Deterministic results") — queried newest-first, not
	// reversed-after-limit (review round 2: reversal returned the OLDEST
	// subset).
	hist, err := drv.ListRecords(ctx, domain.HistoryRequest{Subject: subj, ActiveOnly: true, NewestFirst: true, Limit: limit})
	if err != nil {
		return domain.Dossier{}, domain.NewAlayaError(domain.ErrUnavailable, "subject records: %v", err)
	}
	hist.NextCursor = ""
	d.Records = hist
	return d, nil
}

// UpsertEntity is the trusted host entity write (never agent-facing).
// UpsertEntity is the trusted host entity write (never agent-facing):
// the type names resolve against the ontology registry — `Type` as the
// coarse root (a key, name or alias), `OntologyType` as the precise type
// — an undeclared or retired precise type is refused with the accepted
// list, and an existing entity is at most NARROWED to a named accepted
// descendant (knowledge-ontology D-O4).
func (s *System) UpsertEntity(ctx context.Context, req domain.EntityUpsert) (domain.Entity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropEntityIndex() // an upsert can create or rename (C1)
	if s.closed || s.store == nil {
		return domain.Entity{}, closedErr
	}
	drv := s.store
	if strings.TrimSpace(req.Name) == "" {
		return domain.Entity{}, domain.NewAlayaError(domain.ErrInvalidInput, "name is required")
	}
	if req.Type != "" && !req.Type.Valid() {
		return domain.Entity{}, domain.NewAlayaError(domain.ErrInvalidInput, "unknown entity type %q", req.Type)
	}
	// the precise type: given, else the root's own type (a caller that
	// names only the root means "exactly that root")
	precise := req.OntologyType
	if precise == "" {
		precise = req.Type
	}
	named, err := s.resolveTypeForWrite(ctx, drv, domain.KindEntity, string(precise))
	if err != nil {
		return domain.Entity{}, err
	}
	kept, _ := s.safeAliases(ctx, drv, req.Name, req.Aliases, scopesForWrite(req.Realm)) // B1 v1: never a silent split
	upsert := domain.EntityUpsert{Name: req.Name, Aliases: kept, Confidence: req.Confidence}
	if existing, found, err := drv.ResolveEntity(ctx, req.Name, scopesForWrite(req.Realm)); err != nil {
		return domain.Entity{}, err
	} else if found {
		// the reference resolved (by id, name or alias): the row's id and
		// canonical name go to the driver, so the upsert bumps THAT row —
		// never a duplicate under the reference's spelling (G2c P1-5)
		upsert.ID, upsert.Name = existing.ID, existing.Name
		if existing.OntologyType != "" {
			if cur, ok, err := drv.ResolveOntologyType(ctx, domain.KindEntity, string(existing.OntologyType)); err != nil {
				return domain.Entity{}, err
			} else if ok {
				named = s.refine(ctx, drv, cur, named)
			}
		}
	}
	root := s.rootOfLocked(ctx, drv, named)
	upsert.Type, upsert.OntologyType = root, domain.EntityType(named.Key)
	return drv.UpsertEntity(ctx, upsert)
}

func validRelType(t string) bool {
	if t == "" {
		return false
	}
	for _, r := range t {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

// RetypeEntity is the operator's correction surface for a mistyped entity
// (knowledge-graph B2). The distiller may only narrow (a mention never
// re-types — `refine`), so "India" typed `other` stayed `other` forever;
// here any ACCEPTED entity type is allowed, and the change is one event.
// A typed refusal (*OntologyRefusal) names why.
func (s *System) RetypeEntity(ctx context.Context, id, precise string, decidedBy string) (domain.Entity, error) {
	s.mu.Lock()
	drv := s.store
	s.mu.Unlock()
	if drv == nil {
		return domain.Entity{}, closedErr
	}
	kind := domain.EntityType(strings.TrimSpace(precise))
	// Resolve by key regardless of status, so a proposed or retired type is
	// refused by name (ResolveOntologyType is accepted-only — the write gate's rule).
	t, _, found, err := drv.GetOntologyType(ctx, "entity:"+string(kind))
	if err != nil {
		return domain.Entity{}, err
	}
	if !found {
		if a, ok, err := drv.ResolveOntologyType(ctx, domain.KindEntity, string(kind)); err == nil && ok { // an alias of an accepted type
			t = a
		} else {
			return domain.Entity{}, &OntologyRefusal{Code: ReasonUnknownType, Message: fmt.Sprintf("type %q is not in the registry", kind)}
		}
	}
	if t.Status != domain.TypeAccepted {
		return domain.Entity{}, &OntologyRefusal{Code: ReasonNotAccepted, Message: fmt.Sprintf("type %q is %s, not accepted", kind, t.Status)}
	}
	e, ok, err := drv.ResolveEntity(ctx, id, []string{domain.ScopeOperator})
	if err != nil {
		return domain.Entity{}, err
	}
	if !ok {
		return domain.Entity{}, domain.NewAlayaError(domain.ErrNotFound, "no entity %s", id)
	}
	root := s.rootOfLocked(ctx, drv, t)
	if err := drv.RetypeEntity(ctx, e.ID, domain.EntityType(t.Key), root); err != nil {
		return domain.Entity{}, err
	}
	s.dropEntityIndex() // (C1)
	e.Type, e.OntologyType = root, domain.EntityType(t.Key)
	s.emit(ctx, ToolRetypeEntity, "success", "", []string{e.ID}, domain.AlayaHostContext{Source: domain.SourceUser, AgentID: "operator", SessionID: OperatorTopic})
	_ = decidedBy
	return e, nil
}
