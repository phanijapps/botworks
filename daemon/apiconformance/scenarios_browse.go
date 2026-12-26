package apiconformance

// The memory browse scenarios (memory-browse): the agent's reads over the
// fixture's seeded memory, asserted through the generated client only.
import (
	"context"
	"fmt"

	c "zbot/daemon/apiclient"
)

// memory.search (memory-browse): the agent's hybrid recall over the
// fixture's seeded memory — ranked hits with lanes and distiller
// provenance, filters, the typed 400 on a bad kind and a malformed limit,
// the 404 of an unknown history anchor. Generated client only.
func scenarioMemorySearch(ctx context.Context, d *Driver) error {
	kinds := "fact,preference"
	limit := 5
	r, err := d.Client.SearchMemoryRecordsWithResponse(ctx, &c.SearchMemoryRecordsParams{Q: "package manager", Kinds: &kinds, Limit: &limit})
	if err != nil || r.JSON200 == nil {
		return fmt.Errorf("search: %+v (%w)", r, err)
	}
	if len(r.JSON200.Items) == 0 || len(r.JSON200.Items) > 5 {
		return fmt.Errorf("hits: %v (%w)", r, err)
	}
	top := r.JSON200.Items[0]
	if top.Record.Kind != c.MemoryKindFact || top.Record.Provenance.Source != c.MemoryProvenanceSourceDistiller || top.Record.Provenance.SessionId == nil || *top.Record.Provenance.SessionId != "seed-session-1" || len(top.Lanes) == 0 {
		return fmt.Errorf("the seeded fact ranks first with lanes and distiller provenance: %+v", top)
	}
	// a bad kind and a malformed limit are typed 400s; an unknown anchor is 404
	if r, err := d.Client.SearchMemoryRecordsWithResponse(ctx, &c.SearchMemoryRecordsParams{Q: "x", Kinds: ptr("nope")}); err != nil || r.JSON400 == nil || r.JSON400.Code != "invalid_input" {
		return fmt.Errorf("bad kind: %v (%w)", r, err)
	}
	bad := 0
	if r, err := d.Client.SearchMemoryRecordsWithResponse(ctx, &c.SearchMemoryRecordsParams{Q: "x", Limit: &bad}); err != nil || r.JSON400 == nil {
		return fmt.Errorf("limit 0: %+v (%w)", r, err)
	}
	if h, err := d.Client.GetMemoryRecordHistoryWithResponse(ctx, "mem_nope"); err != nil || h.JSON404 == nil {
		return fmt.Errorf("unknown anchor: %+v (%w)", h, err)
	}
	// the revision chain of the seeded, corrected record: the npm original and the pnpm correction, oldest first, not truncated
	if top.Record.Content != "Uses pnpm as the package manager" {
		return fmt.Errorf("the active record is the correction: %q", top.Record.Content)
	}
	h, err := d.Client.GetMemoryRecordHistoryWithResponse(ctx, top.Record.Id)
	if err != nil || h.JSON200 == nil || len(h.JSON200.Items) != 2 || h.JSON200.Truncated || h.JSON200.Items[0].Content != "Uses npm as the package manager" {
		return fmt.Errorf("history: %+v (%w)", h, err)
	}
	return nil
}

// knowledge.entities (memory-browse): prefix search with the coarse root
// and the precise type, the dossier with its records, and the 404 of an
// unknown entity. Generated client only.
func scenarioKnowledgeEntities(ctx context.Context, d *Driver) error {
	kind := "tool"
	r, err := d.Client.SearchKnowledgeEntitiesWithResponse(ctx, &c.SearchKnowledgeEntitiesParams{Q: ptr("pn"), Type: &kind})
	if err != nil || r.JSON200 == nil || len(r.JSON200.Items) != 1 {
		return fmt.Errorf("prefix + root: %+v (%w)", r, err)
	}
	e := r.JSON200.Items[0]
	if e.Name != "pnpm" || e.Type != "tool" || e.OntologyType == nil || *e.OntologyType != "tool" {
		return fmt.Errorf("the seeded entity: %+v", e)
	}
	// the precise type filter (expanded to accepted descendants) answers too — both seeded tools
	if r, err := d.Client.SearchKnowledgeEntitiesWithResponse(ctx, &c.SearchKnowledgeEntitiesParams{OntologyType: ptr("tool")}); err != nil || r.JSON200 == nil || len(r.JSON200.Items) != 2 {
		return fmt.Errorf("precise type: %v (%w)", r, err)
	}
	if r, err := d.Client.SearchKnowledgeEntitiesWithResponse(ctx, &c.SearchKnowledgeEntitiesParams{Type: ptr("other")}); err != nil || r.JSON200 == nil || len(r.JSON200.Items) != 0 {
		return fmt.Errorf("root other has none in the fixture: %v (%w)", r, err)
	}
	depth, lim := 1, 10
	g, err := d.Client.GetKnowledgeEntityWithResponse(ctx, e.Id, &c.GetKnowledgeEntityParams{Depth: &depth, Limit: &lim})
	if err != nil || g.JSON200 == nil {
		return fmt.Errorf("dossier: %v (%w)", g, err)
	}
	// the neighbourhood lists the NEIGHBOURS (the anchor is `entity`): Acme and Vim, both edges
	if g.JSON200.Entity.Id != e.Id || len(g.JSON200.Records.Items) != 1 || len(g.JSON200.Neighborhood.Entities) != 2 || len(g.JSON200.Neighborhood.Relationships) != 2 {
		return fmt.Errorf("dossier: entity %s, records %d, entities %d, relationships %d", g.JSON200.Entity.Id, len(g.JSON200.Records.Items), len(g.JSON200.Neighborhood.Entities), len(g.JSON200.Neighborhood.Relationships))
	}
	rels := map[string]string{}
	for _, rel := range g.JSON200.Neighborhood.Relationships {
		if rel.From == e.Id {
			rels[rel.Type+"→"] = rel.To
		} else if rel.To == e.Id {
			rels[rel.Type+"←"] = rel.From
		}
	}
	if rels["uses←"] == "" || rels["related_to→"] == "" {
		return fmt.Errorf("both seeded relationships meet the entity: %v", rels)
	}
	if g, err := d.Client.GetKnowledgeEntityWithResponse(ctx, "ent_nope", &c.GetKnowledgeEntityParams{}); err != nil || g.JSON404 == nil {
		return fmt.Errorf("unknown entity: %+v (%w)", g, err)
	}
	// the shared cap: limit=1 bounds the records AND the neighbourhood (the
	// fixture has two neighbours — Acme and Vim — and one record; the cap
	// keeps ONE neighbour)
	one := 1
	g, err = d.Client.GetKnowledgeEntityWithResponse(ctx, e.Id, &c.GetKnowledgeEntityParams{Depth: &depth, Limit: &one})
	if err != nil || g.JSON200 == nil {
		return fmt.Errorf("the shared cap: no dossier (%w)", err)
	}
	if len(g.JSON200.Records.Items) != 1 || len(g.JSON200.Neighborhood.Entities) != 1 {
		return fmt.Errorf("the shared cap: records %d, neighbours %d (want 1 and 1)", len(g.JSON200.Records.Items), len(g.JSON200.Neighborhood.Entities))
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

// knowledge.relationship (distill-relations): the seeded edge's detail —
// its summary, its type's definition and status, its contribution with
// the supporting records — and the 404 of an unknown edge. Generated
// client only.
func scenarioKnowledgeRelationship(ctx context.Context, d *Driver) error {
	rk := "organization"
	r, err := d.Client.SearchKnowledgeEntitiesWithResponse(ctx, &c.SearchKnowledgeEntitiesParams{Q: ptr("ac"), Type: &rk})
	if err != nil || r.JSON200 == nil || len(r.JSON200.Items) != 1 {
		return fmt.Errorf("acme: %v (%w)", r, err)
	}
	acme := r.JSON200.Items[0]
	depth, lim := 1, 10
	g, err := d.Client.GetKnowledgeEntityWithResponse(ctx, acme.Id, &c.GetKnowledgeEntityParams{Depth: &depth, Limit: &lim})
	if err != nil || g.JSON200 == nil || len(g.JSON200.Neighborhood.Relationships) != 1 {
		return fmt.Errorf("acme's edge: %v (%w)", g, err)
	}
	edge := g.JSON200.Neighborhood.Relationships[0]
	// The seeded edge's citation ("Uses npm as the package manager") names neither endpoint:
	// recorded at the IMPLIED basis since knowledge-graph B9 — a valid slot, never a stated one.
	if edge.Support != 1 || edge.Basis["implied"] != 1 || edge.TypeStatus != "accepted" || edge.FirstSupportedAt.IsZero() {
		return fmt.Errorf("the edge carries its summary: %+v", edge)
	}
	k, err := d.Client.GetKnowledgeRelationshipWithResponse(ctx, edge.Id, &c.GetKnowledgeRelationshipParams{Limit: &lim})
	if err != nil || k.JSON200 == nil || k.JSON200.Truncated || len(k.JSON200.Contributions) != 1 || k.JSON200.TypeDefinition == "" {
		return fmt.Errorf("detail: %v (%w)", k, err)
	}
	unit := k.JSON200.Contributions[0]
	if unit.Basis != c.Implied || len(unit.RecordIds) != 2 || unit.Records == nil || len(*unit.Records) != 2 {
		return fmt.Errorf("the contribution carries both records: %+v", unit)
	}
	if n, err := d.Client.GetKnowledgeRelationshipWithResponse(ctx, "rel_nope", &c.GetKnowledgeRelationshipParams{}); err != nil || n.JSON404 == nil {
		return fmt.Errorf("unknown edge: %v (%w)", n, err)
	}
	return nil
}
