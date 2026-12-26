package apiconformance

// The operator forget scenario (knowledge-graph R4): the routes refuse by
// name what they must and mutate nothing of the fixture — asserted through
// the generated client only.

import (
	"context"
	"fmt"

	c "zbot/daemon/apiclient"
)

func scenarioForget(ctx context.Context, d *Driver) error {
	// An unknown record / entity / edge is the typed 404, never a silent 200.
	if r, err := d.Client.ForgetMemoryRecordWithResponse(ctx, "mem_nope"); err != nil || r.JSON404 == nil {
		return fmt.Errorf("unknown record: %+v (%w)", r, err)
	}
	if r, err := d.Client.ForgetKnowledgeEntityWithResponse(ctx, "ent_nope"); err != nil || r.JSON404 == nil {
		return fmt.Errorf("unknown entity: %+v (%w)", r, err)
	}
	if r, err := d.Client.ForgetKnowledgeRelationshipWithResponse(ctx, "rel_nope"); err != nil || r.JSON404 == nil {
		return fmt.Errorf("unknown relationship: %+v (%w)", r, err)
	}
	// Retype (B2) refuses by name too: an unaccepted type is the typed 409
	// (KnowledgeTypeConflict unknown_type), an unknown entity the typed 404 —
	// and the fixture is untouched.
	if r, err := d.Client.RetypeKnowledgeEntityWithResponse(ctx, "ent_nope", c.EntityRetype{OntologyType: "no-such-type"}); err != nil || r.JSON409 == nil || r.JSON409.Code != c.UnknownType {
		return fmt.Errorf("retype to an unaccepted type: %+v (%w)", r, err)
	}
	if r, err := d.Client.RetypeKnowledgeEntityWithResponse(ctx, "ent_nope", c.EntityRetype{OntologyType: "person"}); err != nil || r.JSON404 == nil {
		return fmt.Errorf("retype of an unknown entity: %+v (%w)", r, err)
	}
	// The protected realms are refused by name.
	if r, err := d.Client.ForgetMemoryRealmWithResponse(ctx, "user"); err != nil || r.JSON400 == nil {
		return fmt.Errorf("the user's realm cannot be forgotten as a whole: %+v (%w)", r, err)
	}
	if r, err := d.Client.ForgetMemoryRealmWithResponse(ctx, "shared"); err != nil || r.JSON400 == nil {
		return fmt.Errorf("the shared realm cannot be forgotten as a whole: %+v (%w)", r, err)
	}
	return nil
}
