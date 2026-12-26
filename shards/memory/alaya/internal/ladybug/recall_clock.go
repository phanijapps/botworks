package ladybug

import (
	"context"
	"sort"
	"time"

	"zbot/zh/domain"
)

// The recall clock (v9, knowledge-graph F): a recall stamps the records it
// returned, and the dream's stale rule reads the rows no recall ever has.

// TouchRecalled stamps the records a recall returned — and lifts a stale flag
// they wore: a record recalled today is not stale. Best-effort by contract:
// the caller says a failure as an event and answers the recall regardless.
func (d *Driver) TouchRecalled(ctx context.Context, ids []string, now time.Time) error {
	if len(ids) == 0 {
		return nil // the engine cannot bind an empty list
	}
	return d.withTx(ctx, func() error {
		if err := d.execLocked(ctx, `UNWIND $ids AS id MATCH (m:Memory {id: id}) WITH m SET m.last_recalled_at = $now`, map[string]any{"ids": ids, "now": now}); err != nil {
			return err
		}
		// A recall lifts both flags a record earns by being left alone.
		return d.untagLocked(ctx, ids, []string{"stale", "consolidated"})
	})
}

// RedundantEvidence names the records of `ids` that back a relationship
// another record backs too. Two reads: who cites whom (a contribution's
// record_ids), then everything those relationships cite — a record is
// redundant when a relationship it backs is backed by any other record.
// NULL lists and rel ids drop out of the IN tests on their own.
func (d *Driver) RedundantEvidence(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := d.queryRows(ctx, `UNWIND $ids AS rid MATCH (c:RelationshipContribution) WHERE rid IN c.record_ids
		RETURN DISTINCT c.rel_id AS rel, rid AS rec`, map[string]any{"ids": ids})
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "redundant evidence: %v", err)
	}
	backs := map[string]map[string]bool{} // record -> the relationships it backs
	rels := []string{}
	for _, r := range rows {
		rec, rel := asString(r["rec"]), asString(r["rel"])
		if rec == "" || rel == "" {
			continue
		}
		if backs[rec] == nil {
			backs[rec] = map[string]bool{}
		}
		if !backs[rec][rel] {
			rels = append(rels, rel)
		}
		backs[rec][rel] = true
	}
	if len(rels) == 0 {
		return nil, nil
	}
	rows, err = d.queryRows(ctx, `MATCH (c:RelationshipContribution) WHERE c.rel_id IN $rels RETURN c.rel_id AS rel, c.record_ids AS record_ids`, map[string]any{"rels": rels})
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "redundant evidence: %v", err)
	}
	cited := map[string]map[string]bool{} // relationship -> every record it is backed by
	for _, r := range rows {
		rel := asString(r["rel"])
		if cited[rel] == nil {
			cited[rel] = map[string]bool{}
		}
		raw, _ := r["record_ids"].([]any)
		for _, x := range raw {
			cited[rel][asString(x)] = true
		}
	}
	var out []string
	for rec, mine := range backs {
		for rel := range mine {
			others := false
			for id := range cited[rel] {
				if id != rec {
					others = true
					break
				}
			}
			if others {
				out = append(out, rec)
				break
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// NeverRecalled lists a realm's active first-hand records no recall has ever
// returned and that are not flagged yet, created before `before` (so a
// brand-new record is never stale). Already-flagged rows are left out: the
// limit counts new flags, and a pass never re-counts yesterday's.
func (d *Driver) NeverRecalled(ctx context.Context, realm domain.MemoryRealm, before time.Time, limit int) ([]domain.MemoryRecord, error) {
	rows, err := d.queryRows(ctx, `MATCH (m:Memory {status: 'active', realm: $realm})
		WHERE m.last_recalled_at IS NULL AND m.created_at < $before
		  AND (m.source IS NULL OR m.source <> 'dream')
		  AND (m.tags IS NULL OR NOT 'stale' IN m.tags)
		RETURN `+memoryColumns+` ORDER BY m.created_at LIMIT $limit`,
		map[string]any{"realm": string(realm), "before": before, "limit": limit})
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "never-recalled: %v", err)
	}
	out := make([]domain.MemoryRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, rowToRecord(r))
	}
	return out, nil
}

// AddTags adds tags to records in place — a flag, never a revision. One
// transaction: a half-tagged merge candidate would be undecidable.
func (d *Driver) AddTags(ctx context.Context, ids []string, tags ...string) error {
	if len(ids) == 0 || len(tags) == 0 {
		return nil
	}
	return d.withTx(ctx, func() error {
		for _, tag := range tags {
			// A record written without tags stores NULL, and `NOT $tag IN NULL` is
			// NULL — the filter would match nothing, silently. The NULL list is
			// the empty one.
			if err := d.execLocked(ctx, `UNWIND $ids AS id MATCH (m:Memory {id: id})
				WHERE m.tags IS NULL OR NOT $tag IN m.tags
				WITH m SET m.tags = CASE WHEN m.tags IS NULL THEN [$tag] ELSE list_append(m.tags, $tag) END`, map[string]any{"ids": ids, "tag": tag}); err != nil {
				return err
			}
		}
		return nil
	})
}

// RemoveTags takes tags off records in place.
func (d *Driver) RemoveTags(ctx context.Context, ids []string, tags ...string) error {
	if len(ids) == 0 || len(tags) == 0 {
		return nil
	}
	return d.withTx(ctx, func() error { return d.untagLocked(ctx, ids, tags) })
}

// untagLocked is RemoveTags inside a transaction: read, filter in Go, SET
// once — the entity-union precedent: the engine takes no list comprehension
// here, and an emptied list is stored as NULL again (the write path's shape
// for a record without tags).
func (d *Driver) untagLocked(ctx context.Context, ids, tags []string) error {
	for _, id := range ids {
		rows, err := d.queryRowsLocked(ctx, `MATCH (m:Memory {id: $id}) RETURN m.tags AS tags`, map[string]any{"id": id})
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			continue // unknown id: nothing to untag
		}
		raw, _ := rows[0]["tags"].([]any)
		kept := make([]string, 0, len(raw))
		for _, t := range raw {
			if s := asString(t); !contains(tags, s) {
				kept = append(kept, s)
			}
		}
		var out any
		if len(kept) > 0 {
			out = kept
		}
		if err := d.execLocked(ctx, `MATCH (m:Memory {id: $id}) WITH m SET m.tags = $tags`, map[string]any{"id": id, "tags": out}); err != nil {
			return err
		}
	}
	return nil
}

// MergeRecords folds `from` into `into` with the write path's merge semantics,
// in one transaction: the bump (mention count, last_confirmed_at, confidence),
// the entity union (read, merge in Go, SET once — a blind list_append
// duplicates), `from`'s contributions and mentions re-pointed, `from`
// superseded.
func (d *Driver) MergeRecords(ctx context.Context, from, into string, now time.Time) error {
	if from == into {
		return domain.NewAlayaError(domain.ErrInvalidInput, "merge records: a record cannot merge into itself")
	}
	return d.withTx(ctx, func() error {
		// Both must be active: a superseded row is history, never re-superseded,
		// and a retried merge must not bump the count twice.
		if err := d.requireActiveLocked(ctx, "merge records", from, into); err != nil {
			return err
		}
		rows, err := d.queryRowsLocked(ctx, `MATCH (m:Memory {id: $id}) RETURN m.confidence AS c, m.mention_count AS n, m.entities AS e`, map[string]any{"id": into})
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return domain.NewAlayaError(domain.ErrNotFound, "merge records: %s not found", into)
		}
		c := asFloat(rows[0]["c"])
		n := int(asInt64(rows[0]["n"]))
		entities, _ := rows[0]["e"].([]any)
		ids := make([]string, 0, len(entities))
		for _, e := range entities {
			ids = append(ids, asString(e))
		}
		fromRows, err := d.queryRowsLocked(ctx, `MATCH (m:Memory {id: $id}) RETURN m.entities AS e`, map[string]any{"id": from})
		if err != nil {
			return err
		}
		if len(fromRows) != 1 {
			return domain.NewAlayaError(domain.ErrNotFound, "merge records: %s not found", from)
		}
		fromEntities, _ := fromRows[0]["e"].([]any)
		add := make([]string, 0, len(fromEntities))
		for _, e := range fromEntities {
			if id := asString(e); !contains(ids, id) {
				add = append(add, id)
			}
		}
		sets := `m.confidence = $confidence, m.mention_count = $mention_count, m.last_confirmed_at = $now, m.updated_at = $now`
		args := map[string]any{"into": into, "confidence": domain.ConvergeConfidence(c, domain.DefaultConfidenceAlpha), "mention_count": n + 1, "now": now}
		if len(add) > 0 {
			if err := d.execLocked(ctx, `UNWIND $ids AS eid MATCH (e:Entity {id: eid}), (m:Memory {id: $id}) CREATE (m)-[:Mentions {created_at: $now}]->(e)`, map[string]any{"ids": add, "id": into, "now": now}); err != nil {
				return err
			}
			ids = append(ids, add...)
			// The entity list is written only when it grows: the engine cannot
			// bind an empty list, and a record may name no entity at all.
			sets += `, m.entities = $entities`
			args["entities"] = ids
		}
		if err := d.execLocked(ctx, `MATCH (m:Memory {id: $into}) WITH m SET `+sets, args); err != nil {
			return err
		}
		if err := d.execLocked(ctx, `MATCH (c:Contribution {record_id: $from}) SET c.record_id = $into`, map[string]any{"from": from, "into": into}); err != nil {
			return err
		}
		if err := d.execLocked(ctx, `MATCH (from:Memory {id: $from})-[r:Mentions]->(e:Entity) DELETE r`, map[string]any{"from": from}); err != nil {
			return err
		}
		if err := d.execLocked(ctx, `MATCH (m:Memory {id: $from}) SET m.status = $status, m.superseded_by = $into, m.updated_at = $now`, map[string]any{"from": from, "into": into, "status": string(domain.MemoryStatusSuperseded), "now": now}); err != nil {
			return err
		}
		return nil
	})
}

// ApplyCorrection makes `candidate` the correction of `older`, in one
// transaction: the older statement is superseded and its validity ends now;
// the correction names it, takes the given confidence, loses the `drop` tags
// and gains the `add` ones.
func (d *Driver) ApplyCorrection(ctx context.Context, candidate, older string, confidence float64, drop, add []string, now time.Time) error {
	if candidate == older {
		return domain.NewAlayaError(domain.ErrInvalidInput, "apply correction: a record cannot correct itself")
	}
	return d.withTx(ctx, func() error {
		if err := d.requireActiveLocked(ctx, "apply correction", candidate, older); err != nil {
			return err
		}
		if err := d.execLocked(ctx, `MATCH (m:Memory {id: $older})
			WITH m SET m.status = $status, m.superseded_by = $candidate, m.valid_to = $now, m.updated_at = $now`,
			map[string]any{"older": older, "status": string(domain.MemoryStatusSuperseded), "candidate": candidate, "now": now}); err != nil {
			return err
		}
		rows, err := d.queryRowsLocked(ctx, `MATCH (m:Memory {id: $candidate}) RETURN m.tags AS tags`, map[string]any{"candidate": candidate})
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return domain.NewAlayaError(domain.ErrNotFound, "apply correction: %s not found", candidate)
		}
		raw, _ := rows[0]["tags"].([]any)
		tags := make([]string, 0, len(raw)+1)
		for _, t := range raw {
			if s := asString(t); !contains(drop, s) {
				tags = append(tags, s)
			}
		}
		tags = append(tags, add...)
		return d.execLocked(ctx, `MATCH (m:Memory {id: $candidate})
			WITH m SET m.supersedes = $older, m.confidence = $confidence, m.tags = $tags, m.updated_at = $now`,
			map[string]any{"candidate": candidate, "older": older, "confidence": confidence, "tags": tags, "now": now})
	})
}

// requireActiveLocked refuses an unknown or non-active row by name — the
// write path's rule (it supersedes only `WHERE m.status = 'active'`).
func (d *Driver) requireActiveLocked(ctx context.Context, what string, ids ...string) error {
	for _, id := range ids {
		rows, err := d.queryRowsLocked(ctx, `MATCH (m:Memory {id: $id}) RETURN m.status AS status`, map[string]any{"id": id})
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return domain.NewAlayaError(domain.ErrNotFound, "%s: %s not found", what, id)
		}
		if asString(rows[0]["status"]) != string(domain.MemoryStatusActive) {
			return domain.NewAlayaError(domain.ErrConflict, "%s: %s is not active", what, id)
		}
	}
	return nil
}
