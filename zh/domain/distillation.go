// what one distillation pass takes and commits — the shape the engine shard's distiller and delegation
// produce. Copied by reference when the harness was rebuilt; nothing here
// was copied ahead of a caller.

package domain

// UndeclaredTypes lists the entity-type and relation labels a correction is
// asked to accept, retire or leave (distill-types / distill-relations).
type UndeclaredTypes struct {
	Names    []string `json:"names"` // entity type labels to correct
	Accepted []string `json:"accepted"`
	// Relations are the verb labels to correct (undeclared); Retired the
	// retired ones (the correction says the user can accept them again);
	// AcceptedRelations the accepted relation keys (distill-relations D-R2a).
	Relations         []string `json:"relations,omitempty"`
	Retired           []string `json:"retired,omitempty"`
	AcceptedRelations []string `json:"accepted_relations,omitempty"`
}

// DistillationOutcome is what one distillation pass committed: entities,
// relationships, votes and the type ids it promoted.
type DistillationOutcome struct {
	Entities      []Entity
	Results       []RememberResult
	Relationships []Relationship
	Votes         int
	Accepted      []string // the type ids promoted by this batch
	// Proposals is the batch's account of its proposals and skipped items,
	// "name: refusal or note" (empty when all were valid votes and nothing
	// was skipped) — for logs, tests and the distiller's report.
	Proposals []string
	// Affected is the event payload: the committed ids.
	Affected []string
}

// DistillationBatch is one session's worth of distillation input: the
// proposal votes so far and the types they would create.
type DistillationBatch struct {
	Session string // the session id (the marker's key)
	// Votes is the proposal evidence of this session (valid or refused).
	Votes []TypeProposal
	// NewTypes are the pending registry rows a first valid vote creates.
	NewTypes []OntologyType
	// Accepts are the type ids this batch promotes (the crossing batch).
	Accepts []string
	// Entities are the upserts: Type = the root, OntologyType = the
	// precise accepted type ("" = the root).
	Entities []EntityUpsert
	// Observations are the prepared record writes (the Remember path's ops).
	Observations []ObservationOp
	// Relationships have resolved entity ids and accepted (or
	// parent-recorded) types.
	Relationships []Relationship
	// Contributions is one contribution per relationship, same index (the
	// edge's corroboration unit — distill-relations D-R5).
	Contributions []RelationshipContribution
}
