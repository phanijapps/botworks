package alaya

import (
	"context"
	"strings"

	"zbot/shard/memory/textutil"
	"zbot/zh/domain"
)

// The graph lane (knowledge-graph C1 — the critique: "a knowledge graph that
// cannot be asked a graph question is an edge store with good manners").
// Before: the query's SINGLE tokens were exact-matched against entity
// names — ~95% of entities are multi-word and could never match — and
// not one Relates edge was ever traversed.
//
// Now:
//
//   - the query's 1–3-grams are matched against every entity's name and
//     aliases in the scopes (an in-memory index rebuilt on entity and
//     ontology writes, bounded); "acme corporation" and "acme
//     corp" resolve;
//   - the records naming a matched entity enter the lane as before;
//   - ONE HOP OUT: the records naming a NEIGHBOUR of a matched entity enter
//     a fourth lane, graph-1hop, fused by RRF at GraphHopWeight relative to
//     the entity lane — the first time a relationship influences recall.

const (
	// graphNGramMax is the longest query n-gram matched against a name.
	graphNGramMax = 3
	// nameIndexMax bounds the in-memory name index (entries evicted whole
	// and rebuilt on the next write past it — never an unbounded map).
	nameIndexMax = 50000
)

// GraphHopWeight is the graph-1hop lane's RRF weight relative to the
// graph lane (`alaya.recall.graph_hop_weight` overrides it at boot).
var GraphHopWeight = 0.5

// LaneGraphHop is the fourth lane's name on a hit.
const LaneGraphHop = domain.LaneGraphHop

// nameIndex maps a normalized name or alias → entity id. Rebuilt from the
// store on demand and dropped on every entity or ontology write.
type nameIndex struct {
	byName map[string]string
	built  bool
}

// entityIndex returns the name index, building it from the store when it
// was dropped. Under namesMu (the pipeline reads without the system lock).
func (s *System) entityIndex(ctx context.Context, drv driver) (*nameIndex, error) {
	s.namesMu.Lock()
	defer s.namesMu.Unlock()
	if s.names.built {
		return &s.names, nil
	}
	idx := &nameIndex{byName: map[string]string{}}
	// Every entity the operator could see; a private one still only
	// matches for the realms that may — matchEntities resolves each gram
	// through the store's scope-aware resolver before using it.
	page, err := drv.SearchEntities(ctx, domain.EntitySearchRequest{Limit: nameIndexMax, Scopes: []string{domain.ScopeOperator}})
	if err != nil {
		return nil, err
	}
	for _, e := range page.Items {
		if e.NormalizedName != "" {
			idx.byName[e.NormalizedName] = e.ID
		}
		for _, a := range e.Aliases {
			if a != "" {
				idx.byName[a] = e.ID
			}
		}
	}
	s.names = *idx
	s.names.built = true
	return idx, nil
}

// dropEntityIndex marks the name index stale; every write that can add,
// rename or retire an entity calls it (under namesMu — the writers hold
// the system lock, this lock is taken and released inside it).
func (s *System) dropEntityIndex() {
	s.namesMu.Lock()
	s.names.built = false
	s.namesMu.Unlock()
}

// matchEntities resolves the query against the name index: the query's
// n-grams (longest first, so "acme corporation" wins over "acme"),
// each through the store's scope-aware resolver.
func (s *System) matchEntities(ctx context.Context, drv driver, q string, scopes []string) ([]domain.Entity, error) {
	idx, err := s.entityIndex(ctx, drv)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(q)
	seen := map[string]bool{}
	var out []domain.Entity
	for n := graphNGramMax; n >= 1; n-- {
		if len(words) < n {
			continue
		}
		for i := 0; i+n <= len(words); i++ {
			gram := strings.Join(words[i:i+n], " ")
			if _, ok := idx.byName[gram]; !ok {
				continue
			}
			e, found, err := drv.ResolveEntity(ctx, gram, scopes) // the store decides visibility
			if err != nil {
				return nil, err
			}
			if found && !seen[e.ID] {
				seen[e.ID] = true
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// graphLane resolves the query's entities and returns the records naming
// them (the graph lane) and the records naming their NEIGHBOURS one edge
// out (the graph-1hop lane).
func (s *System) graphLane(ctx context.Context, drv driver, query string, limit int, scopes []string) (direct, hop []string, err error) {
	q := textutil.NormalizeText(query)
	if q == "" {
		return nil, nil, nil
	}
	matched, err := s.matchEntities(ctx, drv, q, scopes)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range matched {
		page, err := drv.RecordsMentioning(ctx, e.ID, limit, "", scopes)
		if err != nil {
			return nil, nil, err
		}
		for _, r := range page.Items {
			direct = append(direct, r.ID)
		}
		sub, err := drv.Neighborhood(ctx, e.ID, 1, nil, limit, scopes)
		if err != nil {
			return nil, nil, err
		}
		if err := drv.FillRelationshipSummary(ctx, sub.Edges); err != nil { // no hop through a candidate (B10)
			return nil, nil, err
		}
		candidate := map[string]bool{}
		for _, re := range sub.Edges {
			if re.Candidate {
				other := re.To
				if re.To == e.ID {
					other = re.From
				}
				candidate[other] = true
			}
		}
		kept := sub.Nodes[:0]
		for _, n := range sub.Nodes { // one hop out, through corroborated edges only
			if !candidate[n.ID] {
				kept = append(kept, n)
			}
		}
		sub.Nodes = kept
		for _, n := range sub.Nodes {
			if n.ID == e.ID {
				continue
			}
			page, err := drv.RecordsMentioning(ctx, n.ID, limit, "", scopes)
			if err != nil {
				return nil, nil, err
			}
			for _, r := range page.Items {
				if !containsStr(direct, r.ID) {
					hop = append(hop, r.ID)
				}
			}
		}
	}
	return dedupe(direct), dedupe(hop), nil
}
