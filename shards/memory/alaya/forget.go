package alaya

import (
	"context"

	"zbot/zh/domain"
)

// Operator forget (R4). The drivers do the removal and the reference
// cleanup; the service guards (an unknown id is a not-found refusal, never
// a silent 200) and emits one event per forget — ids only, never content.

// The operator forget tools, as the Timeline events name them.
const (
	ToolForgetRecord       = "forget_record"
	ToolForgetEntity       = "forget_entity"
	ToolForgetRelationship = "forget_relationship"
	ToolForgetRealm        = "forget_realm"
	ToolRetypeEntity       = "entity_retype" // B2
)

func (s *System) forgetWith(ctx context.Context, tool, id string, op func(driver) (domain.ForgetCounts, error)) (domain.ForgetCounts, error) {
	var counts domain.ForgetCounts
	err := s.withDriver(func(drv driver) error {
		c, err := op(drv)
		if err != nil {
			return err
		}
		counts = c
		s.dropEntityIndex() // a forget can remove entities (C1)
		s.emit(ctx, tool, "success", "", []string{id}, domain.AlayaHostContext{Source: domain.SourceUser, AgentID: "operator", SessionID: OperatorTopic})
		return nil
	})
	return counts, err
}

// ForgetRecord removes one record and every reference to it.
func (s *System) ForgetRecord(ctx context.Context, id string) (domain.ForgetCounts, error) {
	return s.forgetWith(ctx, ToolForgetRecord, id, func(drv driver) (domain.ForgetCounts, error) { return drv.ForgetRecord(ctx, id) })
}

// ForgetEntity removes one entity with its edges, their ledger rows and
// every mention of it.
func (s *System) ForgetEntity(ctx context.Context, id string) (domain.ForgetCounts, error) {
	return s.forgetWith(ctx, ToolForgetEntity, id, func(drv driver) (domain.ForgetCounts, error) { return drv.ForgetEntity(ctx, id) })
}

// ForgetRelationship removes one edge and its ledger rows.
func (s *System) ForgetRelationship(ctx context.Context, id string) (domain.ForgetCounts, error) {
	return s.forgetWith(ctx, ToolForgetRelationship, id, func(drv driver) (domain.ForgetCounts, error) { return drv.ForgetRelationship(ctx, id) })
}

// ForgetRealm removes everything in a realm (the ward-deletion cascade, R3).
func (s *System) ForgetRealm(ctx context.Context, realm domain.MemoryRealm) (domain.ForgetCounts, error) {
	if realm == "" || realm == domain.RealmUser || realm == domain.RealmShared {
		return domain.ForgetCounts{}, domain.NewAlayaError(domain.ErrInvalidInput, "the %q realm cannot be forgotten as a whole", realm)
	}
	return s.forgetWith(ctx, ToolForgetRealm, string(realm), func(drv driver) (domain.ForgetCounts, error) { return drv.ForgetRealm(ctx, realm) })
}

// PruneSupersededResourceRows removes the resource index's tombstones (C2):
// every boot rewrite supersedes the previous index and nothing ever removed
// them — nearly all of the table at the time. Called once at boot and after each index
// rewrite. Not an operator forget: no event, nothing an agent or the user
// wrote.
func (s *System) PruneSupersededResourceRows(ctx context.Context) (int, error) {
	n := 0
	err := s.withDriver(func(drv driver) error {
		var err error
		n, err = drv.PruneSupersededResourceRows(ctx)
		return err
	})
	return n, err
}

// RecomputeEntityCounts resets every entity's mention_count to what the
// active records say (B4) — once at boot.
func (s *System) RecomputeEntityCounts(ctx context.Context) (int, error) {
	n := 0
	err := s.withDriver(func(drv driver) error {
		var err error
		n, err = drv.RecomputeEntityCounts(ctx)
		return err
	})
	return n, err
}
