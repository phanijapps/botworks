package ladybug

import (
	"context"
	"testing"
	"time"

	"zbot/zh/domain"
)

// An inbound edge is reported with its true orientation.
func TestNeighborhoodReportsInboundEdgesOriented(t *testing.T) {
	requireLadybug(t)
	d, err := Open(t.TempDir(), 384)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	ctx := context.Background()
	now := time.Now().UTC()
	a, _ := d.UpsertEntityByName(ctx, "Acme", domain.EntityOrganization, domain.EntityOrganization, nil, nil, now)
	b, _ := d.UpsertEntityByName(ctx, "pnpm", domain.EntityTool, domain.EntityTool, nil, nil, now)
	if err := d.CreateRelationship(ctx, &domain.Relationship{ID: "r1", From: a.ID, To: b.ID, Type: "uses", Confidence: 0.9, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	sub, err := d.Neighborhood(ctx, b.ID, 1, nil, 10, []string{domain.ScopeOperator}) // pnpm: the edge is INBOUND
	if err != nil || len(sub.Edges) != 1 {
		t.Fatalf("one edge: %+v %v", sub, err)
	}
	if sub.Edges[0].From != a.ID || sub.Edges[0].To != b.ID {
		t.Fatalf("Acme → pnpm, oriented: from=%s to=%s (want %s → %s)", sub.Edges[0].From, sub.Edges[0].To, a.ID, b.ID)
	}
	if len(sub.Nodes) != 1 || sub.Nodes[0].ID != a.ID {
		t.Fatalf("the far node is Acme: %+v", sub.Nodes)
	}
}
