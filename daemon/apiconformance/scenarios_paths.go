package apiconformance

// The graph question (knowledge-graph Q1): the bounded paths between two
// entities of the fixture — Acme uses pnpm, pnpm relates to Vim — asserted
// through the generated client only.

import (
	"context"
	"fmt"

	c "zbot/daemon/apiclient"
)

func scenarioKnowledgePaths(ctx context.Context, d *Driver) error {
	hops := 3
	r, err := d.Client.QueryKnowledgePathsWithResponse(ctx, c.QueryKnowledgePathsJSONRequestBody{From: "Acme", To: "Vim", MaxHops: &hops})
	if err != nil || r.JSON200 == nil {
		return fmt.Errorf("paths: %+v (%w)", r, err)
	}
	if r.HTTPResponse.Header.Get("Cache-Control") != "no-store" {
		return fmt.Errorf("the paths route is never cached: %q", r.HTTPResponse.Header.Get("Cache-Control"))
	}
	// Acme → pnpm → Vim is the fixture's two-hop path (Acme → pnpm uses; pnpm → Vim related_to).
	if len(r.JSON200.Paths) != 1 || len(r.JSON200.Paths[0].Relationships) != 2 || r.JSON200.Truncated {
		return fmt.Errorf("one two-hop path Acme → pnpm → Vim: %+v", r.JSON200)
	}
	p := r.JSON200.Paths[0]
	if p.Relationships[0].Type != "uses" || p.Relationships[1].Type != "related_to" || len(p.Entities) != 3 || p.Entities[1].Name != "pnpm" {
		return fmt.Errorf("the path's edges and nodes: %+v", p)
	}
	// Edges are directed: the fixture's two edges both point away from Acme, so
	// the reverse questions are empty answers — never an error.
	for _, q := range [][2]string{{"pnpm", "Acme"}, {"Vim", "Acme"}, {"Vim", "pnpm"}} {
		if r, err := d.Client.QueryKnowledgePathsWithResponse(ctx, c.QueryKnowledgePathsJSONRequestBody{From: q[0], To: q[1], MaxHops: &hops}); err != nil || r.JSON200 == nil || len(r.JSON200.Paths) != 0 {
			return fmt.Errorf("edges are directed — %s → %s has no path: %+v (%w)", q[0], q[1], r.JSON200, err)
		}
	}
	if r, err := d.Client.QueryKnowledgePathsWithResponse(ctx, c.QueryKnowledgePathsJSONRequestBody{From: "Acme", To: "pnpm", MaxHops: &hops}); err != nil || r.JSON200 == nil || len(r.JSON200.Paths) != 1 || len(r.JSON200.Paths[0].Relationships) != 1 {
		return fmt.Errorf("the direct edge: %+v (%w)", r.JSON200, err)
	}
	if r, err := d.Client.QueryKnowledgePathsWithResponse(ctx, c.QueryKnowledgePathsJSONRequestBody{From: "Acme", To: "ghost"}); err != nil || r.JSON404 == nil {
		return fmt.Errorf("an unknown endpoint: %+v (%w)", r, err)
	}
	bad := 9
	if r, err := d.Client.QueryKnowledgePathsWithResponse(ctx, c.QueryKnowledgePathsJSONRequestBody{From: "Acme", To: "Vim", MaxHops: &bad}); err != nil || r.JSON400 == nil {
		return fmt.Errorf("nine hops → 400: %+v (%w)", r, err)
	}
	return nil
}
