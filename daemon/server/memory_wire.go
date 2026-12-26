package server

// The memory domain → wire mapping: records, hits, entities, relationships
// and the dossier, as the contract names them. Shared by the memory,
// knowledge and forget routes.

import (
	"zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

func toWireProvenance(p domain.MemoryProvenance) apigen.MemoryProvenance {
	out := apigen.MemoryProvenance{Source: apigen.MemoryProvenanceSource(p.Source)}
	if p.SessionID != "" {
		v := p.SessionID
		out.SessionId = &v
	}
	if p.ExecutionID != "" {
		v := p.ExecutionID
		out.ExecutionId = &v
	}
	if p.AgentID != "" {
		v := p.AgentID
		out.AgentId = &v
	}
	out.MessageSeq = p.MessageSeq
	return out
}

func toWireRecord(r domain.MemoryRecord) apigen.MemoryRecord {
	out := apigen.MemoryRecord{
		Id: r.ID, Kind: apigen.MemoryKind(r.Kind), Subject: r.Subject, Content: r.Content,
		Confidence: r.Confidence, Status: apigen.MemoryStatus(r.Status), MentionCount: r.MentionCount,
		Provenance: toWireProvenance(r.Provenance), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.Realm != "" {
		realm := string(r.Realm)
		out.Realm = &realm
	}
	out.ValidFrom, out.ValidTo = r.ValidFrom, r.ValidTo // X3: the statement's validity
	if len(r.Tags) > 0 {
		tags := r.Tags
		out.Tags = &tags
	}
	if len(r.Entities) > 0 {
		ents := r.Entities
		out.Entities = &ents
	}
	if r.Supersedes != "" {
		v := r.Supersedes
		out.Supersedes = &v
	}
	if r.SupersededBy != "" {
		v := r.SupersededBy
		out.SupersededBy = &v
	}
	out.LastConfirmedAt = r.LastConfirmedAt
	return out
}

func toWireHits(hits []domain.RecallHit) []apigen.RecallHit {
	out := make([]apigen.RecallHit, 0, len(hits))
	for _, h := range hits {
		lanes := make([]apigen.RecallLane, 0, len(h.Lanes))
		for _, l := range h.Lanes {
			lanes = append(lanes, apigen.RecallLane(l))
		}
		out = append(out, apigen.RecallHit{Record: toWireRecord(h.Record), Score: h.Score, Lanes: lanes})
	}
	return out
}

func toWireRecords(recs []domain.MemoryRecord) []apigen.MemoryRecord {
	out := make([]apigen.MemoryRecord, 0, len(recs))
	for _, r := range recs {
		out = append(out, toWireRecord(r))
	}
	return out
}

func toWireEntity(e domain.Entity) apigen.Entity {
	out := apigen.Entity{
		Id: e.ID, Type: string(e.Type), Name: e.Name, NormalizedName: e.NormalizedName,
		Confidence: e.Confidence, MentionCount: e.MentionCount, LastMentionedAt: e.LastMentionedAt,
		Private: &e.Private,
	}
	if e.Realm != "" {
		realm := string(e.Realm)
		out.Realm = &realm
	}
	if len(e.VisibleIn) > 0 {
		vis := make([]string, 0, len(e.VisibleIn))
		for _, v := range e.VisibleIn {
			vis = append(vis, string(v))
		}
		out.VisibleIn = &vis
	}
	if e.OntologyType != "" {
		v := string(e.OntologyType)
		out.OntologyType = &v
	}
	if len(e.Aliases) > 0 {
		al := e.Aliases
		out.Aliases = &al
	}
	return out
}

func toWireEntities(ents []domain.Entity) []apigen.Entity {
	out := make([]apigen.Entity, 0, len(ents))
	for _, e := range ents {
		out = append(out, toWireEntity(e))
	}
	return out
}

func toWireRelationship(rel domain.Relationship) apigen.Relationship {
	status := apigen.RelationshipTypeStatus(rel.TypeStatus)
	if status == "" {
		status = apigen.RelationshipTypeStatusUnregistered // a bare write result carries no summary; reads always do
	}
	basis := rel.Basis
	if basis == nil {
		basis = map[string]int{domain.BasisUnrecorded: 1}
	}
	out := apigen.Relationship{Id: rel.ID, From: rel.From, To: rel.To, Type: rel.Type, Confidence: rel.Confidence, Candidate: &rel.Candidate,
		Provenance: toWireProvenance(rel.Provenance), CreatedAt: rel.CreatedAt, Support: rel.Support, Basis: basis,
		FirstSupportedAt: rel.FirstSupportedAt, LastSupportedAt: rel.LastSupportedAt, TypeStatus: status}
	if rel.Realm != "" {
		realm := string(rel.Realm)
		out.Realm = &realm
	}
	return out
}

func toWireDossier(d domain.Dossier) apigen.Dossier {
	out := apigen.Dossier{Neighborhood: apigen.Subgraph{
		Entities:      toWireEntities(d.Neighborhood.Nodes),
		Relationships: make([]apigen.Relationship, 0, len(d.Neighborhood.Edges)),
	}}
	for _, e := range d.Neighborhood.Edges {
		out.Neighborhood.Relationships = append(out.Neighborhood.Relationships, toWireRelationship(e))
	}
	if d.Entity != nil { // the handler 404s on a nil anchor before reaching here
		out.Entity = toWireEntity(*d.Entity)
	}
	out.Records.Items = toWireRecords(d.Records.Items)
	return out
}
