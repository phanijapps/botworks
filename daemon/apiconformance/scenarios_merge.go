package apiconformance

// The operator's merge (knowledge-graph B1 v3) over the fixture — asserted
// through the generated client only. Runs AFTER the scenarios that read the
// seeded entities: it folds Vim into pnpm for real. In the fixture pnpm→Vim
// (related_to) joins the two rows — a self-loop on the survivor, dropped —
// no record cites Vim, and "vim" is a free spelling pnpm gains as an alias.

import (
	"context"
	"fmt"
	"slices"

	c "zbot/daemon/apiclient"
)

func entityIDByName(ctx context.Context, d *Driver, name string) (string, error) {
	r, err := d.Client.SearchKnowledgeEntitiesWithResponse(ctx, &c.SearchKnowledgeEntitiesParams{Q: ptr(name)})
	if err != nil || r.JSON200 == nil {
		return "", fmt.Errorf("search %s: %+v (%w)", name, r, err)
	}
	for _, e := range r.JSON200.Items {
		if e.Name == name {
			return e.Id, nil
		}
	}
	return "", fmt.Errorf("no seeded entity named %s", name)
}

func scenarioMerge(ctx context.Context, d *Driver) error {
	vim, err := entityIDByName(ctx, d, "Vim")
	if err != nil {
		return err
	}
	pnpm, err := entityIDByName(ctx, d, "pnpm")
	if err != nil {
		return err
	}
	before, err := d.Client.GetKnowledgeEntityWithResponse(ctx, pnpm, nil)
	if err != nil || before.JSON200 == nil {
		return fmt.Errorf("pnpm before: %+v (%w)", before, err)
	}
	vimBefore, err := d.Client.GetKnowledgeEntityWithResponse(ctx, vim, nil)
	if err != nil || vimBefore.JSON200 == nil {
		return fmt.Errorf("vim before: %+v (%w)", vimBefore, err)
	}
	// pnpm's spellings are its alone: no candidate.
	if r, err := d.Client.GetKnowledgeEntityDuplicatesWithResponse(ctx, pnpm); err != nil || r.JSON200 == nil || len(r.JSON200.Items) != 0 {
		return fmt.Errorf("pnpm has no duplicate: %+v (%w)", r, err)
	}
	if r, err := d.Client.GetKnowledgeEntityDuplicatesWithResponse(ctx, "ent_nope"); err != nil || r.JSON404 == nil {
		return fmt.Errorf("duplicates of an unknown entity → 404: %+v (%w)", r, err)
	}
	// The refusals, by name.
	if r, err := d.Client.MergeKnowledgeEntityWithResponse(ctx, pnpm, c.MergeKnowledgeEntityJSONRequestBody{Into: pnpm}); err != nil || r.JSON400 == nil {
		return fmt.Errorf("a self-merge → 400: %+v (%w)", r, err)
	}
	if r, err := d.Client.MergeKnowledgeEntityWithResponse(ctx, "ent_nope", c.MergeKnowledgeEntityJSONRequestBody{Into: pnpm}); err != nil || r.JSON404 == nil {
		return fmt.Errorf("an unknown entity → 404: %+v (%w)", r, err)
	}
	if r, err := d.Client.MergeKnowledgeEntityWithResponse(ctx, pnpm, c.MergeKnowledgeEntityJSONRequestBody{Into: "ent_nope"}); err != nil || r.JSON404 == nil {
		return fmt.Errorf("an unknown survivor → 404: %+v (%w)", r, err)
	}
	// The merge: the edge between them is dropped, nothing else moves, and pnpm gains "vim".
	r, err := d.Client.MergeKnowledgeEntityWithResponse(ctx, vim, c.MergeKnowledgeEntityJSONRequestBody{Into: pnpm})
	if err != nil || r.JSON200 == nil {
		return fmt.Errorf("merge: %+v (%w)", r, err)
	}
	out := r.JSON200
	if out.Into != pnpm || out.Folded != vim || out.Records != 0 || out.Edges != 0 || out.DroppedEdges != 1 || out.Aliases != 1 {
		return fmt.Errorf("what moved: %+v", out)
	}
	if g, err := d.Client.GetKnowledgeEntityWithResponse(ctx, vim, nil); err != nil || g.JSON404 == nil {
		return fmt.Errorf("the folded row is gone: %+v (%w)", g, err)
	}
	after, err := d.Client.GetKnowledgeEntityWithResponse(ctx, pnpm, nil)
	if err != nil || after.JSON200 == nil {
		return fmt.Errorf("pnpm after: %+v (%w)", after, err)
	}
	if after.JSON200.Entity.Aliases == nil || !slices.Contains(*after.JSON200.Entity.Aliases, "vim") {
		return fmt.Errorf("pnpm carries the folded row's name as an alias: %v", after.JSON200.Entity.Aliases)
	}
	if after.JSON200.Entity.MentionCount != before.JSON200.Entity.MentionCount+vimBefore.JSON200.Entity.MentionCount {
		return fmt.Errorf("the mention counts fold: pnpm %d + vim %d, after %d", before.JSON200.Entity.MentionCount, vimBefore.JSON200.Entity.MentionCount, after.JSON200.Entity.MentionCount)
	}
	// The edge through Vim joined pnpm's: one Acme→pnpm (uses), none through Vim.
	for _, rel := range after.JSON200.Neighborhood.Relationships {
		if rel.From == vim || rel.To == vim {
			return fmt.Errorf("an edge still runs through the folded row: %+v", rel)
		}
	}
	return nil
}
