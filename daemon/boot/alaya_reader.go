package boot

import (
	"context"

	"zbot/daemon/server"
	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

// The memory browse surface's adapter (memory-browse): the server consumes
// a narrow interface of domain types; the composition root binds it to
// the system's browse reads — the agent's, minus the daemon-internal kinds.

// alayaReader adapts the system to the server's narrow AlayaReader: the
// browse reads (the agent's, minus the daemon-internal kinds).
type alayaReader struct{ sys *alaya.System }

func (a alayaReader) Recall(ctx context.Context, req domain.RecallRequest) (domain.Page[domain.RecallHit], error) {
	return a.sys.BrowseRecall(ctx, req)
}

func (a alayaReader) History(ctx context.Context, id string) ([]domain.MemoryRecord, bool, bool, error) {
	return a.sys.BrowseHistory(ctx, id)
}

func (a alayaReader) FindEntities(ctx context.Context, req domain.EntitySearchRequest) (domain.Page[domain.Entity], error) {
	return a.sys.FindEntities(ctx, req)
}

func (a alayaReader) About(ctx context.Context, req domain.ExploreRequest) (domain.Dossier, error) {
	return a.sys.BrowseAbout(ctx, req)
}

func (a alayaReader) Relationship(ctx context.Context, id string, limit int) (server.RelationshipDetail, error) {
	d, err := a.sys.BrowseRelationship(ctx, id, limit)
	return server.RelationshipDetail{Relationship: d.Relationship, TypeDefinition: d.TypeDefinition, Contributions: d.Contributions, Truncated: d.Truncated}, err
}
