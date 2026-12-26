// The ontology vocabulary the distillation seam names: types, proposals,
// status. Copied by reference from the donor's domain/ontology.go — the
// closure of what distillation.go references, nothing ahead of it.

package domain

import (
	"time"
)

// OntologyType is one entry of the user-editable ontology: an entity or
// relation type with its definition, lineage and decision record.
type OntologyType struct {
	ID         string       `json:"id"` // "kind:key" — the storage identity and the route id
	Kind       OntologyKind `json:"kind"`
	Key        string       `json:"key"`        // immutable snake_case
	Name       string       `json:"name"`       // canonical, editable (rename keeps the key)
	Definition string       `json:"definition"` // one sentence; empty for legacy entries
	Aliases    []string     `json:"aliases,omitempty"`
	ParentKey  string       `json:"parent_key,omitempty"` // "" for a root
	// FromTypes / ToTypes are a RELATION's signature (knowledge-graph B6):
	// the coarse entity roots its endpoints may take ("any" = unrestricted).
	// Seeds declare them; the write gate checks each endpoint's root
	// against them — a violation is reported and the edge recorded at the
	// implied basis, never silently accepted at 0.9.
	FromTypes []string       `json:"from_types,omitempty"`
	ToTypes   []string       `json:"to_types,omitempty"`
	Status    OntologyStatus `json:"status"`
	Origin    OntologyOrigin `json:"origin"`
	Support   int            `json:"support"` // distinct sessions proposing it (derived)
	Usage     int            `json:"usage"`   // entities or relationships typed with it (derived)
	DecidedBy string         `json:"decided_by,omitempty"`
	DecidedAt *time.Time     `json:"decided_at,omitempty"`
	Revision  int64          `json:"revision"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// OntologyOrigin says where a type came from (proposed by distillation,
// declared by the user, …).
type OntologyOrigin string

// OntologyStatus is a type's lifecycle: proposed (votes only), accepted
// (usable), retired (no new assignments; historical reads keep it).
type OntologyStatus string

// TypeProposal is one session's vote for a type: what it would mean and
// whether the vote was valid.
type TypeProposal struct {
	TypeID     string           `json:"type_id"` // the type's kind-qualified id ("entity:editor")
	SessionID  string           `json:"session_id"`
	Definition string           `json:"definition"`
	ParentKey  string           `json:"parent_key,omitempty"`
	Valid      bool             `json:"valid"`            // passed validation when recorded
	Reason     string           `json:"reason,omitempty"` // why it was refused
	Provenance MemoryProvenance `json:"provenance"`
	CreatedAt  time.Time        `json:"created_at"`
}

// OntologyDecision is the user's verdict on a pending type.
type OntologyDecision string

// The three verdicts.
const (
	DecisionAccept OntologyDecision = "accept"
	DecisionRetire OntologyDecision = "retire"
	DecisionRename OntologyDecision = "rename"
)

// OntologyListRequest filters and pages a type listing.
type OntologyListRequest struct {
	Kind   OntologyKind   `json:"kind,omitempty"`
	Status OntologyStatus `json:"status,omitempty"`
	Limit  int            `json:"limit,omitempty"`
	Cursor string         `json:"cursor,omitempty"`
}

// OntologyKind separates entity types from relation types.
type OntologyKind string

// OntologyTypePage is one page of types plus the cursor for the next.
type OntologyTypePage struct {
	Items      []OntologyType `json:"items"`
	NextCursor string         `json:"next_cursor"`
}
