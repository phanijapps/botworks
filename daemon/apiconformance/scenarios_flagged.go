package apiconformance

// The flagged list scenario (knowledge-graph F — the dream flags, the
// operator decides): the seed plants a stale and a consolidated record
// beside its proposals; the listing counts them; the operator deletes the
// stale one in bulk and keeps the consolidated one; the bounds and the one
// refusal are by name. Runs BEFORE memory.proposals, which consumes the
// seeded proposals.

import (
	"context"
	"fmt"

	c "zbot/daemon/apiclient"
	"zbot/zh/domain"
)

func flaggedWhere(list *c.FlaggedList, content string) *c.FlaggedRecord {
	for i := range list.Items {
		if list.Items[i].Record.Content == content {
			return &list.Items[i]
		}
	}
	return nil
}

func scenarioFlagged(ctx context.Context, d *Driver) error {
	frames, errs, stop, err := d.Stream(ctx, domain.OperatorTopic)
	if err != nil {
		return fmt.Errorf("the operator topic must stream: %w", err)
	}
	defer stop()

	// The listing: what the dream flagged, every flag counted.
	r, err := d.Client.ListFlaggedMemoryWithResponse(ctx)
	if err != nil || r.JSON200 == nil {
		return fmt.Errorf("flagged: %+v (%w)", r, err)
	}
	list := r.JSON200
	if list.Counts.Stale != 1 || list.Counts.Consolidated < 1 || list.Counts.MergeCandidate < 2 || list.Counts.Correction != 1 {
		return fmt.Errorf("the seed's flags are counted: %+v", list.Counts)
	}
	notebook := flaggedWhere(list, "Keeps a field notebook by the desk")
	tea := flaggedWhere(list, "Prefers tea over coffee")
	if notebook == nil || len(notebook.Flags) != 1 || notebook.Flags[0] != c.MemoryFlag("stale") || tea == nil {
		return fmt.Errorf("the stale and the consolidated records are listed with their flags: %+v", list.Items)
	}
	// The tab's count rides the health answer the Memory view already reads.
	hl, err := d.Client.GetHealthWithResponse(ctx)
	if err != nil || hl.JSON200 == nil || hl.JSON200.Memory == nil || hl.JSON200.Memory.Flagged == nil || hl.JSON200.Memory.Flagged.Count != len(list.Items) || hl.JSON200.Memory.Flagged.Capped {
		return fmt.Errorf("health carries the flagged count: %+v (%w)", hl.JSON200, err)
	}

	// Delete: the bulk forget takes the stale record, skips an unknown id,
	// and says so on the operator topic.
	g, err := d.Client.ForgetMemoryRecordsWithResponse(ctx, c.RecordIds{Ids: []string{notebook.Record.Id, "mem_nope"}})
	if err != nil || g.JSON200 == nil || g.JSON200.Forgotten != 1 || g.JSON200.Unknown != 1 || g.JSON200.Records != 1 {
		return fmt.Errorf("one forgotten, one unknown: %+v (%w)", g.JSON200, err)
	}
	if err := awaitTool(frames, errs, "forget_record"); err != nil {
		return err
	}
	if h, err := d.Client.SearchMemoryRecordsWithResponse(ctx, &c.SearchMemoryRecordsParams{Q: "field notebook", IncludeEnded: ptr(true)}); err != nil || h.JSON200 == nil {
		return fmt.Errorf("records: %+v (%w)", h, err)
	} else {
		for _, it := range h.JSON200.Items {
			if it.Record.Content == "Keeps a field notebook by the desk" {
				return fmt.Errorf("a forgotten record is gone, ended or not")
			}
		}
	}

	// Keep: the consolidated flag goes; the record stays.
	k, err := d.Client.UnflagMemoryRecordsWithResponse(ctx, c.UnflagRequest{Ids: []string{tea.Record.Id}, Flag: "consolidated"})
	if err != nil || k.JSON200 == nil || k.JSON200.Unflagged != 1 || k.JSON200.Unknown != 0 {
		return fmt.Errorf("kept: %+v (%w)", k.JSON200, err)
	}
	if err := awaitTool(frames, errs, "unflag_records"); err != nil {
		return err
	}
	r, err = d.Client.ListFlaggedMemoryWithResponse(ctx)
	if err != nil || r.JSON200 == nil || r.JSON200.Counts.Stale != 0 || r.JSON200.Counts.Consolidated != list.Counts.Consolidated-1 || flaggedWhere(r.JSON200, "Prefers tea over coffee") != nil {
		return fmt.Errorf("after the decisions: stale gone, one fewer consolidated: %+v (%w)", r.JSON200, err)
	}
	if hl, err = d.Client.GetHealthWithResponse(ctx); err != nil || hl.JSON200 == nil || hl.JSON200.Memory == nil || hl.JSON200.Memory.Flagged == nil || hl.JSON200.Memory.Flagged.Count != len(list.Items)-2 {
		return fmt.Errorf("health's count followed the decisions: %+v (%w)", hl.JSON200, err)
	}

	// Refusals by name: nothing named, too much, a correction kept, and an unknown id counted.
	if b, err := d.Client.ForgetMemoryRecordsWithResponse(ctx, c.RecordIds{Ids: []string{}}); err != nil || b.JSON400 == nil {
		return fmt.Errorf("an empty list is 400: %+v (%w)", b, err)
	}
	if b, err := d.Client.ForgetMemoryRecordsWithResponse(ctx, c.RecordIds{Ids: make([]string, 201)}); err != nil || b.JSON400 == nil {
		return fmt.Errorf("more than 200 is 400: %+v (%w)", b, err)
	}
	if b, err := d.Client.UnflagMemoryRecordsWithResponse(ctx, c.UnflagRequest{Ids: []string{tea.Record.Id}, Flag: "correction"}); err != nil || b.JSON400 == nil {
		return fmt.Errorf("a correction is decided, not kept: %+v (%w)", b, err)
	}
	if b, err := d.Client.UnflagMemoryRecordsWithResponse(ctx, c.UnflagRequest{Ids: []string{"mem_nope"}, Flag: "stale"}); err != nil || b.JSON200 == nil || b.JSON200.Unflagged != 0 || b.JSON200.Unknown != 1 {
		return fmt.Errorf("an unknown id is skipped and counted: %+v (%w)", b.JSON200, err)
	}
	return nil
}
