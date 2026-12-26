package ladybug

import (
	"context"
	"time"

	"zbot/zh/domain"
)

// MergeEntities folds `from` into `to` in ONE transaction (knowledge-graph B1
// v3): every record citing `from` cites `to` (its derived Mentions edge
// follows), every edge through `from` is re-pointed with its contribution
// units, an edge between the two rows — a self-loop on the survivor — is
// dropped, the mention count, aliases and visibility fold, and the folded
// row is deleted. A merge MOVES evidence, it adds none: a re-pointed unit
// never converges the target edge's confidence — the higher of the two stands.
func (d *Driver) MergeEntities(ctx context.Context, from, to string) (domain.MergeOutcome, error) {
	var out domain.MergeOutcome
	err := d.withTx(ctx, func() error {
		for _, id := range []string{from, to} {
			rows, err := d.queryRowsLocked(ctx, `MATCH (e:Entity {id: $id}) RETURN e.id AS id`, map[string]any{"id": id})
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return domain.NewAlayaError(domain.ErrNotFound, "no entity %s", id)
			}
		}
		if from == to {
			return domain.NewAlayaError(domain.ErrInvalidInput, "an entity cannot be merged into itself")
		}
		return d.mergeEntitiesLocked(ctx, from, to, &out)
	})
	if err != nil {
		return domain.MergeOutcome{}, err
	}
	out.Into, out.Folded = to, from
	return out, nil
}

func (d *Driver) mergeEntitiesLocked(ctx context.Context, from, to string, out *domain.MergeOutcome) error {
	now := time.Now().UTC()
	// 1. Records: the entities list is the normative link; Mentions is derived from it.
	recs, err := d.queryRowsLocked(ctx, `MATCH (m:Memory) WHERE $from IN m.entities RETURN m.id AS id, m.entities AS entities`, map[string]any{"from": from})
	if err != nil {
		return err
	}
	for _, row := range recs {
		mid := asString(row["id"])
		list := withoutString(asStrings(row["entities"]), from)
		if !contains(list, to) {
			list = append(list, to)
		}
		if err := d.setListLocked(ctx, "MATCH (m:Memory {id: $mid}) SET m.entities = ", "mid", mid, list); err != nil {
			return err
		}
		if err := d.execLocked(ctx, `MATCH (:Memory {id: $mid})-[x:Mentions]->(:Entity {id: $from}) DELETE x`, map[string]any{"mid": mid, "from": from}); err != nil {
			return err
		}
		if err := d.execLocked(ctx, `MATCH (m:Memory {id: $mid}) MATCH (e:Entity {id: $to}) WHERE NOT EXISTS { MATCH (m)-[:Mentions]->(e) } CREATE (m)-[:Mentions {created_at: m.created_at}]->(e)`, map[string]any{"mid": mid, "to": to}); err != nil {
			return err
		}
		out.Records++
	}
	// 2. Edges through `from`, both ways: re-pointed with their units, or dropped
	//    when the other end is `to` (a self-loop on the survivor).
	type edge struct {
		id, other string
		source    bool // `from` was the edge's source
	}
	var edges []edge
	for _, dir := range []struct {
		q      string
		source bool
	}{
		{`MATCH (a:Entity {id: $from})-[r:Relates]->(b:Entity) RETURN r.id AS id, b.id AS other`, true},
		{`MATCH (a:Entity)-[r:Relates]->(b:Entity {id: $from}) RETURN r.id AS id, a.id AS other`, false},
	} {
		rows, err := d.queryRowsLocked(ctx, dir.q, map[string]any{"from": from})
		if err != nil {
			return err
		}
		for _, r := range rows {
			edges = append(edges, edge{asString(r["id"]), asString(r["other"]), dir.source})
		}
	}
	for _, e := range edges {
		other := e.other
		if other == to {
			var c domain.ForgetCounts
			if err := d.forgetRelationshipLocked(ctx, e.id, &c); err != nil {
				return err
			}
			out.Dropped++
			continue
		}
		if err := d.repointEdgeLocked(ctx, e.id, e.source, from, to, other, now); err != nil {
			return err
		}
		out.Edges++
	}
	// 3. The fold: mention count, last mention, visibility, and the aliases
	//    that collide with no other row.
	rows, err := d.queryRowsLocked(ctx, `MATCH (e:Entity {id: $id}) RETURN `+entityColumns, map[string]any{"id": from})
	if err != nil || len(rows) == 0 {
		return err
	}
	folded := rowToEntity(rows[0])
	rows, err = d.queryRowsLocked(ctx, `MATCH (e:Entity {id: $id}) RETURN `+entityColumns, map[string]any{"id": to})
	if err != nil || len(rows) == 0 {
		return err
	}
	survivor := rowToEntity(rows[0])
	aliases := survivor.Aliases
	for _, a := range append([]string{folded.NormalizedName}, folded.Aliases...) {
		if a == "" || a == survivor.NormalizedName || contains(aliases, a) {
			continue
		}
		free, err := d.spellingFreeLocked(ctx, a, to, from)
		if err != nil {
			return err
		}
		if free {
			aliases = append(aliases, a)
		}
	}
	for _, r := range folded.VisibleIn { // the survivor is seen wherever the folded row was
		domain.VisibleNow(&survivor, r)
	}
	last := survivor.LastMentionedAt
	if folded.LastMentionedAt != nil && (last == nil || folded.LastMentionedAt.After(*last)) {
		last = folded.LastMentionedAt
	}
	set := `MATCH (e:Entity {id: $to}) SET e.mention_count = e.mention_count + $mc`
	args := map[string]any{"to": to, "mc": folded.MentionCount}
	if len(aliases) > 0 { // the engine cannot bind an EMPTY list (the bump path's rule)
		set += `, e.aliases = $aliases`
		args["aliases"] = aliases
	}
	if visible := realmStrings(survivor.VisibleIn); len(visible) > 0 {
		set += `, e.visible_in = $visible`
		args["visible"] = visible
	}
	if last != nil {
		set += `, e.last_mentioned_at = $lm`
		args["lm"] = *last
	}
	if err := d.execLocked(ctx, set, args); err != nil {
		return err
	}
	out.Aliases = len(aliases) - len(survivor.Aliases)
	// 4. The folded row: nothing points at it any more.
	if err := d.execLocked(ctx, `MATCH (e:Entity {id: $from}) DELETE e`, map[string]any{"from": from}); err != nil {
		return err
	}
	return nil
}

// repointEdgeLocked moves one edge (with its units) off `from` onto `to`: onto
// the target edge of the same type when one exists (the units join it; the
// confidence is the higher of the two), else onto a new edge carrying the old
// one's confidence and realm. Then the old edge and its ledger rows go.
func (d *Driver) repointEdgeLocked(ctx context.Context, id string, fromIsSource bool, from, to, other string, now time.Time) error {
	rows, err := d.queryRowsLocked(ctx, "MATCH (a:Entity)-[r:Relates {id: $id}]->(b:Entity) RETURN "+relColumns, map[string]any{"id": id})
	if err != nil || len(rows) == 0 {
		return err
	}
	old := rowToRelationship(rows[0])
	newFrom, newTo := other, to
	if fromIsSource {
		newFrom, newTo = to, other
	}
	rows, err = d.queryRowsLocked(ctx, `MATCH (a:Entity {id: $from})-[r:Relates {type: $type}]->(b:Entity {id: $to}) RETURN `+relColumns,
		map[string]any{"from": newFrom, "type": old.Type, "to": newTo})
	if err != nil {
		return err
	}
	var target domain.Relationship
	if len(rows) > 0 {
		target = rowToRelationship(rows[0])
		if old.Confidence > target.Confidence {
			if err := d.execLocked(ctx, "MATCH ()-[r:Relates {id: $id}]->() SET r.confidence = $confidence", map[string]any{"id": target.ID, "confidence": old.Confidence}); err != nil {
				return err
			}
		}
	} else {
		rel := domain.Relationship{From: newFrom, To: newTo, Type: old.Type, Realm: old.Realm, Confidence: old.Confidence, Provenance: old.Provenance}
		got, err := d.connectRelationshipLocked(ctx, &rel, nil, now)
		if err != nil {
			return err
		}
		target = got
	}
	units, err := d.queryRowsLocked(ctx, `MATCH (c:RelationshipContribution {rel_id: $rel}) RETURN `+contributionColumns, map[string]any{"rel": id})
	if err != nil {
		return err
	}
	for _, u := range units {
		unit := rowToContribution(u)
		unit.ID, unit.RelID = "", target.ID // a new unit on the target edge; what was asserted stays as it was asserted
		if err := d.addContributionLocked(ctx, target.ID, &unit, now); err != nil {
			return err
		}
	}
	var c domain.ForgetCounts
	return d.forgetRelationshipLocked(ctx, id, &c)
}

// spellingFreeLocked reports whether no entity other than the survivor and
// the row being folded into it carries the normalized spelling as its name
// or an alias — the folded row's own spellings are exactly what may move.
func (d *Driver) spellingFreeLocked(ctx context.Context, spelling, keep, folded string) (bool, error) {
	rows, err := d.queryRowsLocked(ctx, `MATCH (e:Entity) WHERE e.id <> $keep AND e.id <> $folded AND (e.normalized_name = $n OR $n IN e.aliases) RETURN count(e) AS n`, map[string]any{"keep": keep, "folded": folded, "n": spelling})
	if err != nil {
		return false, err
	}
	return len(rows) == 0 || asInt64(rows[0]["n"]) == 0, nil
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
