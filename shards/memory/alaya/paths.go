package alaya

import (
	"context"
	"sort"

	"zbot/zh/domain"
)

// Bounded paths (knowledge-graph Q1): "how is X connected to Y" — the
// first graph QUESTION the store answers. A breadth-first search over the
// neighbourhood reads (no graph algorithm extension needed at this scale:
// hundreds of entities today, low thousands ahead), bounded, scoped, shortest
// first. Each path is the entities and edges it passes through.

const (
	// PathsMaxHops is the longest path searched.
	PathsMaxHops = 4
	// pathsMaxResults and pathsMaxVisited bound the search; past either the
	// answer is marked truncated, never silently cut.
	pathsMaxResults = 64
	pathsMaxVisited = 256
)

// KnowledgePaths is the answer: every path found, shortest first.
type KnowledgePaths struct {
	Paths     []domain.Subgraph
	Truncated bool
}

// Paths finds every path from `from` to `to` through Relates edges within
// `scopes`, up to maxHops (1..PathsMaxHops; 0 is 3). Either endpoint may be
// a name, an alias or an id; an unknown one is a not-found refusal.
func (s *System) Paths(ctx context.Context, from, to string, maxHops int, scopes []string) (KnowledgePaths, error) {
	s.mu.Lock()
	drv := s.store
	s.mu.Unlock()
	if drv == nil {
		return KnowledgePaths{}, closedErr
	}
	if maxHops <= 0 {
		maxHops = 3
	}
	if maxHops > PathsMaxHops {
		maxHops = PathsMaxHops
	}
	a, ok, err := drv.ResolveEntity(ctx, from, scopes)
	if err != nil {
		return KnowledgePaths{}, err
	}
	if !ok {
		return KnowledgePaths{}, domain.NewAlayaError(domain.ErrNotFound, "no entity %q in the readable realms", from)
	}
	b, ok, err := drv.ResolveEntity(ctx, to, scopes)
	if err != nil {
		return KnowledgePaths{}, err
	}
	if !ok {
		return KnowledgePaths{}, domain.NewAlayaError(domain.ErrNotFound, "no entity %q in the readable realms", to)
	}
	out := KnowledgePaths{Paths: []domain.Subgraph{}}
	if a.ID == b.ID {
		out.Paths = append(out.Paths, domain.Subgraph{Nodes: []domain.Entity{a}})
		return out, nil
	}
	// Breadth-first over partial paths; a node is expanded once per depth.
	type partial struct {
		nodes []domain.Entity
		edges []domain.Relationship
	}
	frontier := []partial{{nodes: []domain.Entity{a}}}
	visited := map[string]bool{a.ID: true}
	for hop := 0; hop < maxHops && len(frontier) > 0; hop++ {
		var next []partial
		expanded := map[string]bool{}
		for _, p := range frontier {
			head := p.nodes[len(p.nodes)-1]
			if expanded[head.ID] {
				continue
			}
			expanded[head.ID] = true
			sub, err := drv.Neighborhood(ctx, head.ID, 1, nil, pathsMaxVisited, scopes)
			if err != nil {
				return KnowledgePaths{}, err
			}
			if err := drv.FillRelationshipSummary(ctx, sub.Edges); err != nil { // candidates are never a step on a path (B10)
				return KnowledgePaths{}, err
			}
			for _, e := range sub.Edges {
				if e.Candidate {
					continue
				}
				if e.From != head.ID {
					continue // a path FOLLOWS edge direction: an edge pointing at the head is not a way out
				}
				other := e.To
				if other == a.ID {
					continue // no path revisits the start
				}
				var node *domain.Entity
				for i := range sub.Nodes {
					if sub.Nodes[i].ID == other {
						node = &sub.Nodes[i]
						break
					}
				}
				if node == nil {
					continue
				}
				np := partial{nodes: append(append([]domain.Entity{}, p.nodes...), *node), edges: append(append([]domain.Relationship{}, p.edges...), e)}
				if other == b.ID {
					out.Paths = append(out.Paths, domain.Subgraph{Nodes: np.nodes, Edges: np.edges})
					if len(out.Paths) >= pathsMaxResults {
						out.Truncated = true
						sortPaths(out.Paths)
						return out, nil
					}
					continue
				}
				if visited[other] {
					continue // a shorter route to it was already expanded
				}
				visited[other] = true
				if len(visited) > pathsMaxVisited {
					out.Truncated = true
					sortPaths(out.Paths)
					return out, nil
				}
				next = append(next, np)
			}
		}
		frontier = next
	}
	sortPaths(out.Paths)
	return out, nil
}

// sortPaths orders shortest first, then by the first entity's name.
func sortPaths(paths []domain.Subgraph) {
	sort.SliceStable(paths, func(i, j int) bool {
		if len(paths[i].Edges) != len(paths[j].Edges) {
			return len(paths[i].Edges) < len(paths[j].Edges)
		}
		for k := range paths[i].Edges {
			if paths[i].Edges[k].ID != paths[j].Edges[k].ID {
				return paths[i].Edges[k].ID < paths[j].Edges[k].ID
			}
		}
		return false
	})
}
