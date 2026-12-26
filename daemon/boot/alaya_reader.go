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
	req.Scopes = []string{domain.ScopeOperator} // the operator's browse sees every realm (R1)
	return a.sys.FindEntities(ctx, req)
}

func (a alayaReader) About(ctx context.Context, req domain.ExploreRequest) (domain.Dossier, error) {
	return a.sys.BrowseAbout(ctx, req)
}

func (a alayaReader) GraphView(ctx context.Context, limit int, includeCandidates bool, scopes []string) (server.KnowledgeGraph, error) {
	got, err := a.sys.GraphView(ctx, limit, includeCandidates, scopes)
	out := server.KnowledgeGraph{Items: make([]server.AlayaGraphNode, 0, len(got.Items)), Relationships: got.Relationships}
	for _, n := range got.Items {
		out.Items = append(out.Items, server.AlayaGraphNode(n))
	}
	out.Stats = server.KnowledgeGraphStats{
		Entities: got.Stats.Entities, Relationships: got.Stats.Relationships, Isolated: got.Stats.Isolated,
		ByType: got.Stats.ByType, ByRealm: got.Stats.ByRealm, ByBasis: got.Stats.ByBasis,
		ProposalsPending: got.Stats.ProposalsPending, DeadLetteredSessions: got.Stats.DeadLetteredSessions,
	}
	return out, err
}

func (a alayaReader) Paths(ctx context.Context, from, to string, maxHops int, scopes []string) (server.KnowledgePaths, error) {
	got, err := a.sys.Paths(ctx, from, to, maxHops, scopes)
	return server.KnowledgePaths{Paths: got.Paths, Truncated: got.Truncated}, err
}

func (a alayaReader) Relationship(ctx context.Context, id string, limit int) (server.RelationshipDetail, error) {
	d, err := a.sys.BrowseRelationship(ctx, id, limit)
	return server.RelationshipDetail{Relationship: d.Relationship, TypeDefinition: d.TypeDefinition, Contributions: d.Contributions, Truncated: d.Truncated}, err
}
