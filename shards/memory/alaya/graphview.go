package alaya

import (
	"context"
	"sort"

	"zbot/zh/domain"
)

// The whole graph for the map (knowledge-graph D1): every entity and edge
// the caller may read, bounded. Over the node bound the MOST CONNECTED are
// kept (degree, then mentions); edges are included only between kept nodes;
// the stats are over the FULL graph regardless, so the map can say
// "showing N of M". Built from the existing reads — the driver adds
// degree and record counts in one pass each; no new storage.

// GraphNode is an entity as the map needs it: the row plus its degree and
// the number of active records naming it.
type GraphNode struct {
	domain.Entity
	DegreeIn  int `json:"degree_in"`
	DegreeOut int `json:"degree_out"`
	Records   int `json:"records"`
	// What the dream left here (knowledge-graph F): the records naming the
	// entity that are flagged stale, and those that are open proposals for
	// the operator. The map dims a body with the former, marks one with the
	// latter.
	Stale    int `json:"stale_records"`
	Proposed int `json:"proposed_records"`
}

// GraphStats is the FULL graph's shape.
type GraphStats struct {
	Entities             int            `json:"entities"`
	Relationships        int            `json:"relationships"`
	Isolated             int            `json:"isolated"`
	ByType               map[string]int `json:"by_type"`
	ByRealm              map[string]int `json:"by_realm"`
	ByBasis              map[string]int `json:"by_basis"`
	ProposalsPending     int            `json:"proposals_pending"`
	DeadLetteredSessions int            `json:"dead_lettered_sessions"`
}

// KnowledgeGraph is the map's payload.
type KnowledgeGraph struct {
	Items         []GraphNode           `json:"items"`
	Relationships []domain.Relationship `json:"relationships"`
	Stats         GraphStats            `json:"stats"`
}

// realmKey names a realm in the stats; an unassigned row reads "(none)".
func realmKey(r domain.MemoryRealm) string {
	if r == "" {
		return "(none)"
	}
	return string(r)
}

// graphNodeMax is the hard node bound (the contract's maximum).
const graphNodeMax = 5000

// GraphView answers the map: nodes ranked by connectivity, the edges
// between them, and the full graph's stats — all within `scopes`.
func (s *System) GraphView(ctx context.Context, limit int, includeCandidates bool, scopes []string) (KnowledgeGraph, error) {
	s.mu.Lock()
	drv := s.store
	s.mu.Unlock()
	if drv == nil {
		return KnowledgeGraph{}, closedErr
	}
	if limit <= 0 || limit > graphNodeMax {
		limit = graphNodeMax
	}
	set := resolveScopes(scopes)
	out := KnowledgeGraph{Items: []GraphNode{}, Relationships: []domain.Relationship{}}

	page, err := drv.SearchEntities(ctx, domain.EntitySearchRequest{Limit: graphNodeMax, Scopes: scopes})
	if err != nil {
		return out, err
	}
	// Every edge the caller may read (operator scope sees all; a ward's own
	// only), with its summary — basis counts, support, candidate.
	edges, err := drv.ListRelationships(ctx, graphNodeMax*4)
	if err != nil {
		return out, err
	}
	if err := drv.FillRelationshipSummary(ctx, edges); err != nil {
		return out, err
	}
	degIn, degOut := map[string]int{}, map[string]int{}
	var keptEdges []domain.Relationship
	stats := GraphStats{ByType: map[string]int{}, ByRealm: map[string]int{}, ByBasis: map[string]int{}}
	for _, e := range edges {
		if e.Realm != "" && !set.SeesRecord(e.Realm) {
			continue
		}
		if e.Candidate && !includeCandidates {
			continue
		}
		keptEdges = append(keptEdges, e)
		degOut[e.From]++
		degIn[e.To]++
		stats.Relationships++
		for b, n := range e.Basis {
			stats.ByBasis[b] += n
		}
	}
	// The nodes: degree and the records naming each (bounded at 1000 per
	// node — a count, not a page), then the most connected kept. by_realm
	// counts NODES (the map colours nodes by realm); each edge carries its own.
	stale := recordCountsByEntity(ctx, drv, scopes, TagStale)
	proposed := recordCountsByEntity(ctx, drv, scopes, TagMergeCandidate)
	for id, n := range recordCountsByEntity(ctx, drv, scopes, TagDreamCorrection) {
		proposed[id] += n
	}
	nodes := make([]GraphNode, 0, len(page.Items))
	for _, e := range page.Items {
		n := GraphNode{Entity: e, DegreeIn: degIn[e.ID], DegreeOut: degOut[e.ID], Stale: stale[e.ID], Proposed: proposed[e.ID]}
		if recs, err := drv.RecordsMentioning(ctx, e.ID, 1000, "", scopes); err == nil {
			n.Records = len(recs.Items)
		}
		stats.Entities++
		stats.ByType[string(e.Type)]++
		stats.ByRealm[realmKey(e.Realm)]++
		if n.DegreeIn+n.DegreeOut == 0 {
			stats.Isolated++
		}
		nodes = append(nodes, n)
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i].DegreeIn+nodes[i].DegreeOut, nodes[j].DegreeIn+nodes[j].DegreeOut
		if a != b {
			return a > b
		}
		if nodes[i].MentionCount != nodes[j].MentionCount {
			return nodes[i].MentionCount > nodes[j].MentionCount
		}
		return nodes[i].Name < nodes[j].Name
	})
	if len(nodes) > limit {
		nodes = nodes[:limit]
	}
	kept := map[string]bool{}
	for _, n := range nodes {
		kept[n.ID] = true
	}
	for _, e := range keptEdges {
		if kept[e.From] && kept[e.To] {
			out.Relationships = append(out.Relationships, e)
		}
	}
	if pending, err := drv.CountOntologyTypes(ctx, domain.TypeProposed); err == nil {
		stats.ProposalsPending = pending
	}
	if markers, err := drv.DistillationMarkers(ctx); err == nil {
		for _, m := range markers {
			if m.DeadLetter {
				stats.DeadLetteredSessions++
			}
		}
	}
	out.Items = nodes
	out.Stats = stats
	return out, nil
}

// recordCountsByEntity counts, per entity, the active records tagged `tag`
// that name it — one bounded read for the whole graph (the map's state marks).
// A read that fails counts zero: the map's shape never depends on it.
func recordCountsByEntity(ctx context.Context, drv driver, scopes []string, tag string) map[string]int {
	out := map[string]int{}
	page, err := drv.ListRecords(ctx, domain.HistoryRequest{Scopes: scopes, ActiveOnly: true, Tags: []string{tag}, Limit: 1000})
	if err != nil {
		return out
	}
	for _, r := range page.Items {
		for _, id := range r.Entities {
			out[id]++
		}
	}
	return out
}
