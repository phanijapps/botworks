package alaya

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"zbot/zh/domain"
)

// Tool names (closed set; underscore namespaces, no dots).
const (
	ToolRemember     = "memory_remember"
	ToolRecall       = "memory_recall"
	ToolRevise       = "memory_revise"
	ToolHistory      = "memory_history"
	ToolConnect      = "knowledge_connect"
	ToolFindEntities = "knowledge_find_entities"
	ToolAbout        = "knowledge_about"
	ToolSchema       = "knowledge_schema"
)

// reservedFields are host-assigned; supplying any of them is
// invalid_input (contracts "Host-stamped trust boundary").
var reservedFields = []string{
	"id", "provenance", "status", "created_at", "updated_at",
	"mention_count", "last_confirmed_at", "embedding",
}

// ToolDef is one tool: name, machine-readable input schema, handler.
type ToolDef struct {
	Name   string
	Schema map[string]any
}

// toolDef builds one tool definition from a property set.
func toolDef(name, desc string, props map[string]any, required ...string) ToolDef {
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"description":          desc,
		"properties":           props,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return ToolDef{Name: name, Schema: schema}
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
func num(desc string) map[string]any {
	return map[string]any{"type": "number", "minimum": 0.0, "maximum": 1.0, "description": desc}
}
func intp(desc string) map[string]any {
	return map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": desc}
}
func arr(item map[string]any, desc string) map[string]any {
	return map[string]any{"type": "array", "items": item, "description": desc}
}
func kindEnum() map[string]any {
	return map[string]any{"type": "string", "enum": []string{"fact", "preference", "correction", "observation", "procedure"}}
}

// Tools returns the closed tool inventory with input schemas derived
// from the transfer objects.
func Tools() []ToolDef {
	observation := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"kind":       kindEnum(),
			"content":    str("the distilled statement"),
			"subject":    str("who/what this is about (default: user)"),
			"tags":       arr(str("tag"), "optional tags"),
			"confidence": num("suggested confidence, clamped to [0,1]"),
			"entities":   arr(str("entity name or id"), "entity references to link"),
		},
		"required": []string{"kind", "content"},
	}
	return []ToolDef{
		toolDef(ToolRemember, "Remember a bounded batch of observations about the user or their world; merges exact duplicates, never resurrects corrections.",
			map[string]any{"observations": arr(observation, "batch, all-or-nothing")},
			"observations"),
		toolDef(ToolRecall, "Ranked hybrid retrieval over memory records with lane attribution (keyword/vector/graph).",
			map[string]any{
				"query":              str("textual query"),
				"kinds":              arr(kindEnum(), "kind filter"),
				"tags":               arr(str("tag"), "tag filter"),
				"subject":            str("subject filter"),
				"entity_ids":         arr(str("id"), "entity filter"),
				"since":              str("RFC3339 lower bound"),
				"until":              str("RFC3339 upper bound"),
				"limit":              intp("page size (default 10, max 100)"),
				"include_superseded": map[string]any{"type": "boolean"},
			},
			"query"),
		toolDef(ToolRevise, "Replace one active record; the revision inherits its kind unless an explicit kind is given.",
			map[string]any{
				"supersedes": str("id of the active record to supersede"),
				"kind":       kindEnum(),
				"content":    str("replacement statement"),
				"tags":       arr(str("tag"), "tags"),
				"confidence": num("replacement confidence"),
			},
			"supersedes", "content"),
		toolDef(ToolHistory, "Chronological audit view of records (superseded visible by default); ids filter retrieves directly.",
			map[string]any{
				"subject":     str("subject filter"),
				"kinds":       arr(kindEnum(), "kind filter"),
				"tags":        arr(str("tag"), "tag filter"),
				"ids":         arr(str("id"), "direct-id retrieval"),
				"active_only": map[string]any{"type": "boolean", "description": "hide superseded records"},
				"limit":       intp("page size"),
				"cursor":      str("pagination cursor"),
			}),
		toolDef(ToolConnect, "Record one typed, directed relationship between two entities (names or ids); idempotent. Cite the memory records that state it in evidence_record_ids — a cited edge is stated (0.9); an uncited one stays your assertion (0.6).",
			map[string]any{
				"from":                str("entity name or id"),
				"to":                  str("entity name or id"),
				"type":                str("snake_case verb, e.g. works_on"),
				"confidence":          num("suggested confidence"),
				"evidence_record_ids": arr(str("a memory record id (mem_…) whose content states the relationship"), "the records that state it — a cited edge is stated (0.9); without one it is your assertion (0.6)"),
			},
			"from", "to", "type"),
		toolDef(ToolFindEntities, "Search entity names and aliases by prefix, by the coarse root, or by the precise ontology type (the type or any of its descendants).",
			map[string]any{
				"prefix":        str("prefix query over names and aliases"),
				"type":          str("coarse root filter (person, project, tool, organization, place, concept, other)"),
				"ontology_type": str("precise ontology type filter — matches the type and its descendants"),
				"limit":         intp("page size"),
			}),
		toolDef(ToolSchema, "Explain the ontology: the registry's types with definitions, aliases, parents, status, support (proposing sessions) and usage — read-only.",
			map[string]any{
				"kind":   map[string]any{"type": "string", "enum": []string{"entity", "relation"}},
				"status": map[string]any{"type": "string", "enum": []string{"proposed", "accepted", "retired"}},
				"limit":  intp("page size"),
				"cursor": str("pagination cursor"),
			}),
		toolDef(ToolAbout, "Dossier for one target (entity name/alias/id, else subject): aliases, referencing records, bounded graph neighborhood.",
			map[string]any{
				"target": str("entity name, alias, or id — else subject"),
				"depth":  map[string]any{"type": "integer", "minimum": 1, "maximum": 3, "description": "neighborhood depth (default 1)"},
				"types":  arr(str("verb"), "relationship type filter"),
				"limit":  intp("page size"),
			},
			"target"),
	}
}

// ToolNames returns the closed inventory.
func ToolNames() []string {
	defs := Tools()
	names := make([]string, 0, len(defs))
	for _, d := range defs {
		names = append(names, d.Name)
	}
	return names
}

// Dispatch executes one tool call. args is raw JSON input; host is the
// ONLY provenance source. Every invocation emits one observable event.
// The result is the tool's output transfer object as JSON.
func (s *System) Dispatch(ctx context.Context, tool string, args json.RawMessage, host domain.AlayaHostContext) (json.RawMessage, error) {
	s.mu.Lock()
	storeSnap := s.store
	s.mu.Unlock()
	if storeSnap == nil {
		return nil, closedErr
	}
	outcome := "success"
	var errCode string
	affected := []string{}
	defer func() {
		s.emit(ctx, tool, outcome, errCode, affected, host)
	}()

	fail := func(err error) (json.RawMessage, error) {
		outcome = "error"
		var ce *domain.AlayaError
		if errors.As(err, &ce) {
			errCode = string(ce.Code)
		}
		return nil, err
	}

	// The read-only schema tool FILTERS by status — a host-stamped field
	// everywhere else; the guard is for writes.
	if tool != ToolSchema {
		if err := rejectReserved(args); err != nil {
			return fail(err)
		}
	}

	switch tool {
	case ToolRemember:
		var in struct {
			Observations json.RawMessage `json:"observations"`
		}
		if err := domain.DecodeAlayaWrite(args, &in); err != nil {
			return fail(err)
		}
		obs, err := coerceObservations(in.Observations)
		if err != nil {
			return fail(err)
		}
		in2 := struct {
			Observations []domain.Observation `json:"observations"`
		}{Observations: obs}
		if err := rejectResourceKinds(in2.Observations); err != nil {
			return fail(err)
		}
		results, err := s.Remember(ctx, in2.Observations, host)
		if err != nil {
			return fail(err)
		}
		for _, r := range results {
			if r.Record != nil {
				affected = append(affected, r.Record.ID)
			}
		}
		return marshal(map[string]any{"results": results})

	case ToolRecall:
		var req domain.RecallRequest
		if err := domain.DecodeAlayaWrite(args, &req); err != nil {
			return fail(err)
		}
		req.Scopes = domain.ReadScopes(host) // never the agent's to choose (R1)
		page, err := s.Recall(ctx, req, host)
		if err != nil {
			return fail(err)
		}
		// Reserved resource-index kinds never surface to agents — the
		// index is daemon-internal (shards/engine/resourceindex).
		page.Items = dropResourceHits(page.Items)
		return marshal(page)

	case ToolRevise:
		var req domain.ReviseRequest
		if err := domain.DecodeAlayaWrite(args, &req); err != nil {
			return fail(err)
		}
		if req.Kind != nil && req.Kind.IsResourceKind() {
			return fail(domain.NewAlayaError(domain.ErrInvalidInput, "kind %q is reserved for the daemon resource index", *req.Kind))
		}
		rec, err := s.Revise(ctx, req, host)
		if err != nil {
			return fail(err)
		}
		affected = []string{rec.ID, req.Supersedes}
		return marshal(rec)

	case ToolHistory:
		var req domain.HistoryRequest
		if err := domain.DecodeAlayaWrite(args, &req); err != nil {
			return fail(err)
		}
		page, err := s.History(ctx, req)
		if err != nil {
			return fail(err)
		}
		// Resource-index records are invisible to agents here too.
		page.Items = dropResourceRecords(page.Items)
		return marshal(page)

	case ToolConnect:
		var req domain.ConnectRequest
		if err := domain.DecodeAlayaWrite(args, &req); err != nil {
			return fail(err)
		}
		res, err := s.ConnectReporting(ctx, req, host) // the relationship plus the endpoints it created (distill-relations D-R2)
		if err != nil {
			return fail(err) // nothing committed: the event carries no ids
		}
		affected = res.CommittedIDs // the edge AND the endpoints this call created (G2 P1-5)
		return marshal(res)

	case ToolFindEntities:
		var req domain.EntitySearchRequest
		if err := domain.DecodeAlayaWrite(args, &req); err != nil {
			return fail(err)
		}
		req.Scopes = domain.ReadScopes(host) // never the agent's to choose (R1)
		page, err := s.FindEntities(ctx, req)
		if err != nil {
			return fail(err)
		}
		return marshal(page)

	case ToolSchema:
		var req domain.OntologyListRequest
		if err := domain.DecodeAlayaWrite(args, &req); err != nil {
			return fail(err)
		}
		page, err := s.Schema(ctx, req)
		if err != nil {
			return fail(err)
		}
		return marshal(page)

	case ToolAbout:
		var req domain.ExploreRequest
		if err := domain.DecodeAlayaWrite(args, &req); err != nil {
			return fail(err)
		}
		req.Scopes = domain.ReadScopes(host) // never the agent's to choose (R1)
		dossier, err := s.About(ctx, req)
		if err != nil {
			return fail(err)
		}
		if dossier.Entity != nil {
			affected = []string{dossier.Entity.ID}
		}
		return marshal(dossier)
	}
	return fail(domain.NewAlayaError(domain.ErrInvalidInput, "unknown tool %q", tool))
}

// rejectReserved walks the raw args (two levels deep: object and array
// items) rejecting host-reserved field names.
func rejectReserved(args json.RawMessage) error {
	if len(args) == 0 {
		return nil
	}
	var top any
	if err := json.Unmarshal(args, &top); err != nil {
		return domain.NewAlayaError(domain.ErrInvalidInput, "malformed arguments: %v", err)
	}
	check := func(m map[string]any) error {
		for _, f := range reservedFields {
			if _, ok := m[f]; ok {
				return domain.NewAlayaError(domain.ErrInvalidInput, "reserved field %q is host-assigned", f)
			}
		}
		return nil
	}
	switch v := top.(type) {
	case map[string]any:
		if err := check(v); err != nil {
			return err
		}
		for _, child := range v {
			if cm, ok := child.(map[string]any); ok {
				if err := check(cm); err != nil {
					return err
				}
			}
			if arr, ok := child.([]any); ok {
				for _, item := range arr {
					if im, ok := item.(map[string]any); ok {
						if err := check(im); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	return nil
}

func marshal(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "marshal: %v", err)
	}
	return b, nil
}

// ensure System satisfies both seams at compile time.
var (
	_ domain.MemoryStore    = (*System)(nil)
	_ domain.KnowledgeGraph = (*System)(nil)
)

// rejectResourceKinds blocks agent writes that claim a reserved
// resource-index kind (the index is daemon-internal; agents cannot
// forge records into it).
func rejectResourceKinds(obs []domain.Observation) error {
	for _, o := range obs {
		if o.Kind.IsResourceKind() {
			return domain.NewAlayaError(domain.ErrInvalidInput, "kind %q is reserved for the daemon resource index", o.Kind)
		}
	}
	return nil
}

// dropResourceHits filters reserved resource-index kinds out of a
// recall page (agent-facing surface; the daemon's indexer reads the
// System API directly).
func dropResourceHits(items []domain.RecallHit) []domain.RecallHit {
	out := items[:0]
	for _, h := range items {
		if !h.Record.Kind.IsResourceKind() {
			out = append(out, h)
		}
	}
	return out
}

// dropResourceRecords filters reserved resource-index kinds out of a
// history page (agent-facing surface).
func dropResourceRecords(items []domain.MemoryRecord) []domain.MemoryRecord {
	out := items[:0]
	for _, r := range items {
		if !r.Kind.IsResourceKind() {
			out = append(out, r)
		}
	}
	return out
}

// coerceObservations repairs the model-side shape failures the live
// runs kept hitting: providers sending `observations` as a plain
// string ("a | b") or as a JSON-encoded string containing the array
// (`"[{...}]"`). Both decode into the typed slice; empty yields a
// typed invalid_input. The schema stays the authority — this is the
// tolerance layer, mirroring how extractJSON handles fenced output.
func coerceObservations(raw json.RawMessage) ([]domain.Observation, error) {
	var typed []domain.Observation
	if err := json.Unmarshal(raw, &typed); err == nil {
		return typed, nil
	}
	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil {
		trimmed := strings.TrimSpace(asString)
		if trimmed == "" {
			return nil, domain.NewAlayaError(domain.ErrInvalidInput, "observations: empty batch")
		}
		// JSON-encoded array inside the string.
		if strings.HasPrefix(trimmed, "[") {
			if err := json.Unmarshal([]byte(trimmed), &typed); err == nil {
				return typed, nil
			}
		}
		// Pipe/newline-separated statements: one observation per entry.
		parts := strings.FieldsFunc(trimmed, func(r rune) bool { return r == '|' || r == '\n' })
		out := make([]domain.Observation, 0, len(parts))
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				out = append(out, domain.Observation{Kind: domain.MemoryKindObservation, Content: p})
			}
		}
		if len(out) > 0 {
			return out, nil
		}
		return nil, errUnrecognizedObservations
	}
	return nil, errUnrecognizedObservations
}

// errUnrecognizedObservations is the typed guidance when the batch
// shape cannot be repaired.
var errUnrecognizedObservations = domain.NewAlayaError(domain.ErrInvalidInput, `observations: unrecognized shape — pass {"observations":[{"kind":"fact","content":"…"}]} — an array of {kind, content} objects under observations`)
