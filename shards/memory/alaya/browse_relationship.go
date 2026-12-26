package alaya

// BrowseRelationship is the relationship inspector's read (distill-relations
// D-R7): the edge with its derived summary and its type's definition and
// status, then its contributions — bounded, newest first — with the
// supporting records hydrated (the first 50 distinct ids of the page; the
// daemon-internal resource-index kinds never surface). Read-only.

import (
	"context"

	"zbot/zh/domain"
)

// RelationshipDetail is what the inspector shows.
type RelationshipDetail struct {
	Relationship   domain.Relationship               `json:"relationship"`
	TypeDefinition string                            `json:"type_definition"`
	Contributions  []domain.RelationshipContribution `json:"contributions"`
	Truncated      bool                              `json:"truncated"`
}

const relationshipRecordsMax = 50

// BrowseRelationship reads one relationship with its evidence.
func (s *System) BrowseRelationship(ctx context.Context, id string, limit int) (RelationshipDetail, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return RelationshipDetail{}, closedErr
	}
	rel, found, err := drv.GetRelationship(ctx, id)
	if err != nil {
		return RelationshipDetail{}, err
	}
	if !found {
		return RelationshipDetail{}, domain.NewAlayaError(domain.ErrNotFound, "relationship %s does not exist", id)
	}
	one := []domain.Relationship{rel}
	if err := drv.FillRelationshipSummary(ctx, one); err != nil {
		return RelationshipDetail{}, err
	}
	rel = one[0]
	units, truncated, err := drv.ListRelationshipContributions(ctx, id, limit)
	if err != nil {
		return RelationshipDetail{}, err
	}
	records, err := drv.RecordsFor(ctx, units, relationshipRecordsMax)
	if err != nil {
		return RelationshipDetail{}, err
	}
	for i := range units {
		for _, rid := range units[i].RecordIDs {
			if r, ok := records[rid]; ok && !r.Kind.IsResourceKind() {
				units[i].Records = append(units[i].Records, r)
			}
		}
	}
	return RelationshipDetail{Relationship: rel, TypeDefinition: rel.TypeDefinition, Contributions: units, Truncated: truncated}, nil
}
