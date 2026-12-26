package alaya

// The read surface of the Memory view (memory-browse): the agent's own
// reads, minus what an operator must never see by accident. Everything
// here is BELOW Dispatch — no tool event, no agent provenance, no host
// embedding (the producer embeds the query itself when one is attached).
// Read-only: nothing in this file writes.

import (
	"context"

	"zbot/zh/domain"
)

// operatorScopes reads every realm — the browse surface's scope (R1).
var operatorScopes = []string{domain.ScopeOperator}

// BrowseHistoryMax bounds the revision chain the browse surface walks.
const BrowseHistoryMax = 20

// BrowseRecall is the agent's recall for the same arguments — the same
// pipeline, filters and ranking — with the daemon-internal resource-index
// kinds dropped (the tool path's drop, after ranking).
func (s *System) BrowseRecall(ctx context.Context, req domain.RecallRequest) (domain.Page[domain.RecallHit], error) {
	req.Scopes = operatorScopes // the browse surface is the OPERATOR's: every realm, legacy included (R1)
	page, err := s.Recall(ctx, req, domain.AlayaHostContext{})
	if err != nil {
		return page, err
	}
	page.Items = dropResourceHits(page.Items)
	return page, nil
}

// BrowseAbout is About with the resource-index kinds dropped from the
// records. The entity resolution (and its subject fallback) is unchanged:
// the server decides what a nil or non-matching anchor means.
func (s *System) BrowseAbout(ctx context.Context, req domain.ExploreRequest) (domain.Dossier, error) {
	req.Scopes = operatorScopes
	d, err := s.About(ctx, req)
	if err != nil {
		return d, err
	}
	out := d.Records.Items[:0:0]
	for _, r := range d.Records.Items {
		if !r.Kind.IsResourceKind() {
			out = append(out, r)
		}
	}
	d.Records.Items = out
	return d, nil
}

// BrowseHistory walks a record's revision chain from the anchor BOTH ways
// — `supersedes` backwards to the original, `superseded_by` forwards to
// the latest correction — and returns it oldest first, bounded at
// BrowseHistoryMax. found is false for an unknown id or a resource-index
// anchor (the operator may not read the daemon's index through it).
// Normal writes never fork or cycle (a record is superseded once); the
// visited set is defense against malformed data.
func (s *System) BrowseHistory(ctx context.Context, id string) (chain []domain.MemoryRecord, truncated bool, found bool, err error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return nil, false, false, closedErr
	}
	anchor, ok, err := browseRecord(ctx, drv, id)
	if err != nil || !ok {
		return nil, false, false, err
	}
	seen := map[string]bool{anchor.ID: true} // guards against malformed data (a normal chain never forks or cycles)
	// backwards: the records this one superseded
	back, err := walk(ctx, drv, anchor, seen, func(r domain.MemoryRecord) string { return r.Supersedes }, BrowseHistoryMax-1)
	if err != nil {
		return nil, false, false, err
	}
	// forwards: the corrections — only the room the backward walk left
	fwd, err := walk(ctx, drv, anchor, seen, func(r domain.MemoryRecord) string { return r.SupersededBy }, BrowseHistoryMax-1-len(back))
	if err != nil {
		return nil, false, false, err
	}
	// truncated when either END still points at a readable revision the bound
	// left out — the end of a direction is its last walked record, or the
	// ANCHOR itself when that direction was cut short before its first step
	// (G2b P1-2: a full backward walk leaves the forward end at the anchor)
	truncated = false
	type end struct {
		rec     domain.MemoryRecord
		pointer string
	}
	backEnd, fwdEnd := end{anchor, anchor.Supersedes}, end{anchor, anchor.SupersededBy}
	if len(back) > 0 {
		backEnd = end{back[len(back)-1], back[len(back)-1].Supersedes}
	}
	if len(fwd) > 0 {
		fwdEnd = end{fwd[len(fwd)-1], fwd[len(fwd)-1].SupersededBy}
	}
	ends := []end{backEnd, fwdEnd}
	for _, e := range ends {
		if e.pointer == "" || seen[e.pointer] {
			continue
		}
		if _, more, err := browseRecord(ctx, drv, e.pointer); err != nil {
			return nil, false, false, err
		} else if more {
			truncated = true
		}
	}
	// oldest first: the backward walk reversed, the anchor, then the corrections
	chain = make([]domain.MemoryRecord, 0, len(back)+1+len(fwd))
	for i := len(back) - 1; i >= 0; i-- {
		chain = append(chain, back[i])
	}
	chain = append(chain, anchor)
	chain = append(chain, fwd...)
	return chain, truncated, true, nil
}

// walk follows `next` from the anchor up to `max` steps, skipping ids
// already seen; it stops early at a dangling or unreadable pointer.
func walk(ctx context.Context, drv driver, from domain.MemoryRecord, seen map[string]bool, next func(domain.MemoryRecord) string, max int) ([]domain.MemoryRecord, error) {
	var out []domain.MemoryRecord
	cur := from
	for len(out) < max {
		ptr := next(cur)
		if ptr == "" || seen[ptr] {
			break
		}
		rec, ok, err := browseRecord(ctx, drv, ptr)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		seen[rec.ID] = true
		out = append(out, rec)
		cur = rec
	}
	return out, nil
}

// browseRecord reads one record by id through the history read; a
// resource-index record reads as unknown.
func browseRecord(ctx context.Context, drv driver, id string) (domain.MemoryRecord, bool, error) {
	page, err := drv.ListRecords(ctx, domain.HistoryRequest{IDs: []string{id}, Limit: 1, Scopes: operatorScopes})
	if err != nil {
		return domain.MemoryRecord{}, false, err
	}
	if len(page.Items) == 0 || page.Items[0].Kind.IsResourceKind() {
		return domain.MemoryRecord{}, false, nil
	}
	return page.Items[0], true, nil
}
