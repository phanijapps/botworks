package ladybug

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
	"zbot/shard/memory/textutil"

	"zbot/zh/domain"
)

// --- knowledge graph ----------------------------------------------------------

var entityColumns = entityCols("e")

// entityColsPrefixed aliases every column with an ent_ prefix so entity
// and relationship columns never collide in one row map.
func entityColsPrefixed(a string) string {
	return a + `.id AS ent_id, ` + a + `.type AS ent_type, ` + a + `.ontology_type AS ent_ontology_type, ` + a + `.name AS ent_name,
	` + a + `.normalized_name AS ent_normalized_name, ` + a + `.aliases AS ent_aliases,
	` + a + `.realm AS ent_realm, ` + a + `.visible_in AS ent_visible_in, ` + a + `.private AS ent_private,
	` + a + `.confidence AS ent_confidence, ` + a + `.mention_count AS ent_mention_count,
	` + a + `.last_mentioned_at AS ent_last_mentioned_at`
}

func rowToEntityPrefixed(row map[string]any) domain.Entity {
	prefixed := map[string]any{}
	for k, v := range row {
		if strings.HasPrefix(k, "ent_") {
			prefixed[k[4:]] = v
		}
	}
	return rowToEntity(prefixed)
}

// entityCols builds the entity column list for a given node alias.
func entityCols(a string) string {
	return a + `.id AS id, ` + a + `.type AS type, ` + a + `.ontology_type AS ontology_type, ` + a + `.name AS name,
	` + a + `.normalized_name AS normalized_name, ` + a + `.aliases AS aliases,
	` + a + `.realm AS realm, ` + a + `.visible_in AS visible_in, ` + a + `.private AS private,
	` + a + `.confidence AS confidence, ` + a + `.mention_count AS mention_count,
	` + a + `.last_mentioned_at AS last_mentioned_at`
}

func rowToEntity(row map[string]any) domain.Entity {
	e := domain.Entity{
		ID: asString(row["id"]), Type: domain.EntityType(asString(row["type"])), OntologyType: domain.EntityType(asString(row["ontology_type"])),
		Name: asString(row["name"]), NormalizedName: asString(row["normalized_name"]),
		Aliases: asStrings(row["aliases"]), Confidence: asFloat(row["confidence"]),
		Realm: domain.MemoryRealm(asString(row["realm"])), Private: asBool(row["private"]),
		MentionCount: asInt64(row["mention_count"]),
	}
	for _, v := range asStrings(row["visible_in"]) { // the stored list is STRING: back to the realm type
		e.VisibleIn = append(e.VisibleIn, domain.MemoryRealm(v))
	}
	if t, ok := asTime(row["last_mentioned_at"]); ok {
		e.LastMentionedAt = &t
	}
	return e
}

// UpsertEntityByName — UpsertEntityByName creates or updates an entity keyed by its canonical name.
// UpsertEntityByName creates or bumps an entity. root is the coarse type
// (the seven); ontologyType the precise registry key ("" = the root). On
// an existing entity a non-empty ontologyType replaces the stored one —
// the service decides whether that is a refinement (knowledge-ontology
// D-O4 / G1 P1-4: never a sibling, never bulk).
// UpsertEntityByName is the agent path's typed upsert: one implementation
// with the distiller's (upsertEntityLocked, under the driver lock) — the
// precise type must be accepted, aliases resolve, a repeat bumps.
func (d *Driver) UpsertEntityByName(ctx context.Context, name string, root, ontologyType domain.EntityType, aliases []string, confidence *float64, now time.Time) (domain.Entity, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.upsertEntityLocked(ctx, domain.EntityUpsert{Name: name, Type: root, OntologyType: ontologyType, Aliases: aliases, Confidence: confidence}, now)
}

// UpsertEntity is the service's typed upsert with a resolved reference
// (the row's id): the same locked path, id-first.
func (d *Driver) UpsertEntity(ctx context.Context, e domain.EntityUpsert) (domain.Entity, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.upsertEntityLocked(ctx, e, time.Now().UTC())
}

func (d *Driver) entityByNorm(ctx context.Context, norm string, scopes []string) (domain.Entity, bool, error) {
	clause, clauseArgs := domain.ResolveScopes(scopes).EntityClause("e", "scopes")
	args := map[string]any{"norm": norm}
	for k, v := range clauseArgs {
		args[k] = v
	}
	rows, err := d.queryRows(ctx,
		"MATCH (e:Entity {normalized_name: $norm}) WHERE 1 = 1"+clause+" RETURN "+entityColumns,
		args)
	if err != nil {
		return domain.Entity{}, false, err
	}
	if len(rows) == 0 {
		return domain.Entity{}, false, nil
	}
	return rowToEntity(rows[0]), true, nil
}

// ResolveEntity — ResolveEntity resolves an entity reference to its canonical entity, if known.
func (d *Driver) ResolveEntity(ctx context.Context, ref string, scopes []string) (domain.Entity, bool, error) {
	set := domain.ResolveScopes(scopes) // outside the scopes a private entity does not exist to this read (R1)
	clause, clauseArgs := set.EntityClause("e", "scopes")
	bind := func(args map[string]any) map[string]any {
		for k, v := range clauseArgs {
			args[k] = v
		}
		return args
	}
	// 1. Exact alaya id.
	rows, err := d.queryRows(ctx, "MATCH (e:Entity {id: $id}) WHERE 1 = 1"+clause+" RETURN "+entityColumns, bind(map[string]any{"id": ref}))
	if err != nil {
		return domain.Entity{}, false, err
	}
	if len(rows) > 0 {
		return rowToEntity(rows[0]), true, nil
	}
	// 2. Normalized name.
	norm := textutil.NormalizeText(ref)
	if e, ok, err := d.entityByNorm(ctx, norm, scopes); err != nil || ok {
		return e, ok, err
	}
	// 3. Alias (normalized).
	rows, err = d.queryRows(ctx, `
		MATCH (e:Entity) WHERE $ref IN e.aliases`+clause+`
		RETURN `+entityColumns+" LIMIT 1", bind(map[string]any{"ref": norm}))
	if err != nil {
		return domain.Entity{}, false, err
	}
	if len(rows) == 0 {
		return domain.Entity{}, false, nil
	}
	return rowToEntity(rows[0]), true, nil
}

// SearchEntities — exported library symbol.
func (d *Driver) SearchEntities(ctx context.Context, req domain.EntitySearchRequest) (domain.Page[domain.Entity], error) {
	prefix := textutil.NormalizeText(req.Prefix)
	limit := req.Limit
	if limit <= 0 {
		limit = domain.RecallDefaultLimit
	}
	typeFilter := ""
	args := map[string]any{"lim": limit + 1}
	entityClause, clauseArgs := domain.ResolveScopes(req.Scopes).EntityClause("e", "scopes") // a private entity is invisible outside its realms (R1)
	bindScope := func(a map[string]any) map[string]any {
		for k, v := range clauseArgs {
			a[k] = v
		}
		return a
	}
	if req.Type != "" {
		typeFilter = " AND e.type = $type"
		args["type"] = string(req.Type)
	}
	if len(req.Keys) > 0 { // the precise type and its descendants ('' = the root on rows that never had one)
		typeFilter += " AND (e.ontology_type IN $keys OR (e.ontology_type = '' AND e.type IN $keys))"
		args["keys"] = req.Keys
	}
	// Rank 1: name-prefix matches (empty prefix matches all names).
	fetch := func(where string) ([]domain.Entity, error) {
		a := map[string]any{}
		for k, v := range args {
			a[k] = v
		}
		if prefix != "" {
			a["prefix"] = prefix
		}
		rows, err := d.queryRows(ctx, `
			MATCH (e:Entity) WHERE `+where+typeFilter+entityClause+`
			RETURN `+entityColumns+`
			ORDER BY e.name ASC, e.id ASC LIMIT $lim`, bindScope(a))
		if err != nil {
			return nil, err
		}
		out := make([]domain.Entity, 0, len(rows))
		for _, row := range rows {
			out = append(out, rowToEntity(row))
		}
		return out, nil
	}
	nameWhere := "1 = 1"
	if prefix != "" {
		nameWhere = "e.normalized_name STARTS WITH $prefix"
	}
	byName, err := fetch(nameWhere)
	if err != nil {
		return domain.Page[domain.Entity]{}, err
	}
	// Rank 2: alias-prefix matches — fetched separately and filtered in
	// Go (the engine has no list-comprehension prefix predicate; v1
	// bounds the scan, personal-scale graphs only).
	var byAlias []domain.Entity
	if prefix != "" {
		aliasRows, err := d.queryRows(ctx, `
			MATCH (e:Entity) WHERE size(e.aliases) > 0`+typeFilter+`
			RETURN `+entityColumns+`
			ORDER BY e.name ASC LIMIT 1000`, args)
		if err != nil {
			return domain.Page[domain.Entity]{}, err
		}
		for _, row := range aliasRows {
			e := rowToEntity(row)
			for _, a := range e.Aliases {
				if len(a) >= len(prefix) && a[:len(prefix)] == prefix {
					byAlias = append(byAlias, e)
					break
				}
			}
		}
	}
	items := dedupeEntities(append(byName, byAlias...))
	if len(items) > limit {
		items = items[:limit]
	}
	return domain.Page[domain.Entity]{Items: items}, nil
}

func dedupeEntities(list []domain.Entity) []domain.Entity {
	seen := map[string]bool{}
	out := list[:0]
	for _, e := range list {
		if !seen[e.ID] {
			seen[e.ID] = true
			out = append(out, e)
		}
	}
	return out
}

const relColumns = `r.id AS rel_id, r.type AS type, r.confidence AS confidence,
	r.source AS source, r.session_id AS session_id, r.realm AS realm,
	r.execution_id AS execution_id, r.agent_id AS agent_id,
	r.created_at AS created_at,
	a.id AS from_id, b.id AS to_id`

func rowToRelationship(row map[string]any) domain.Relationship {
	rel := domain.Relationship{
		ID: asString(row["rel_id"]), From: asString(row["from_id"]), To: asString(row["to_id"]),
		Type: asString(row["type"]), Confidence: asFloat(row["confidence"]),
		Realm: domain.MemoryRealm(asString(row["realm"])),
		Provenance: domain.MemoryProvenance{
			Source:    domain.MemorySource(asString(row["source"])),
			SessionID: asString(row["session_id"]), ExecutionID: asString(row["execution_id"]),
			AgentID: asString(row["agent_id"]),
		},
	}
	rel.CreatedAt, _ = asTime(row["created_at"])
	return rel
}

// FindRelationship — exported library symbol.
func (d *Driver) FindRelationship(ctx context.Context, from, to, relType string) (domain.Relationship, bool, error) {
	rows, err := d.queryRows(ctx, `
		MATCH (a:Entity {id: $from})-[r:Relates {type: $type}]->(b:Entity {id: $to})
		RETURN `+relColumns+" LIMIT 1",
		map[string]any{"from": from, "to": to, "type": relType})
	if err != nil {
		return domain.Relationship{}, false, err
	}
	if len(rows) == 0 {
		return domain.Relationship{}, false, nil
	}
	return rowToRelationship(rows[0]), true, nil
}

// UpdateRelationshipConfidence persists a merge bump on one edge.
func (d *Driver) UpdateRelationshipConfidence(ctx context.Context, id string, confidence float64) error {
	return d.exec(ctx, "MATCH ()-[r:Relates {id: $id}]->() SET r.confidence = $confidence",
		map[string]any{"id": id, "confidence": confidence})
}

// CreateRelationship — exported library symbol.
func (d *Driver) CreateRelationship(ctx context.Context, rel *domain.Relationship) error {
	// The service layer (Connect) is the idempotency owner: it checks
	// (from, to, type) and bumps confidence. The driver only creates.
	return d.exec(ctx, `
		MATCH (a:Entity {id: $from}), (b:Entity {id: $to})
		CREATE (a)-[:Relates {
			id: $id, type: $type, confidence: $confidence, realm: $realm,
			source: $source, session_id: $session_id,
			execution_id: $execution_id, agent_id: $agent_id,
			created_at: $created_at
		}]->(b)`, map[string]any{
		"realm": string(domain.NormalizeRealm(rel.Realm)),
		"from":  rel.From, "to": rel.To, "id": rel.ID, "type": rel.Type,
		"confidence": rel.Confidence, "source": string(rel.Provenance.Source),
		"session_id": rel.Provenance.SessionID, "execution_id": rel.Provenance.ExecutionID,
		"agent_id": rel.Provenance.AgentID, "created_at": rel.CreatedAt,
	})
}

// Neighborhood — exported library symbol.
func (d *Driver) Neighborhood(ctx context.Context, entityID string, depth int, types []string, limit int, scopes []string) (domain.Subgraph, error) {
	set := domain.ResolveScopes(scopes) // another realm's edges are not there; a private far node is not there (R1)
	edgeClause, edgeArgs := set.RecordClause("r", "scopes")
	nodeClauseB, nodeArgsB := set.EntityClause("b", "scopes")
	nodeClauseA, nodeArgsA := set.EntityClause("a", "scopes_a")
	sub := domain.Subgraph{Nodes: []domain.Entity{}, Edges: []domain.Relationship{}}
	seenNodes := map[string]bool{entityID: true}
	seenEdges := map[string]bool{}
	frontier := []string{entityID}
	typeFilter := ""
	argsBase := map[string]any{}
	if len(types) > 0 {
		typeFilter = " AND r.type IN $types"
		argsBase["types"] = types
	}
	for _, m := range []map[string]any{edgeArgs, nodeArgsB, nodeArgsA} {
		for k, v := range m {
			argsBase[k] = v
		}
	}
	for hop := 0; hop < depth && len(frontier) > 0; hop++ {
		var next []string
		for _, node := range frontier {
			args := map[string]any{"id": node}
			for k, v := range argsBase {
				args[k] = v
			}
			// rel columns carry rel_id/from_id/to_id; the OTHER endpoint's
			// entity columns carry ent_* aliases (no key collisions).
			rows, err := d.queryRows(ctx, `
				MATCH (a:Entity {id: $id})-[r:Relates]->(b:Entity)
				WHERE 1 = 1`+typeFilter+edgeClause+nodeClauseB+`
				RETURN `+relColumns+", "+entityColsPrefixed("b"), args)
			if err != nil {
				return sub, err
			}
			rowsRev, err := d.queryRows(ctx, `
				MATCH (a:Entity)-[r:Relates]->(b:Entity {id: $id})
				WHERE 1 = 1`+typeFilter+edgeClause+nodeClauseA+`
				RETURN `+relColumns+", "+entityColsPrefixed("a"), args)
			if err != nil {
				return sub, err
			}
			for _, row := range append(rows, rowsRev...) {
				other := asString(row["from_id"])
				if other == node {
					other = asString(row["to_id"])
				}
				rel := rowToRelationship(row)
				if !seenEdges[rel.ID] {
					seenEdges[rel.ID] = true
					sub.Edges = append(sub.Edges, rel)
				}
				if seenNodes[other] {
					continue
				}
				seenNodes[other] = true
				sub.Nodes = append(sub.Nodes, rowToEntityPrefixed(row))
				next = append(next, other)
				if len(sub.Nodes) >= limit {
					return sub, nil
				}
			}
		}
		frontier = next
	}
	return sub, nil
}

func hashHex(s string, n int) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:n]
}

func appendUniqueStr(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// RetypeEntity sets an existing entity's precise type and root (B2).
func (d *Driver) RetypeEntity(ctx context.Context, id string, precise, root domain.EntityType) error {
	rows, err := d.queryRows(ctx, `MATCH (e:Entity {id: $id}) RETURN e.id AS id`, map[string]any{"id": id})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return domain.NewAlayaError(domain.ErrNotFound, "no entity %s", id)
	}
	return d.exec(ctx, `MATCH (e:Entity {id: $id}) SET e.ontology_type = $ot, e.type = $type`, map[string]any{"id": id, "ot": string(precise), "type": string(root)})
}
