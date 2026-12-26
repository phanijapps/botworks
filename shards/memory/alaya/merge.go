package alaya

import (
	"context"

	"zbot/zh/domain"
)

// ToolMergeEntity is the operator's merge of one entity into another
// (knowledge-graph B1 v3).
const ToolMergeEntity = "entity_merge"

// MergeEntity folds one entity into another: one driver transaction moves
// every record, edge and unit, folds the count and the free aliases, and
// deletes the folded row; one event names both ids (rule 4). The operator's
// correction surface — the distiller never merges.
func (s *System) MergeEntity(ctx context.Context, from, to string) (domain.MergeOutcome, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return domain.MergeOutcome{}, closedErr
	}
	s.dropEntityIndex() // entities and their mentions moved (C1)
	out, err := drv.MergeEntities(ctx, from, to)
	if err != nil {
		return domain.MergeOutcome{}, err
	}
	s.emit(ctx, ToolMergeEntity, "success", "", []string{from, to}, domain.AlayaHostContext{Source: domain.SourceUser, AgentID: "operator", SessionID: OperatorTopic})
	return out, nil
}

// EntityDuplicates lists the rows a merge would fold `id` into: every other
// entity that claims its name or one of its aliases — `Acme` beside
// `Acme Corporation`, `notes` beside `notes-wiki` — each with the
// spellings they share, which is why it is a candidate. Read-only; the
// operator's view (every realm).
func (s *System) EntityDuplicates(ctx context.Context, id string) ([]domain.EntityDuplicate, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return nil, closedErr
	}
	e, found, err := drv.ResolveEntity(ctx, id, []string{domain.ScopeOperator})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, domain.NewAlayaError(domain.ErrNotFound, "no entity %s", id)
	}
	spellings := append([]string{e.Name}, e.Aliases...)
	claims, err := drv.EntityClaimants(ctx, spellings)
	if err != nil {
		return nil, err
	}
	byID := map[string]*domain.EntityDuplicate{}
	var order []string
	for _, sp := range spellings {
		c := claims[sp]
		for _, cid := range append(append([]string(nil), c.Canonical...), c.Aliases...) {
			if cid == id {
				continue
			}
			if byID[cid] != nil {
				byID[cid].Shared = appendUnique(byID[cid].Shared, sp)
				continue
			}
			other, ok, err := drv.ResolveEntity(ctx, cid, []string{domain.ScopeOperator})
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			byID[cid] = &domain.EntityDuplicate{Entity: other, Shared: []string{sp}}
			order = append(order, cid)
		}
	}
	out := make([]domain.EntityDuplicate, 0, len(order))
	for _, cid := range order {
		out = append(out, *byID[cid])
	}
	return out, nil
}
