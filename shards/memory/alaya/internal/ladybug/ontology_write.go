// The registry's writes (knowledge-ontology D-O1): votes, a type's first
// row, status decisions — each under the driver's lock, with the
// *Locked variants for the distiller's single transaction (withTx holds
// the lock; the body uses only those).
package ladybug

import (
	"context"
	"encoding/json"
	"time"

	"zbot/zh/domain"
)

// RecordProposals stores votes: one row per (type, session) — a session's
// LATEST proposal wins (a corrected retry must be able to vote).
func (d *Driver) RecordProposals(ctx context.Context, proposals []domain.TypeProposal) error {
	return d.withTx(ctx, func() error { return d.RecordProposalsLocked(ctx, proposals) })
}

// RecordProposalsLocked is RecordProposals for a transaction body.
func (d *Driver) RecordProposalsLocked(ctx context.Context, proposals []domain.TypeProposal) error {
	for i := range proposals {
		if err := d.recordProposalLocked(ctx, &proposals[i]); err != nil {
			return err
		}
	}
	return nil
}

func (d *Driver) recordProposalLocked(ctx context.Context, p *domain.TypeProposal) error {
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	return d.execLocked(ctx, `
		MERGE (p:TypeProposal {id: $id})
		ON CREATE SET p.type_id = $type_id, p.type_key = $type_key, p.session_id = $session_id, p.created_at = timestamp($created_at)
		SET p.definition = $definition, p.parent_key = $parent_key, p.valid = $valid, p.reason = $reason, p.source = $source,
		    p.execution_id = $execution_id, p.agent_id = $agent_id`,
		map[string]any{"id": p.TypeID + "|" + p.SessionID, "type_id": p.TypeID, "type_key": keyOf(p.TypeID), "session_id": p.SessionID,
			"definition": p.Definition, "parent_key": p.ParentKey, "valid": p.Valid, "reason": p.Reason, "source": string(p.Provenance.Source),
			"execution_id": p.Provenance.ExecutionID, "agent_id": p.Provenance.AgentID, "created_at": p.CreatedAt.Format(time.RFC3339Nano)})
}

// InsertProposedType creates the registry row for a type's first vote
// (status proposed, origin proposal). Idempotent on the id.
func (d *Driver) InsertProposedType(ctx context.Context, t domain.OntologyType) error {
	return d.withTx(ctx, func() error { return d.InsertProposedTypeLocked(ctx, t) })
}

// InsertProposedTypeLocked is InsertProposedType for a transaction body.
func (d *Driver) InsertProposedTypeLocked(ctx context.Context, t domain.OntologyType) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return d.execLocked(ctx, `
		MERGE (t:OntologyType {id: $id})
		ON CREATE SET t.key = $key, t.kind = $kind, t.name = $key, t.definition = $definition, t.aliases = $aliases,
		              t.parent_key = $parent_key, t.status = $status, t.origin = $origin, t.decided_by = '', t.decided_at = NULL,
		              t.revision = 1, t.created_at = timestamp($now), t.updated_at = timestamp($now)`,
		map[string]any{"id": t.ID, "key": t.Key, "kind": string(t.Kind), "definition": t.Definition, "aliases": nonEmpty(t.Aliases),
			"parent_key": t.ParentKey, "status": string(domain.TypeProposed), "origin": string(domain.OriginProposal), "now": now})
}

// SetOntologyStatus flips a type's status with the decision recorded
// (promotion, accept, retire); the revision moves with every decision.
func (d *Driver) SetOntologyStatus(ctx context.Context, id string, status domain.OntologyStatus, origin domain.OntologyOrigin, decidedBy string) error {
	return d.withTx(ctx, func() error { return d.SetOntologyStatusLocked(ctx, id, status, origin, decidedBy) })
}

// SetOntologyStatusLocked is SetOntologyStatus for a transaction body.
func (d *Driver) SetOntologyStatusLocked(ctx context.Context, id string, status domain.OntologyStatus, origin domain.OntologyOrigin, decidedBy string) error {
	return d.execLocked(ctx, `
		MATCH (t:OntologyType {id: $id})
		SET t.status = $status, t.origin = $origin, t.decided_by = $decided_by, t.decided_at = timestamp($now),
		    t.revision = t.revision + 1, t.updated_at = timestamp($now)`,
		map[string]any{"id": id, "status": string(status), "origin": string(origin), "decided_by": decidedBy,
			"now": time.Now().UTC().Format(time.RFC3339Nano)})
}

// queryRowsLocked is queryRows for a transaction's body (withTx holds the
// lock; the body must use only *Locked helpers).
func (d *Driver) queryRowsLocked(ctx context.Context, cypher string, args map[string]any) ([]map[string]any, error) {
	if d.conn == nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "alaya database is closed")
	}
	stmt, err := d.conn.Prepare(cypher)
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "prepare: %v", err)
	}
	defer stmt.Close()
	res, err := d.conn.Execute(stmt, args)
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "query: %v", err)
	}
	defer res.Close()
	var rows []map[string]any
	for res.HasNext() {
		tuple, terr := res.Next()
		if terr != nil {
			return nil, domain.NewAlayaError(domain.ErrUnavailable, "row: %v", terr)
		}
		m, merr := tuple.GetAsMap()
		tuple.Close()
		if merr != nil {
			return nil, domain.NewAlayaError(domain.ErrUnavailable, "row map: %v", merr)
		}
		rows = append(rows, m)
	}
	return rows, nil
}

func (d *Driver) proposalsFor(ctx context.Context, id string) ([]domain.TypeProposal, error) {
	rows, err := d.queryRows(ctx, `
		MATCH (p:TypeProposal {type_id: $id})
		RETURN p.session_id AS session_id, p.definition AS definition, p.parent_key AS parent_key, p.valid AS valid,
		       p.reason AS reason, p.source AS source, p.execution_id AS execution_id, p.agent_id AS agent_id, p.created_at AS created_at
		ORDER BY p.created_at, p.session_id`, map[string]any{"id": id}) // deterministic for equal stamps
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "proposals for %s: %v", id, err)
	}
	out := []domain.TypeProposal{}
	for _, row := range rows {
		p := domain.TypeProposal{TypeID: id, SessionID: asString(row["session_id"]), Definition: asString(row["definition"]),
			ParentKey: asString(row["parent_key"]), Valid: asBool(row["valid"]), Reason: asString(row["reason"]),
			Provenance: domain.MemoryProvenance{Source: domain.MemorySource(asString(row["source"])), ExecutionID: asString(row["execution_id"]), AgentID: asString(row["agent_id"])}}
		p.CreatedAt, _ = asTime(row["created_at"])
		out = append(out, p)
	}
	return out, nil
}

// fillCounts derives support and usage by query — never counted.
func (d *Driver) fillCounts(ctx context.Context, t *domain.OntologyType) error {
	sup, err := d.queryRows(ctx, "MATCH (p:TypeProposal {type_id: $id, valid: true}) RETURN count(DISTINCT p.session_id) AS n", map[string]any{"id": t.ID})
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "support of %s: %v", t.ID, err)
	}
	if len(sup) == 1 {
		t.Support = int(asInt64(sup[0]["n"]))
	}
	usageQuery := "MATCH (e:Entity {ontology_type: $key}) RETURN count(e) AS n"
	if t.Kind == domain.KindRelation {
		usageQuery = "MATCH ()-[r:Relates {type: $key}]->() RETURN count(r) AS n"
	}
	use, err := d.queryRows(ctx, usageQuery, map[string]any{"key": t.Key})
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "usage of %s: %v", t.ID, err)
	}
	if len(use) == 1 {
		t.Usage = int(asInt64(use[0]["n"]))
	}
	return nil
}

func rowToOntologyType(row map[string]any) domain.OntologyType {
	t := domain.OntologyType{
		ID: asString(row["id"]), Kind: domain.OntologyKind(asString(row["kind"])), Key: asString(row["key"]), Name: asString(row["name"]),
		Definition: asString(row["definition"]), Aliases: asStrings(row["aliases"]), ParentKey: asString(row["parent_key"]),
		Status: domain.OntologyStatus(asString(row["status"])), Origin: domain.OntologyOrigin(asString(row["origin"])),
		DecidedBy: asString(row["decided_by"]), Revision: asInt64(row["revision"]),
	}
	t.CreatedAt, _ = asTime(row["created_at"])
	t.UpdatedAt, _ = asTime(row["updated_at"])
	t.Aliases = withoutEmpty(t.Aliases)
	if at, ok := asTime(row["decided_at"]); ok && !at.IsZero() {
		t.DecidedAt = &at
	}
	return t
}

func withoutEmpty(s []string) []string {
	out := s[:0]
	for _, x := range s {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

func asBool(v any) bool {
	b, _ := v.(bool)
	return b
}

// MarkDistilledLocked is MarkDistilled for a transaction body (the
// distiller's success marker, written last inside ApplyDistillation).
func (d *Driver) MarkDistilledLocked(ctx context.Context, sessionID string, attempts int, deadLetter bool) error {
	b, _ := json.Marshal(domain.DistillationMarker{Attempts: attempts, DeadLetter: deadLetter, At: time.Now().UTC()})
	if err := d.execLocked(ctx, `MERGE (m:AlayaMeta {key: $key}) SET m.value = $value`,
		map[string]any{"key": "distilled:" + sessionID, "value": string(b)}); err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "meta write: %v", err)
	}
	return nil
}

// Distilled reports a session's marker under the driver lock (the
// service's preparation, outside any transaction).
func (d *Driver) Distilled(ctx context.Context, sessionID string) (bool, int, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.DistilledLocked(ctx, sessionID)
}

// DistilledLocked reports a session's marker for a transaction body:
// marked (any marker exists), its attempt count, its dead-letter flag.
func (d *Driver) DistilledLocked(ctx context.Context, sessionID string) (bool, int, bool, error) {
	rows, err := d.queryRowsLocked(ctx, `MATCH (m:AlayaMeta {key: $key}) RETURN m.value AS value`, map[string]any{"key": "distilled:" + sessionID})
	if err != nil {
		return false, 0, false, domain.NewAlayaError(domain.ErrUnavailable, "meta read: %v", err)
	}
	if len(rows) == 0 {
		return false, 0, false, nil
	}
	var m domain.DistillationMarker
	_ = json.Unmarshal([]byte(asString(rows[0]["value"])), &m)
	return true, m.Attempts, m.DeadLetter, nil
}
