package ladybug

// The relationship evidence (distill-relations, schema v6): the
// contribution ledger beside `Relates`. One corroboration unit per edge
// per session (distilled) or per execution (an agent's connect); the
// identity is checked BEFORE any confidence convergence, so a retry or a
// re-execution never inflates support. Engine facts this file relies on
// (proven 2026-11-30): a contribution is created only through
// `MATCH ()-[r:Relates {id}]->() CREATE (c …)` (a relationship table
// cannot be matched as a node pattern; a missing edge is a silent no-op
// the read-back count detects); a duplicate primary key is a runtime
// error; there is no secondary index — the lookup is the bounded scan.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"zbot/zh/domain"
)

// contributionColumns are the ledger row's columns (rel_id is the edge's).
const contributionColumns = "c.id AS id, c.rel_id AS rel_id, c.source AS source, c.session_id AS session_id, c.execution_id AS execution_id, c.agent_id AS agent_id, c.record_ids AS record_ids, c.basis AS basis, c.requested_type AS requested_type, c.asserted_from AS asserted_from, c.asserted_to AS asserted_to, c.created_at AS created_at"

// contributionID derives a unit's id: a distilled unit from the edge and
// the session, an agent's from the edge and the host execution (a call
// without an execution is its own, non-deduplicated unit — its own
// timestamp and a nonce make the id unique).
func contributionID(relID string, c *domain.RelationshipContribution) string {
	switch {
	case c.Provenance.Source == domain.SourceDistiller:
		return "distiller:" + hashHex(relID+"|"+c.Provenance.SessionID, 32)
	case c.Provenance.ExecutionID != "":
		return "agent:" + hashHex(relID+"|"+c.Provenance.ExecutionID, 32)
	default:
		// no execution: one NON-deduplicated unit per call — a unique id from
		// the call's own timestamp (never the zero time: every call would
		// share one id — G2 P1-1) and the unit never converges the edge
		return "agent:" + hashHex(relID+"|call|"+c.CreatedAt.Format(time.RFC3339Nano)+"|"+fmt.Sprint(time.Now().UnixNano()), 32)
	}
}

// nondedup reports a unit that cannot be deduplicated (an agent call without
// an execution): it is appended and never converges the edge.
func nondedup(c *domain.RelationshipContribution) bool {
	return c != nil && c.Provenance.Source != domain.SourceDistiller && c.Provenance.ExecutionID == ""
}

// contributionExistsLocked is the identity check inside a transaction.
func (d *Driver) contributionExistsLocked(ctx context.Context, id string) (bool, error) {
	rows, err := d.queryRowsLocked(ctx, "MATCH (c:RelationshipContribution {id: $id}) RETURN count(c) AS n", map[string]any{"id": id})
	if err != nil {
		return false, err
	}
	return len(rows) == 1 && asInt64(rows[0]["n"]) == 1, nil
}

// addContributionLocked appends a unit to an EXISTING edge (the match is
// the edge; a missing edge would be a silent no-op — the read-back count
// turns that into an error, so an orphan is impossible).
func (d *Driver) addContributionLocked(ctx context.Context, relID string, c *domain.RelationshipContribution, now time.Time) error {
	if c.ID == "" {
		c.ID = contributionID(relID, c)
	}
	c.RelID, c.CreatedAt = relID, now
	// this engine cannot bind an EMPTY list value: a unit without records
	// (an agent's assertion) omits the property (it reads back as no ids)
	args := map[string]any{"rel": relID, "id": c.ID, "source": string(c.Provenance.Source), "session_id": c.Provenance.SessionID,
		"execution_id": c.Provenance.ExecutionID, "agent_id": c.Provenance.AgentID, "basis": c.Basis,
		"requested_type": c.RequestedType, "asserted_from": c.AssertedFrom, "asserted_to": c.AssertedTo, "created_at": now}
	stmt := `
		MATCH ()-[r:Relates {id: $rel}]->()
		CREATE (c:RelationshipContribution {id: $id, rel_id: $rel, source: $source, session_id: $session_id, execution_id: $execution_id,
		                                   agent_id: $agent_id, basis: $basis, requested_type: $requested_type,
		                                   asserted_from: $asserted_from, asserted_to: $asserted_to, created_at: $created_at})`
	if len(c.RecordIDs) > 0 {
		stmt = `
		MATCH ()-[r:Relates {id: $rel}]->()
		CREATE (c:RelationshipContribution {id: $id, rel_id: $rel, source: $source, session_id: $session_id, execution_id: $execution_id,
		                                   agent_id: $agent_id, record_ids: $record_ids, basis: $basis, requested_type: $requested_type,
		                                   asserted_from: $asserted_from, asserted_to: $asserted_to, created_at: $created_at})`
		args["record_ids"] = c.RecordIDs
	}
	if err := d.execLocked(ctx, stmt, args); err != nil {
		return err
	}
	rows, err := d.queryRowsLocked(ctx, "MATCH (c:RelationshipContribution {id: $id}) RETURN count(c) AS n", map[string]any{"id": c.ID})
	if err != nil {
		return err
	}
	if len(rows) == 0 || asInt64(rows[0]["n"]) != 1 {
		return domain.NewAlayaError(domain.ErrInvalidInput, "relationship %s does not exist — no contribution recorded", relID)
	}
	return nil
}

// observeLocked is the heart of both write paths: find or create the
// edge, then record the unit — converging the confidence ONLY for a unit
// that is new. A unit that already exists (a retry, a re-execution) writes
// nothing and converges nothing.
func (d *Driver) observeLocked(ctx context.Context, rel *domain.Relationship, unit *domain.RelationshipContribution, now time.Time) (domain.Relationship, bool, error) {
	rows, err := d.queryRowsLocked(ctx, "MATCH (a:Entity {id: $from})-[r:Relates {type: $type}]->(b:Entity {id: $to}) RETURN "+relColumns+" LIMIT 1",
		map[string]any{"from": rel.From, "to": rel.To, "type": rel.Type})
	if err != nil {
		return domain.Relationship{}, false, err
	}
	if len(rows) > 0 {
		existing := rowToRelationship(rows[0])
		if unit != nil {
			if unit.CreatedAt.IsZero() {
				unit.CreatedAt = now
			}
			if unit.ID == "" {
				unit.ID = contributionID(existing.ID, unit)
			}
			if exists, err := d.contributionExistsLocked(ctx, unit.ID); err != nil {
				return domain.Relationship{}, false, err
			} else if exists {
				return existing, false, nil // the same unit again: no write, no convergence
			}
			if !nondedup(unit) { // a deduplicated unit converges once; a one-off call never does
				existing.Confidence = domain.ConvergeConfidence(existing.Confidence, domain.DefaultConfidenceAlpha)
				if err := d.execLocked(ctx, "MATCH ()-[r:Relates {id: $id}]->() SET r.confidence = $confidence",
					map[string]any{"id": existing.ID, "confidence": existing.Confidence}); err != nil {
					return domain.Relationship{}, false, err
				}
			}
			if err := d.addContributionLocked(ctx, existing.ID, unit, now); err != nil {
				return domain.Relationship{}, false, err
			}
			return existing, true, nil
		}
		existing.Confidence = domain.ConvergeConfidence(existing.Confidence, domain.DefaultConfidenceAlpha)
		if err := d.execLocked(ctx, "MATCH ()-[r:Relates {id: $id}]->() SET r.confidence = $confidence",
			map[string]any{"id": existing.ID, "confidence": existing.Confidence}); err != nil {
			return domain.Relationship{}, false, err
		}
		return existing, true, nil
	}
	// A MATCH that finds nothing makes CREATE a silent no-op in this
	// engine — a dangling endpoint must be an error inside the batch.
	for _, end := range []string{rel.From, rel.To} {
		rows, err := d.queryRowsLocked(ctx, "MATCH (e:Entity {id: $id}) RETURN count(e) AS n", map[string]any{"id": end})
		if err != nil {
			return domain.Relationship{}, false, err
		}
		if len(rows) == 0 || asInt64(rows[0]["n"]) != 1 {
			return domain.Relationship{}, false, domain.NewAlayaError(domain.ErrInvalidInput, "relationship endpoint %s does not exist", end)
		}
	}
	rel.ID = newRelID(rel.From, rel.To, rel.Type)
	rel.CreatedAt = now
	if err := d.execLocked(ctx, `
		MATCH (a:Entity {id: $from}), (b:Entity {id: $to})
		CREATE (a)-[:Relates {id: $id, type: $type, confidence: $confidence, realm: $realm, source: $source, session_id: $session_id,
		                      execution_id: $execution_id, agent_id: $agent_id, created_at: $created_at}]->(b)`,
		map[string]any{"realm": string(domain.NormalizeRealm(rel.Realm)), "from": rel.From, "to": rel.To, "id": rel.ID, "type": rel.Type, "confidence": rel.Confidence,
			"source": string(rel.Provenance.Source), "session_id": rel.Provenance.SessionID,
			"execution_id": rel.Provenance.ExecutionID, "agent_id": rel.Provenance.AgentID, "created_at": now}); err != nil {
		return domain.Relationship{}, false, err
	}
	if unit != nil {
		if err := d.addContributionLocked(ctx, rel.ID, unit, now); err != nil {
			return domain.Relationship{}, false, err
		}
	}
	return *rel, true, nil
}

// connectRelationshipLocked is the distillation batch's edge write with its
// unit (same index in the batch).
func (d *Driver) connectRelationshipLocked(ctx context.Context, rel *domain.Relationship, unit *domain.RelationshipContribution, now time.Time) (domain.Relationship, error) {
	got, _, err := d.observeLocked(ctx, rel, unit, now)
	return got, err
}

// ConnectObserved is the agent's `knowledge_connect` in ONE transaction
// (distill-relations D-R2, D-R5): the verb must be an accepted relation
// type (typed refusal with the accepted list), an `ent_…` reference must
// resolve (never a new entity named by an id), a NAME miss creates the
// endpoint under `other`; then the edge and the unit. The committed
// endpoint ids are returned (the event's affected ids).
func (d *Driver) ConnectObserved(ctx context.Context, req domain.ConnectRequest, host domain.AlayaHostContext) (domain.Relationship, []string, error) {
	var rel domain.Relationship
	var created []string
	err := d.withTx(ctx, func() error {
		created = created[:0]
		// the verb: accepted relation keys, names or aliases only
		typ, found, err := d.resolveOntologyTypeLocked(ctx, domain.KindRelation, req.Type)
		if err != nil {
			return err
		}
		if !found {
			return domain.NewAlayaError(domain.ErrInvalidInput, "relation type %q is not accepted; accepted: %s", req.Type, strings.Join(d.relationKeysLocked(ctx), ", "))
		}
		from, err := d.endpointForConnectLocked(ctx, req.From, host, &created)
		if err != nil {
			return err
		}
		to, err := d.endpointForConnectLocked(ctx, req.To, host, &created)
		if err != nil {
			return err
		}
		basis := domain.BasisAgentAssertion
		if len(req.EvidenceRecordIds) > 0 { // X4: a cited record makes the edge stated, never a bare assertion
			basis = domain.BasisStated
		}
		rel = domain.Relationship{From: from, To: to, Type: typ.Key, Realm: domain.RealmOf(host), Confidence: domain.BasisConfidence(basis), Provenance: host.Provenance()}
		now := time.Now().UTC()
		unit := &domain.RelationshipContribution{Provenance: host.Provenance(), Basis: basis, RecordIDs: req.EvidenceRecordIds, AssertedFrom: from, AssertedTo: to, CreatedAt: now}
		got, _, err := d.observeLocked(ctx, &rel, unit, now)
		rel = got
		return err
	})
	if err != nil {
		return domain.Relationship{}, nil, err
	}
	return rel, created, nil
}

// relationKeysLocked lists the accepted relation keys (the refusal's list).
func (d *Driver) relationKeysLocked(ctx context.Context) []string {
	rows, err := d.queryRowsLocked(ctx, "MATCH (t:OntologyType) WHERE t.kind = $kind AND t.status = $status RETURN t.key AS key ORDER BY t.key", map[string]any{"kind": string(domain.KindRelation), "status": string(domain.TypeAccepted)})
	if err != nil {
		return nil
	}
	keys := []string{}
	for _, r := range rows {
		keys = append(keys, asString(r["key"]))
	}
	return keys
}

// endpointForConnectLocked resolves an endpoint: an id must resolve (a
// dangling reference is an error, never a new entity named by an id); a
// name or alias resolves or is created under `other` (compatibility).
func (d *Driver) endpointForConnectLocked(ctx context.Context, ref string, host domain.AlayaHostContext, created *[]string) (string, error) {
	e, found, err := d.resolveEntityLocked(ctx, ref)
	if err != nil {
		return "", err
	}
	if found {
		return e.ID, nil
	}
	if strings.HasPrefix(ref, "ent_") {
		return "", domain.NewAlayaError(domain.ErrInvalidInput, "entity %s does not exist (an id is never created as a name)", ref)
	}
	now := time.Now().UTC()
	got, err := d.upsertEntityLocked(ctx, domain.EntityUpsert{Name: ref, Type: domain.EntityOther, OntologyType: domain.EntityOther}, now)
	if err != nil {
		return "", err
	}
	*created = append(*created, got.ID)
	return got.ID, nil
}

// resolveEntityLocked is ResolveEntity for a transaction body.
func (d *Driver) resolveEntityLocked(ctx context.Context, ref string) (domain.Entity, bool, error) {
	rows, err := d.queryRowsLocked(ctx, "MATCH (e:Entity {id: $id}) RETURN "+entityColumns+" LIMIT 1", map[string]any{"id": ref})
	if err != nil {
		return domain.Entity{}, false, err
	}
	if len(rows) == 0 {
		rows, err = d.queryRowsLocked(ctx, "MATCH (e:Entity {normalized_name: $n}) RETURN "+entityColumns+" LIMIT 1", map[string]any{"n": strings.ToLower(strings.TrimSpace(ref))})
		if err != nil {
			return domain.Entity{}, false, err
		}
	}
	if len(rows) == 0 {
		rows, err = d.queryRowsLocked(ctx, "MATCH (e:Entity) WHERE $ref IN e.aliases RETURN "+entityColumns+" LIMIT 1", map[string]any{"ref": strings.ToLower(strings.TrimSpace(ref))})
		if err != nil {
			return domain.Entity{}, false, err
		}
	}
	if len(rows) == 0 {
		return domain.Entity{}, false, nil
	}
	return rowToEntity(rows[0]), true, nil
}
