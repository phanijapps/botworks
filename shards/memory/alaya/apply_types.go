package alaya

// The type helpers of the distillation batch's preparation: the accepted
// keys of a kind (the refusal's list) and a type's coarse root.

import (
	"context"

	"zbot/zh/domain"
)

// acceptedKeysLocked lists the accepted keys of a kind (the refusal's
// "accepted:" list and the correction's choices).
func (s *System) acceptedKeysLocked(ctx context.Context, drv driver, kind domain.OntologyKind) []string {
	page, err := drv.ListOntologyTypes(ctx, string(kind), string(domain.TypeAccepted), 500, "")
	if err != nil {
		return nil
	}
	keys := []string{}
	for _, t := range page.Items {
		keys = append(keys, t.Key)
	}
	return keys
}

// rootOfLocked walks a type's ancestors to its root.
func (s *System) rootOfLocked(ctx context.Context, drv driver, t domain.OntologyType) domain.EntityType {
	chain, err := drv.OntologyAncestors(ctx, t.ID)
	if err != nil || len(chain) == 0 {
		return domain.EntityOther
	}
	root := chain[len(chain)-1]
	if r, _, found, err := drv.GetOntologyType(ctx, root); err == nil && found {
		return domain.EntityType(r.Key)
	}
	return domain.EntityOther
}
