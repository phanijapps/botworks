package apiconformance

// The whole graph for the map (knowledge-graph D1) over the fixture —
// asserted through the generated client only.

import (
	"context"
	"fmt"

	c "zbot/daemon/apiclient"
)

func scenarioKnowledgeGraph(ctx context.Context, d *Driver) error {
	r, err := d.Client.GetKnowledgeGraphWithResponse(ctx, &c.GetKnowledgeGraphParams{})
	if err != nil || r.JSON200 == nil {
		return fmt.Errorf("graph: %+v (%w)", r, err)
	}
	if r.HTTPResponse.Header.Get("Cache-Control") != "no-store" {
		return fmt.Errorf("the graph route is never cached: %q", r.HTTPResponse.Header.Get("Cache-Control"))
	}
	// The fixture: Acme, pnpm, Vim; Acme → pnpm uses, pnpm → Vim related_to.
	g := r.JSON200
	if len(g.Items) != 3 || len(g.Relationships) != 2 || g.Stats.Entities != 3 || g.Stats.Relationships != 2 || g.Stats.Isolated != 0 {
		return fmt.Errorf("three nodes, two edges, full stats: %+v", g)
	}
	if g.Items[0].Name != "pnpm" || g.Items[0].DegreeIn != 1 || g.Items[0].DegreeOut != 1 {
		return fmt.Errorf("the most connected node leads with its degree: %+v", g.Items[0])
	}
	if *g.Items[0].Realm != "user" || g.Stats.ByRealm["user"] != 3 || g.Stats.ByType["tool"] != 2 || g.Stats.ByBasis["implied"] != 2 {
		return fmt.Errorf("realms, types and basis in the stats (the fixture's lazy citations read implied): %+v", g.Stats)
	}
	// The bound keeps the most connected; edges only between kept nodes; stats stay full.
	one := 1
	if r, err := d.Client.GetKnowledgeGraphWithResponse(ctx, &c.GetKnowledgeGraphParams{Limit: &one}); err != nil || r.JSON200 == nil || len(r.JSON200.Items) != 1 || len(r.JSON200.Relationships) != 0 || r.JSON200.Stats.Entities != 3 {
		return fmt.Errorf("bound to one node: %+v (%w)", r.JSON200, err)
	}
	bad := 5001
	if r, err := d.Client.GetKnowledgeGraphWithResponse(ctx, &c.GetKnowledgeGraphParams{Limit: &bad}); err != nil || r.JSON400 == nil {
		return fmt.Errorf("over the bound → 400: %+v (%w)", r, err)
	}
	return nil
}
