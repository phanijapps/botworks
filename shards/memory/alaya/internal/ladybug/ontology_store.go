// The ontology registry's storage (knowledge-ontology D-O1): types are
// rows in OntologyType, votes in TypeProposal. Everything here is plain
// Cypher over the driver's locked helpers; the service layer (alaya)
// owns the rules — validation, promotion, decisions — and calls in.
package ladybug

import (
	"context"
	"strings"
	"time"
	"zbot/shard/memory/typeref"

	"zbot/zh/domain"
)

// ontologyRoots seeds the registry: the seven entity roots and the ten
// relation roots, each with the one sentence that explains it (D-O2).
// The key is the storage name; the aliases are the names the old prompt
// collapsed.
var ontologyRoots = []domain.OntologyType{
	{Kind: domain.KindEntity, Key: "person", Name: "person", Definition: "A human being."},
	{Kind: domain.KindEntity, Key: "project", Name: "project", Definition: "A sustained piece of work with a goal — a codebase, a document, a plan."},
	{Kind: domain.KindEntity, Key: "tool", Name: "tool", Definition: "Software or an instrument used to do work."},
	{Kind: domain.KindEntity, Key: "organization", Name: "organization", Definition: "A company, team, institution or other group.", Aliases: []string{"org"}},
	{Kind: domain.KindEntity, Key: "place", Name: "place", Definition: "A location — a city, a country, a building.", Aliases: []string{"location"}},
	{Kind: domain.KindEntity, Key: "concept", Name: "concept", Definition: "An idea, a technology, a topic or a field."},
	// The backbone (knowledge-graph B5): what the live data asked for.
	{Kind: domain.KindEntity, Key: "document", Name: "document", Definition: "A document — a file, a judgment, a statute, a paper, an image, a report."},
	{Kind: domain.KindEntity, Key: "event", Name: "event", Definition: "A dated occurrence — a signing, a launch, a ruling, a run."},
	{Kind: domain.KindEntity, Key: "claim", Name: "claim", Definition: "An assertion with a holder — who says what; never a fact by itself."},
	{Kind: domain.KindEntity, Key: "other", Name: "other", Definition: "Deliberately unclassified: a role, an artifact, anything the other roots do not fit."},
	{Kind: domain.KindRelation, Key: "member_of", Name: "member_of", Definition: "X is a member of the group Y.", FromTypes: []string{"person", "organization"}, ToTypes: []string{"organization"}},
	{Kind: domain.KindRelation, Key: "author_of", Name: "author_of", Definition: "X created Y — a work, a commit, a document.", FromTypes: []string{"person", "organization"}, ToTypes: []string{"document", "project", "tool", "claim"}},
	{Kind: domain.KindRelation, Key: "located_in", Name: "located_in", Definition: "X is physically or administratively in Y.", FromTypes: []string{"place", "organization", "person"}, ToTypes: []string{"place"}},
	{Kind: domain.KindRelation, Key: "part_of", Name: "part_of", Definition: "X is a component of Y."},
	{Kind: domain.KindRelation, Key: "uses", Name: "uses", Definition: "X uses Y as a tool or a dependency."},
	{Kind: domain.KindRelation, Key: "created", Name: "created", Definition: "X brought Y into existence."},
	{Kind: domain.KindRelation, Key: "prefers", Name: "prefers", Definition: "X favors Y over the alternatives.", FromTypes: []string{"person"}},
	{Kind: domain.KindRelation, Key: "works_on", Name: "works_on", Definition: "X actively works on Y.", FromTypes: []string{"person", "agent"}, ToTypes: []string{"project"}},
	{Kind: domain.KindRelation, Key: "owns", Name: "owns", Definition: "X possesses, or is responsible for, Y."},
	{Kind: domain.KindRelation, Key: "related_to", Name: "related_to", Definition: "An association with no more specific accepted relation."},
	// The wider vocabulary (knowledge-graph B5): the verbs the content
	// reached for and found missing.
	{Kind: domain.KindRelation, Key: "cites", Name: "cites", Definition: "X cites Y as a source or an authority.", ToTypes: []string{"document"}},
	{Kind: domain.KindRelation, Key: "ruled_on", Name: "ruled_on", Definition: "X (a court, a judge) ruled on Y (a case, a question).", FromTypes: []string{"organization", "person"}, ToTypes: []string{"document", "claim"}},
	{Kind: domain.KindRelation, Key: "enacted", Name: "enacted", Definition: "X (a legislature, an authority) enacted Y (a law, a rule).", FromTypes: []string{"organization"}, ToTypes: []string{"document"}},
	{Kind: domain.KindRelation, Key: "asserts", Name: "asserts", Definition: "X asserts Y (a claim).", ToTypes: []string{"claim"}},
	{Kind: domain.KindRelation, Key: "occurred_on", Name: "occurred_on", Definition: "X (an event) occurred on the date Y.", FromTypes: []string{"event"}},
	{Kind: domain.KindRelation, Key: "participant_in", Name: "participant_in", Definition: "X took part in Y (an event).", ToTypes: []string{"event"}},
	{Kind: domain.KindRelation, Key: "founded", Name: "founded", Definition: "X founded Y (an organization, a project).", FromTypes: []string{"person", "organization"}, ToTypes: []string{"organization", "project"}},
	{Kind: domain.KindRelation, Key: "employs", Name: "employs", Definition: "X employs Y (a person).", FromTypes: []string{"organization"}, ToTypes: []string{"person"}},
	{Kind: domain.KindRelation, Key: "subsidiary_of", Name: "subsidiary_of", Definition: "X is a subsidiary of Y.", FromTypes: []string{"organization"}, ToTypes: []string{"organization"}},
	{Kind: domain.KindRelation, Key: "collaborates_with", Name: "collaborates_with", Definition: "X collaborates with Y on an effort."},
	{Kind: domain.KindRelation, Key: "derives_from", Name: "derives_from", Definition: "X derives from Y (a source, a predecessor)."},
	{Kind: domain.KindRelation, Key: "caused_by", Name: "caused_by", Definition: "X was caused by Y."},
	{Kind: domain.KindRelation, Key: "targets", Name: "targets", Definition: "X targets Y (a goal, a market, a metric)."},
	{Kind: domain.KindRelation, Key: "produced", Name: "produced", Definition: "X produced Y (a work, an output, a result)."},
	{Kind: domain.KindRelation, Key: "participated_in", Name: "participated_in", Definition: "X participated in Y (a session, a run, an effort)."},
}

// SeedTypes returns the seed — the ONE list (the fake driver seeds from
// it too, so the two drivers cannot drift).
func SeedTypes() []domain.OntologyType {
	out := make([]domain.OntologyType, 0, len(ontologyRoots))
	out = append(out, ontologyRoots...)
	return out
}

// ontologyID is the storage identity, "kind:key": an entity type and a
// relation type may share a name, so the key alone does not identify.
func ontologyID(kind domain.OntologyKind, key string) string { return string(kind) + ":" + key }

// keyOf strips the kind prefix of a type id.
func keyOf(id string) string {
	if i := strings.IndexByte(id, ':'); i >= 0 {
		return id[i+1:]
	}
	return id
}

const ontologyColumns = "t.id AS id, t.key AS key, t.kind AS kind, t.name AS name, t.definition AS definition, t.aliases AS aliases, t.parent_key AS parent_key, t.status AS status, t.origin AS origin, t.decided_by AS decided_by, t.decided_at AS decided_at, t.revision AS revision, t.created_at AS created_at, t.updated_at AS updated_at"

// legacyDefinition explains a retired legacy entry in the card.
const legacyDefinition = "Stored before the registry existed — retired: readable, never assigned. Review it: accept it here to assign the name again, or leave it."

// ensureOntologyShape checks the registry tables' shape: an intermediate
// build (before the kind-qualified id) left OntologyType keyed by `key`
// and TypeProposal without type_id. Those tables then held only seed and
// legacy rows — never user data — so they are dropped and recreated.
// Returns true when they were recreated (the seed must run again).
func (d *Driver) ensureOntologyShape() (bool, error) {
	rows, err := d.queryRows(context.Background(), "CALL TABLE_INFO('OntologyType') RETURN name AS name", nil) // ctx-ok: F-17 schema step at open
	if err != nil {
		return false, nil // no table yet: schema.cypher creates it with the right shape
	}
	hasID := false
	for _, r := range rows {
		if asString(r["name"]) == "id" {
			hasID = true
		}
	}
	if hasID {
		return false, nil
	}
	for _, drop := range []string{"DROP TABLE TypeProposal", "DROP TABLE OntologyType"} {
		if err := d.queryDirect(drop); err != nil {
			return false, domain.NewAlayaError(domain.ErrUnavailable, "reshape ontology registry (%s): %v", drop, err)
		}
	}
	for _, create := range []string{
		`CREATE NODE TABLE OntologyType(id STRING PRIMARY KEY, key STRING, kind STRING, name STRING, definition STRING, aliases STRING[],
			parent_key STRING, status STRING, origin STRING, decided_by STRING, decided_at TIMESTAMP, revision INT64,
			created_at TIMESTAMP, updated_at TIMESTAMP)`,
		`CREATE NODE TABLE TypeProposal(id STRING PRIMARY KEY, type_id STRING, type_key STRING, session_id STRING, definition STRING,
			parent_key STRING, valid BOOLEAN, reason STRING, source STRING, execution_id STRING, agent_id STRING, created_at TIMESTAMP)`,
	} {
		if err := d.queryDirect(create); err != nil {
			return false, domain.NewAlayaError(domain.ErrUnavailable, "recreate ontology registry: %v", err)
		}
	}
	return true, nil
}

// seedOntology MERGEs the roots in (ON CREATE only: a renamed root keeps
// its name) — idempotent.
func (d *Driver) seedOntology(ctx context.Context) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, t := range ontologyRoots {
		if err := d.exec(ctx, `
			MERGE (t:OntologyType {id: $id})
			ON CREATE SET t.key = $key, t.kind = $kind, t.name = $name, t.definition = $definition, t.aliases = $aliases,
			              t.parent_key = '', t.status = $status, t.origin = $origin, t.decided_by = 'seed',
			              t.decided_at = timestamp($now), t.revision = 1, t.created_at = timestamp($now), t.updated_at = timestamp($now)`,
			map[string]any{"id": ontologyID(t.Kind, t.Key), "key": t.Key, "kind": string(t.Kind), "name": t.Name, "definition": t.Definition,
				"aliases": nonEmpty(t.Aliases), "status": string(domain.TypeAccepted), "origin": string(domain.OriginSeed), "now": now}); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "seed ontology type %s: %v", t.Key, err)
		}
	}
	return nil
}

// ensureOntologyTypeColumn adds Entity.ontology_type to databases created
// before v5 (fresh ones have it from schema.cypher) and fills it from
// the root — the one field the migration writes, on rows that never had
// it. No existing field is touched.
func (d *Driver) ensureOntologyTypeColumn(ctx context.Context) error {
	_, err := d.queryRows(ctx, "MATCH (e:Entity) RETURN e.ontology_type AS ot LIMIT 1", nil)
	if err != nil {
		if !strings.Contains(err.Error(), "ontology_type") {
			return domain.NewAlayaError(domain.ErrUnavailable, "probe ontology_type: %v", err)
		}
		if err := d.queryDirect("ALTER TABLE Entity ADD ontology_type STRING DEFAULT ''"); err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "add Entity.ontology_type: %v", err)
		}
	}
	// every row that never had a precise type takes its root (cheap, idempotent)
	if err := d.exec(ctx, "MATCH (e:Entity) WHERE e.ontology_type IS NULL OR e.ontology_type = '' SET e.ontology_type = e.type", nil); err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "backfill ontology_type: %v", err)
	}
	return nil
}

// registerLegacyTypes registers, VERBATIM, every type name already stored
// on entities and relationships that the registry does not know (D-O3,
// G1 P1-1): as a READABLE, NON-ASSIGNABLE entry — status retired, origin
// legacy, with usage and a review reason. Never accepted (frequency is
// not evidence that a one-off predicate such as `uses_` is valid), never
// pending (no manufactured votes). An entity name goes under `other` so
// it has a root; a relation name is a root of its own. A string that is
// not a valid key stays on its row, out of the registry. Rows are never
// rewritten. Idempotent.
func (d *Driver) registerLegacyTypes(ctx context.Context) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, sc := range []struct {
		kind  domain.OntologyKind
		query string
	}{
		{domain.KindEntity, `MATCH (e:Entity) WHERE e.type IS NOT NULL RETURN DISTINCT e.type AS name`},
		{domain.KindRelation, `MATCH ()-[r:Relates]->() WHERE r.type IS NOT NULL RETURN DISTINCT r.type AS name`},
	} {
		rows, err := d.queryRows(ctx, sc.query, nil)
		if err != nil {
			return domain.NewAlayaError(domain.ErrUnavailable, "scan legacy %s types: %v", sc.kind, err)
		}
		for _, row := range rows {
			name := asString(row["name"]) // verbatim: no case or whitespace repair
			if name == "" || !domain.EntityType(name).Valid() {
				continue // not a key: the row keeps it; the registry cannot show it
			}
			known, err := d.ontologyKeyExists(ctx, sc.kind, name)
			if err != nil {
				return err
			}
			if known {
				continue
			}
			parent := ""
			if sc.kind == domain.KindEntity {
				parent = "other" // so the entry has a root; other is never a new-assignment fallback
			}
			if err := d.exec(ctx, `
				MERGE (t:OntologyType {id: $id})
				ON CREATE SET t.key = $key, t.kind = $kind, t.name = $key, t.definition = $definition, t.aliases = [],
				              t.parent_key = $parent, t.status = $status, t.origin = $origin, t.decided_by = 'legacy',
				              t.decided_at = timestamp($now), t.revision = 1, t.created_at = timestamp($now), t.updated_at = timestamp($now)`,
				map[string]any{"id": ontologyID(sc.kind, name), "key": name, "kind": string(sc.kind), "parent": parent,
					"definition": legacyDefinition, "status": string(domain.TypeRetired), "origin": string(domain.OriginLegacy), "now": now}); err != nil {
				return domain.NewAlayaError(domain.ErrUnavailable, "register legacy %s type %s: %v", sc.kind, name, err)
			}
		}
	}
	return nil
}

// LegacyTypeHistogram reports, per kind, how many rows carry each raw
// stored type string — the copy proof prints it (G1 P1-1: counts by raw
// label, not a row total).
func (d *Driver) LegacyTypeHistogram(ctx context.Context) (map[domain.OntologyKind]map[string]int, error) {
	out := map[domain.OntologyKind]map[string]int{}
	for _, sc := range []struct {
		kind  domain.OntologyKind
		query string
	}{
		{domain.KindEntity, `MATCH (e:Entity) WHERE e.type IS NOT NULL RETURN e.type AS name, count(e) AS n`},
		{domain.KindRelation, `MATCH ()-[r:Relates]->() WHERE r.type IS NOT NULL RETURN r.type AS name, count(r) AS n`},
	} {
		rows, err := d.queryRows(ctx, sc.query, nil)
		if err != nil {
			return nil, domain.NewAlayaError(domain.ErrUnavailable, "histogram %s: %v", sc.kind, err)
		}
		out[sc.kind] = map[string]int{}
		for _, row := range rows {
			out[sc.kind][asString(row["name"])] = int(asInt64(row["n"]))
		}
	}
	return out, nil
}

func (d *Driver) ontologyKeyExists(ctx context.Context, kind domain.OntologyKind, key string) (bool, error) {
	rows, err := d.queryRows(ctx, "MATCH (t:OntologyType {id: $id}) RETURN count(t) AS n", map[string]any{"id": ontologyID(kind, key)})
	if err != nil {
		return false, domain.NewAlayaError(domain.ErrUnavailable, "ontology lookup: %v", err)
	}
	return len(rows) == 1 && asInt64(rows[0]["n"]) == 1, nil
}

// nonEmpty keeps the engine happy: it cannot bind an empty LIST.
func nonEmpty(s []string) []string {
	if len(s) == 0 {
		return []string{""}
	}
	return s
}

// ListOntologyTypes pages the registry, ordered by (kind, name, key),
// with the derived support (distinct valid proposing sessions) and
// usage (entities or relationships typed with the key). The cursor is
// the last key of the page; `kind` and `status` filter.
func (d *Driver) ListOntologyTypes(ctx context.Context, kind, status string, limit int, cursor string) (domain.OntologyTypePage, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := "MATCH (t:OntologyType) WHERE 1 = 1"
	args := map[string]any{"lim": limit + 1}
	if kind != "" {
		q += " AND t.kind = $kind"
		args["kind"] = kind
	}
	if status != "" {
		q += " AND t.status = $status"
		args["status"] = status
	}
	if cursor != "" {
		q += " AND t.id > $cursor"
		args["cursor"] = cursor
	}
	q += " RETURN " + ontologyColumns + " ORDER BY t.kind, t.name, t.id LIMIT $lim"
	rows, err := d.queryRows(ctx, q, args)
	if err != nil {
		return domain.OntologyTypePage{}, domain.NewAlayaError(domain.ErrUnavailable, "list ontology types: %v", err)
	}
	page := domain.OntologyTypePage{Items: []domain.OntologyType{}}
	for _, row := range rows {
		if len(page.Items) == limit {
			page.NextCursor = page.Items[limit-1].ID
			break
		}
		t := rowToOntologyType(row)
		if err := d.fillCounts(ctx, &t); err != nil {
			return domain.OntologyTypePage{}, err
		}
		page.Items = append(page.Items, t)
	}
	return page, nil
}

// GetOntologyType returns one type (by its kind-qualified id) with its
// proposals; found is false when the id does not exist.
func (d *Driver) GetOntologyType(ctx context.Context, id string) (domain.OntologyType, []domain.TypeProposal, bool, error) {
	rows, err := d.queryRows(ctx, "MATCH (t:OntologyType {id: $id}) RETURN "+ontologyColumns, map[string]any{"id": id})
	if err != nil {
		return domain.OntologyType{}, nil, false, domain.NewAlayaError(domain.ErrUnavailable, "get ontology type: %v", err)
	}
	if len(rows) == 0 {
		return domain.OntologyType{}, nil, false, nil
	}
	t := rowToOntologyType(rows[0])
	if err := d.fillCounts(ctx, &t); err != nil {
		return domain.OntologyType{}, nil, false, err
	}
	proposals, err := d.proposalsFor(ctx, id)
	if err != nil {
		return domain.OntologyType{}, nil, false, err
	}
	return t, proposals, true, nil
}

// ResolveOntologyType finds a type of a kind by key, canonical name or
// alias (normalized, case-insensitive). Only accepted types resolve for
// assignment; callers that need pending ones use GetOntologyType.
func (d *Driver) ResolveOntologyType(ctx context.Context, kind domain.OntologyKind, nameOrAlias string) (domain.OntologyType, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.resolveOntologyTypeLocked(ctx, kind, nameOrAlias)
}

// resolveOntologyTypeLocked is ResolveOntologyType for a transaction body.
func (d *Driver) resolveOntologyTypeLocked(ctx context.Context, kind domain.OntologyKind, nameOrAlias string) (domain.OntologyType, bool, error) {
	n := typeref.Normalize(nameOrAlias)
	if n == "" {
		return domain.OntologyType{}, false, nil
	}
	rows, err := d.queryRowsLocked(ctx, "MATCH (t:OntologyType) WHERE t.kind = $kind AND t.status = $status RETURN "+ontologyColumns,
		map[string]any{"kind": string(kind), "status": string(domain.TypeAccepted)})
	if err != nil {
		return domain.OntologyType{}, false, domain.NewAlayaError(domain.ErrUnavailable, "resolve ontology type: %v", err)
	}
	for _, row := range rows {
		t := rowToOntologyType(row)
		if typeref.Matches(n, t.Key, t.Name, t.Aliases) {
			return t, true, nil
		}
	}
	return domain.OntologyType{}, false, nil
}

// OntologyAncestors walks parent_key up to the root (the id itself
// first). Bounded by MaxTypeDepth + 1 steps: a longer chain means the
// hierarchy is inconsistent and is reported, not followed forever.
func (d *Driver) OntologyAncestors(ctx context.Context, id string) ([]string, error) {
	chain := []string{}
	cur := id
	kind := ""
	for i := 0; i <= domain.MaxTypeDepth+1 && cur != ""; i++ {
		rows, err := d.queryRows(ctx, "MATCH (t:OntologyType {id: $id}) RETURN t.parent_key AS parent, t.kind AS kind", map[string]any{"id": cur})
		if err != nil {
			return nil, domain.NewAlayaError(domain.ErrUnavailable, "ontology ancestors: %v", err)
		}
		if len(rows) == 0 {
			return nil, domain.NewAlayaError(domain.ErrInvalidInput, "ontology type %q does not exist", cur)
		}
		chain = append(chain, cur)
		kind = asString(rows[0]["kind"]) // parent_key is the parent's KEY: qualify it with the kind
		parent := asString(rows[0]["parent"])
		if parent != "" {
			parent = kind + ":" + parent
		}
		for _, seen := range chain[:len(chain)-1] {
			if seen == parent {
				return nil, domain.NewAlayaError(domain.ErrInvalidInput, "ontology hierarchy has a cycle at %q", cur)
			}
		}
		cur = parent
	}
	if cur != "" {
		return nil, domain.NewAlayaError(domain.ErrInvalidInput, "ontology hierarchy under %q is deeper than %d", id, domain.MaxTypeDepth)
	}
	return chain, nil
}

// CountOntologyTypes returns the number of types in a status (the caps).
func (d *Driver) CountOntologyTypes(ctx context.Context, status domain.OntologyStatus) (int, error) {
	rows, err := d.queryRows(ctx, "MATCH (t:OntologyType {status: $status}) RETURN count(t) AS n", map[string]any{"status": string(status)})
	if err != nil {
		return 0, domain.NewAlayaError(domain.ErrUnavailable, "count ontology types: %v", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return int(asInt64(rows[0]["n"])), nil
}
