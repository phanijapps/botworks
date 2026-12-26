package alaya

// Test-only reads over the PUBLIC surface: the graph's edges (every
// entity's depth-1 dossier, unioned by id), a relationship's units (the
// inspector read) and an entity by reference (the dossier's anchor).

import (
	"context"
	"sort"
	"testing"

	"zbot/zh/domain"
)

func edgesOf(t *testing.T, s *System, ctx context.Context) []domain.Relationship {
	t.Helper()
	seen := map[string]bool{}
	var out []domain.Relationship
	page, err := s.FindEntities(ctx, domain.EntitySearchRequest{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range page.Items {
		d, err := s.About(ctx, domain.ExploreRequest{Target: e.ID, Depth: 1, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range d.Neighborhood.Edges {
			if !seen[r.ID] {
				seen[r.ID] = true
				out = append(out, r)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func unitsOf(t *testing.T, s *System, ctx context.Context, relID string) []domain.RelationshipContribution {
	t.Helper()
	d, err := s.BrowseRelationship(ctx, relID, 100)
	if err != nil {
		t.Fatal(err)
	}
	return d.Contributions
}

func entityByName(t *testing.T, s *System, ctx context.Context, ref string) domain.Entity {
	t.Helper()
	d, err := s.About(ctx, domain.ExploreRequest{Target: ref, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if d.Entity == nil {
		t.Fatalf("no entity %q", ref)
	}
	return *d.Entity
}

func entityByRefOK(t *testing.T, s *System, ctx context.Context, ref string) (domain.Entity, bool) {
	t.Helper()
	d, err := s.About(ctx, domain.ExploreRequest{Target: ref, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if d.Entity == nil {
		return domain.Entity{}, false
	}
	return *d.Entity, true
}
