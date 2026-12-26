package ladybug

// The relationship evidence READS (distill-relations D-R7): one edge, the
// bounded contribution page (the engine has no secondary index — the
// bounded scan), the edges' derived summary aggregated in the database,
// record hydration for the detail, and the declaration resolver's
// claimant listing.

import (
	"context"
	"sort"

	"zbot/shard/memory/textutil"
	"zbot/zh/domain"
)

// GetRelationship reads one edge by id.
func (d *Driver) GetRelationship(ctx context.Context, id string) (domain.Relationship, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.getRelationshipLocked(ctx, id)
}

func (d *Driver) getRelationshipLocked(ctx context.Context, id string) (domain.Relationship, bool, error) {
	rows, err := d.queryRowsLocked(ctx, "MATCH (a:Entity)-[r:Relates {id: $id}]->(b:Entity) RETURN "+relColumns+" LIMIT 1", map[string]any{"id": id})
	if err != nil || len(rows) == 0 {
		return domain.Relationship{}, false, err
	}
	return rowToRelationship(rows[0]), true, nil
}

// ListRelationshipContributions pages a relationship's units, newest first
// (ties by id), `limit+1` fetched to learn `truncated` (the bounded scan —
// there is no secondary index in this engine).
func (d *Driver) ListRelationshipContributions(ctx context.Context, relID string, limit int) ([]domain.RelationshipContribution, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.listContributionsLocked(ctx, relID, limit)
}

func (d *Driver) listContributionsLocked(ctx context.Context, relID string, limit int) ([]domain.RelationshipContribution, bool, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := d.queryRowsLocked(ctx, "MATCH (c:RelationshipContribution {rel_id: $rel}) RETURN "+contributionColumns+" ORDER BY c.created_at DESC, c.id LIMIT $lim",
		map[string]any{"rel": relID, "lim": limit + 1})
	if err != nil {
		return nil, false, err
	}
	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}
	out := make([]domain.RelationshipContribution, 0, len(rows))
	for _, r := range rows {
		out = append(out, rowToContribution(r))
	}
	return out, truncated, nil
}

// ListRelationships returns up to `limit` edges (bounded, deterministic
// order: created_at then id) with their summaries filled — the graph's
// edge list for reads that need every edge (counts, exports).
func (d *Driver) ListRelationships(ctx context.Context, limit int) ([]domain.Relationship, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rows, err := d.queryRowsLocked(ctx, "MATCH (a:Entity)-[r:Relates]->(b:Entity) RETURN "+relColumns+" ORDER BY r.created_at, r.id LIMIT $lim", map[string]any{"lim": limit})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Relationship, 0, len(rows))
	for _, r := range rows {
		out = append(out, rowToRelationship(r))
	}
	if len(out) == 0 { // the engine cannot bind an EMPTY list to $ids: a graph with no edge used to fail here
		return out, nil
	}
	if err := d.fillRelationshipSummaryLocked(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// FillRelationshipSummary completes relationships with their derived
// summary: distinct non-empty sessions over the contributions and the
// creating provenance, the basis mix (`unrecorded` for a legacy edge),
// first/last support, and the type's registry status by the STORED key —
// ONE contributions query and ONE registry read for the whole set.
func (d *Driver) FillRelationshipSummary(ctx context.Context, rels []domain.Relationship) error {
	if len(rels) == 0 {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fillRelationshipSummaryLocked(ctx, rels)
}

func (d *Driver) fillRelationshipSummaryLocked(ctx context.Context, rels []domain.Relationship) error {
	ids := make([]string, 0, len(rels))
	for _, r := range rels {
		ids = append(ids, r.ID)
	}
	// aggregated IN THE DATABASE over the edges' units only (never the whole
	// ledger materialized — G2 P2-11): distinct sessions and first/last per edge…
	// an empty session id (a sessionless unit) is NOT a session — excluded here,
	// never from the basis counts or the timestamps (G2b P1-4)
	agg, err := d.queryRowsLocked(ctx, `MATCH (c:RelationshipContribution) WHERE c.rel_id IN $ids
		RETURN c.rel_id AS rel_id, count(DISTINCT CASE WHEN c.session_id = '' THEN NULL ELSE c.session_id END) AS sessions, min(c.created_at) AS first, max(c.created_at) AS last`,
		map[string]any{"ids": ids})
	if err != nil {
		return err
	}
	// …and the basis counts per edge
	basis, err := d.queryRowsLocked(ctx, `MATCH (c:RelationshipContribution) WHERE c.rel_id IN $ids
		RETURN c.rel_id AS rel_id, c.basis AS basis, count(c) AS n`, map[string]any{"ids": ids})
	if err != nil {
		return err
	}
	// …and which edges have a unit naming their creating session (so the
	// edge's own provenance is not double-counted) — one batched lookup
	// (a relationship table is never a node pattern in this engine)
	creator, err := d.queryRowsLocked(ctx, `MATCH ()-[r:Relates]->() WHERE r.id IN $ids
		MATCH (c:RelationshipContribution) WHERE c.rel_id = r.id AND c.session_id = r.session_id RETURN DISTINCT r.id AS rel_id`, map[string]any{"ids": ids})
	if err != nil {
		return err
	}
	creatorHasUnit := map[string]bool{}
	for _, r := range creator {
		creatorHasUnit[asString(r["rel_id"])] = true
	}
	trows, err := d.queryRowsLocked(ctx, "MATCH (t:OntologyType) WHERE t.kind = $kind RETURN t.key AS key, t.status AS status, t.definition AS def", map[string]any{"kind": string(domain.KindRelation)})
	if err != nil {
		return err
	}
	statusByKey := map[string]domain.OntologyType{}
	for _, r := range trows {
		statusByKey[asString(r["key"])] = domain.OntologyType{Status: domain.OntologyStatus(asString(r["status"])), Definition: asString(r["def"])}
	}
	aggByRel := map[string]map[string]any{}
	for _, r := range agg {
		aggByRel[asString(r["rel_id"])] = r
	}
	basisByRel := map[string]map[string]int{}
	for _, r := range basis {
		if basisByRel[asString(r["rel_id"])] == nil {
			basisByRel[asString(r["rel_id"])] = map[string]int{}
		}
		basisByRel[asString(r["rel_id"])][asString(r["basis"])] += int(asInt64(r["n"]))
	}
	for i := range rels {
		r := &rels[i]
		sessions := map[string]bool{}
		if r.Provenance.SessionID != "" {
			sessions[r.Provenance.SessionID] = true
		}
		mix := basisByRel[r.ID]
		if len(mix) == 0 {
			mix = map[string]int{domain.BasisUnrecorded: 1}
		}
		r.Candidate = len(mix) > 0 // inferred-only evidence: a candidate (B10)
		for b, n := range mix {
			if b != domain.BasisInferred && n > 0 {
				r.Candidate = false
			}
		}
		if a := aggByRel[r.ID]; a != nil {
			support := int(asInt64(a["sessions"])) // distinct non-empty sessions across the edge's units
			if r.Provenance.SessionID != "" && !creatorHasUnit[r.ID] {
				support++ // the edge's creating session, when no unit carries it
			}
			r.Support = support
			first, _ := asTime(a["first"])
			last, _ := asTime(a["last"])
			if first.IsZero() || r.CreatedAt.Before(first) {
				first = r.CreatedAt
			}
			if last.IsZero() || r.CreatedAt.After(last) {
				last = r.CreatedAt
			}
			r.FirstSupportedAt, r.LastSupportedAt = first, last
		} else {
			r.Support = len(sessions)
			r.FirstSupportedAt, r.LastSupportedAt = r.CreatedAt, r.CreatedAt
		}
		r.Basis = mix
		if t, ok := statusByKey[r.Type]; ok {
			r.TypeStatus, r.TypeDefinition = string(t.Status), t.Definition
		} else {
			r.TypeStatus = domain.TypeStatusUnregistered
		}
	}
	return nil
}

// RecordsFor hydrates the first `max` DISTINCT record ids in page order
// (each contribution's ids sorted), by one query.
func (d *Driver) RecordsFor(ctx context.Context, units []domain.RelationshipContribution, max int) (map[string]domain.MemoryRecord, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	seen := map[string]bool{}
	var ids []string
	for i := range units {
		sorted := append([]string(nil), units[i].RecordIDs...)
		sort.Strings(sorted)
		units[i].RecordIDs = sorted
		for _, id := range sorted {
			if !seen[id] && len(ids) < max {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	out := map[string]domain.MemoryRecord{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := d.queryRowsLocked(ctx, "MATCH (m:Memory) WHERE m.id IN $ids RETURN "+memoryColumns+" ORDER BY m.id", map[string]any{"ids": ids})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		rec := rowToRecord(r)
		out[rec.ID] = rec
	}
	return out, nil
}

// EntityClaimants lists the DISTINCT stored entity ids a spelling claims —
// by canonical name first, then by alias across ALL rows (the read-path
// resolver returns the first hit; the declaration resolver needs every
// claimant to refuse ambiguity).
func (d *Driver) EntityClaimants(ctx context.Context, spellings []string) (map[string]domain.EntityClaims, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string]domain.EntityClaims{}
	for _, s := range spellings {
		// The store's own normalization — the one ResolveEntity probes with. A
		// different one (trim + lowercase) missed a row stored as `alpha one` when
		// the declaration spelled `alpha  one`, and the two-claimant refusal that
		// depends on this read then resolved arbitrarily (reviewer, 23ffb77).
		n := textutil.NormalizeText(s)
		if n == "" {
			continue
		}
		c := domain.EntityClaims{}
		rows, err := d.queryRowsLocked(ctx, "MATCH (e:Entity {normalized_name: $n}) RETURN e.id AS id", map[string]any{"n": n})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			c.Canonical = append(c.Canonical, asString(r["id"]))
		}
		rows, err = d.queryRowsLocked(ctx, "MATCH (e:Entity) WHERE $n IN e.aliases RETURN e.id AS id", map[string]any{"n": n})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			c.Aliases = append(c.Aliases, asString(r["id"]))
		}
		out[s] = c
	}
	return out, nil
}

func rowToContribution(row map[string]any) domain.RelationshipContribution {
	c := domain.RelationshipContribution{
		ID: asString(row["id"]), RelID: asString(row["rel_id"]),
		Provenance: domain.MemoryProvenance{Source: domain.MemorySource(asString(row["source"])), SessionID: asString(row["session_id"]), ExecutionID: asString(row["execution_id"]), AgentID: asString(row["agent_id"])},
		RecordIDs:  asStrings(row["record_ids"]), Basis: asString(row["basis"]), RequestedType: asString(row["requested_type"]),
		AssertedFrom: asString(row["asserted_from"]), AssertedTo: asString(row["asserted_to"]),
	}
	c.CreatedAt, _ = asTime(row["created_at"])
	return c
}
