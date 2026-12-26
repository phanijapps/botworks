package ladybug

import (
	"context"
	"strings"

	"zbot/zh/domain"
)

// Operator forget on the real driver (R4): hard deletes in a transaction,
// with every reference cleaned up. Lists are rewritten read-then-write in
// Go (the engine's list functions are not relied upon); an edge whose
// ledger rows are all gone reads as `unrecorded` from then on.

// ForgetRecord removes one record and every reference to it (R4).
func (d *Driver) ForgetRecord(ctx context.Context, id string) (domain.ForgetCounts, error) {
	var c domain.ForgetCounts
	err := d.withTx(ctx, func() error {
		return d.forgetRecordLocked(ctx, id, &c)
	})
	if err != nil {
		return c, err
	}
	if c.Records == 0 {
		return c, domain.NewAlayaError(domain.ErrNotFound, "no record %s", id)
	}
	return c, nil
}

// ForgetRelationship removes one edge and its ledger rows (R4).
func (d *Driver) ForgetRelationship(ctx context.Context, id string) (domain.ForgetCounts, error) {
	var c domain.ForgetCounts
	err := d.withTx(ctx, func() error {
		return d.forgetRelationshipLocked(ctx, id, &c)
	})
	if err != nil {
		return c, err
	}
	if c.Relationships == 0 {
		return c, domain.NewAlayaError(domain.ErrNotFound, "no relationship %s", id)
	}
	return c, nil
}

// ForgetEntity removes one entity with its edges, ledger rows and mentions (R4).
func (d *Driver) ForgetEntity(ctx context.Context, id string) (domain.ForgetCounts, error) {
	var c domain.ForgetCounts
	err := d.withTx(ctx, func() error {
		rows, err := d.queryRowsLocked(ctx, `MATCH (e:Entity {id: $id}) RETURN e.id AS id`, map[string]any{"id": id})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return domain.NewAlayaError(domain.ErrNotFound, "no entity %s", id)
		}
		return d.forgetEntityLocked(ctx, id, &c)
	})
	return c, err
}

// ForgetRealm removes everything in a realm (R3 — the ward-deletion cascade).
func (d *Driver) ForgetRealm(ctx context.Context, realm domain.MemoryRealm) (domain.ForgetCounts, error) {
	var c domain.ForgetCounts
	err := d.withTx(ctx, func() error {
		recs, err := d.queryRowsLocked(ctx, `MATCH (m:Memory {realm: $realm}) RETURN m.id AS id`, map[string]any{"realm": string(realm)})
		if err != nil {
			return err
		}
		for _, r := range recs {
			if err := d.forgetRecordLocked(ctx, asString(r["id"]), &c); err != nil {
				return err
			}
		}
		rels, err := d.queryRowsLocked(ctx, `MATCH ()-[r:Relates {realm: $realm}]->() RETURN r.id AS id`, map[string]any{"realm": string(realm)})
		if err != nil {
			return err
		}
		for _, r := range rels {
			if err := d.forgetRelationshipLocked(ctx, asString(r["id"]), &c); err != nil {
				return err
			}
		}
		ents, err := d.queryRowsLocked(ctx, `MATCH (e:Entity {realm: $realm}) RETURN e.id AS id`, map[string]any{"realm": string(realm)})
		if err != nil {
			return err
		}
		for _, e := range ents {
			id := asString(e["id"])
			referenced, err := d.entityReferencedLocked(ctx, id)
			if err != nil {
				return err
			}
			if !referenced { // an entity with no reference left goes too
				if err := d.forgetEntityLocked(ctx, id, &c); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return c, err
}

func (d *Driver) forgetRecordLocked(ctx context.Context, id string, c *domain.ForgetCounts) error {
	rows, err := d.queryRowsLocked(ctx, `MATCH (m:Memory {id: $id}) RETURN m.id AS id`, map[string]any{"id": id})
	if err != nil || len(rows) == 0 {
		return err
	}
	if _, err := d.execCountLocked(ctx, `MATCH (:Memory {id: $id})-[x:Mentions]->() DELETE x`, map[string]any{"id": id}); err != nil {
		return err
	}
	n, err := d.execCountLocked(ctx, `MATCH (c:Contribution {record_id: $id}) DELETE c`, map[string]any{"id": id})
	if err != nil {
		return err
	}
	c.Contributions += n
	// The edge ledger rows that cite it as evidence lose the citation.
	ledger, err := d.queryRowsLocked(ctx, `MATCH (c:RelationshipContribution) WHERE $id IN c.record_ids RETURN c.id AS id, c.record_ids AS record_ids`, map[string]any{"id": id})
	if err != nil {
		return err
	}
	for _, row := range ledger {
		if err := d.setListLocked(ctx, "MATCH (c:RelationshipContribution {id: $cid}) SET c.record_ids = ", "cid", asString(row["id"]), withoutString(asStrings(row["record_ids"]), id)); err != nil {
			return err
		}
	}
	// The supersede links of the neighbours.
	if err := d.execLocked(ctx, `MATCH (n:Memory) WHERE n.supersedes = $id SET n.supersedes = ''`, map[string]any{"id": id}); err != nil {
		return err
	}
	if err := d.execLocked(ctx, `MATCH (n:Memory) WHERE n.superseded_by = $id SET n.superseded_by = ''`, map[string]any{"id": id}); err != nil {
		return err
	}
	if err := d.execLocked(ctx, `MATCH (m:Memory {id: $id}) DELETE m`, map[string]any{"id": id}); err != nil {
		return err
	}
	c.Records++
	return nil
}

func (d *Driver) forgetRelationshipLocked(ctx context.Context, id string, c *domain.ForgetCounts) error {
	rows, err := d.queryRowsLocked(ctx, `MATCH ()-[r:Relates {id: $id}]->() RETURN r.id AS id`, map[string]any{"id": id})
	if err != nil || len(rows) == 0 {
		return err
	}
	n, err := d.execCountLocked(ctx, `MATCH (c:RelationshipContribution {rel_id: $id}) DELETE c`, map[string]any{"id": id})
	if err != nil {
		return err
	}
	c.Contributions += n
	if err := d.execLocked(ctx, `MATCH ()-[r:Relates {id: $id}]->() DELETE r`, map[string]any{"id": id}); err != nil {
		return err
	}
	c.Relationships++
	return nil
}

func (d *Driver) forgetEntityLocked(ctx context.Context, id string, c *domain.ForgetCounts) error {
	for _, dir := range []string{`MATCH (a:Entity {id: $id})-[r:Relates]->() RETURN r.id AS id`, `MATCH ()-[r:Relates]->(a:Entity {id: $id}) RETURN r.id AS id`} {
		rels, err := d.queryRowsLocked(ctx, dir, map[string]any{"id": id})
		if err != nil {
			return err
		}
		for _, r := range rels {
			if err := d.forgetRelationshipLocked(ctx, asString(r["id"]), c); err != nil {
				return err
			}
		}
	}
	// Every mention: the derived Mentions edges (uncounted) and the entities
	// lists (the normative link — a mention is counted once).
	if _, err := d.execCountLocked(ctx, `MATCH (:Memory)-[x:Mentions]->(e:Entity {id: $id}) DELETE x`, map[string]any{"id": id}); err != nil {
		return err
	}
	recs, err := d.queryRowsLocked(ctx, `MATCH (m:Memory) WHERE $id IN m.entities RETURN m.id AS id, m.entities AS entities`, map[string]any{"id": id})
	if err != nil {
		return err
	}
	for _, row := range recs {
		if err := d.setListLocked(ctx, "MATCH (m:Memory {id: $mid}) SET m.entities = ", "mid", asString(row["id"]), withoutString(asStrings(row["entities"]), id)); err != nil {
			return err
		}
		c.Mentions++
	}
	if err := d.execLocked(ctx, `MATCH (e:Entity {id: $id}) DELETE e`, map[string]any{"id": id}); err != nil {
		return err
	}
	c.Entities++
	return nil
}

// entityReferencedLocked reports an entity some record or edge still names.
func (d *Driver) entityReferencedLocked(ctx context.Context, id string) (bool, error) {
	rows, err := d.queryRowsLocked(ctx, `MATCH (m:Memory) WHERE $id IN m.entities RETURN m.id AS id LIMIT 1`, map[string]any{"id": id})
	if err != nil {
		return false, err
	}
	if len(rows) > 0 {
		return true, nil
	}
	rows, err = d.queryRowsLocked(ctx, `MATCH (a:Entity {id: $id})-[r:Relates]->() RETURN r.id AS id LIMIT 1`, map[string]any{"id": id})
	if err != nil || len(rows) > 0 {
		return len(rows) > 0, err
	}
	rows, err = d.queryRowsLocked(ctx, `MATCH ()-[r:Relates]->(a:Entity {id: $id}) RETURN r.id AS id LIMIT 1`, map[string]any{"id": id})
	return len(rows) > 0, err
}

// execCountLocked runs a MATCH … DELETE inside the transaction and reports
// how many rows it removed: a prepared DELETE does not surface the deleted
// rows on this engine, so the count is taken first.
func (d *Driver) execCountLocked(ctx context.Context, cypher string, args map[string]any) (int, error) {
	i := strings.Index(cypher, " DELETE ")
	if i < 0 {
		return 0, domain.NewAlayaError(domain.ErrUnavailable, "forget: not a delete: %s", cypher)
	}
	rows, err := d.queryRowsLocked(ctx, cypher[:i]+" RETURN count(*) AS n", args)
	if err != nil {
		return 0, err
	}
	n := 0
	if len(rows) > 0 {
		n = int(asInt64(rows[0]["n"]))
	}
	if n == 0 {
		return 0, nil
	}
	return n, d.execLocked(ctx, cypher, args)
}

// setListLocked rewrites one row's list property. The engine cannot bind an
// EMPTY list as a parameter, so an empty result is written as the literal.
// `prefix` ends with "SET x.prop = "; `key`/`id` name the row.
func (d *Driver) setListLocked(ctx context.Context, prefix, key, id string, values []string) error {
	if len(values) == 0 {
		return d.execLocked(ctx, prefix+"[]", map[string]any{key: id})
	}
	return d.execLocked(ctx, prefix+"$list", map[string]any{key: id, "list": values})
}

func withoutString(xs []string, x string) []string {
	out := make([]string, 0, len(xs))
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}
