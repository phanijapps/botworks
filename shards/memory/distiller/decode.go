package distiller

// The lenient decode (distill-relations A1): the distiller's JSON read
// field by field whatever shape the model used, so one odd item never
// costs the batch. decodeExtraction is the entry; the rest read one kind
// of item.

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

// decodeExtraction reads the model's reply. Observations are capped and
// compacted, but the ORIGINAL slots survive in slotMap (distill-relations
// G1 #1): a relationship citing slot 2 still names the model's third
// observation after an invalid first one is dropped; capped and invalid
// slots read as unusable (-1).
func decodeExtraction(raw string) (*extraction, error) {
	jsonStr := strings.TrimSpace(raw)
	if idx := strings.Index(jsonStr, "{"); idx > 0 {
		jsonStr = jsonStr[idx:]
	}
	if idx := strings.LastIndex(jsonStr, "}"); idx >= 0 {
		jsonStr = jsonStr[:idx+1]
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(jsonStr), &top); err != nil {
		return nil, &ParseError{Path: "$", Msg: err.Error()}
	}
	x := &extraction{}
	// 1. observations — the only array whose malformation is fatal.
	obs, err := arrayField(top, "observations")
	if err != nil {
		return nil, &ParseError{Path: "observations", Msg: err.Error()}
	}
	x.slotMap = make([]int, len(obs))
	dropped := 0
	for i, item := range obs {
		o, note, ok := decodeObservation(item)
		if note != "" {
			x.note("observation %d: %s", i, note)
		}
		switch {
		case !ok:
			x.slotMap[i] = -1
			dropped++
		case i >= maxObservations:
			x.slotMap[i] = -1 // capped: not dropped from the count — the model simply said more
		case strings.TrimSpace(o.Content) == "":
			x.note("observation %d: content is empty; dropped", i)
			x.slotMap[i] = -1
			dropped++
		default:
			if len(o.Tags) > maxTags {
				o.Tags = o.Tags[:maxTags]
			}
			x.slotMap[i] = len(x.Observations)
			x.Observations = append(x.Observations, o)
		}
	}
	if len(obs) > 0 && dropped*2 > len(obs) {
		return nil, fmt.Errorf("extraction invalid: %d/%d observations failed schema validation", dropped, len(obs))
	}
	if n := len(obs) - maxObservations; n > 0 {
		x.note("%d observations over the cap of %d: the rest are not read", n, maxObservations)
	}
	// 2. entities — one bad item drops that item.
	ents, err := arrayField(top, "entities")
	if err != nil {
		x.note("entities: %v; none read", err)
	}
	for i, item := range ents {
		e, note, ok := decodeEntity(item)
		if note != "" {
			x.note("entity %d: %s", i, note)
		}
		if ok {
			x.Entities = append(x.Entities, e)
		}
	}
	if n := len(x.Entities) - maxEntities; n > 0 {
		x.note("%d entities over the cap of %d: the rest are not read", n, maxEntities)
		x.Entities = x.Entities[:maxEntities]
	}
	// 3. relationships.
	rels, err := arrayField(top, "relationships")
	if err != nil {
		x.note("relationships: %v; none read", err)
	}
	for i, item := range rels {
		r, note, ok := decodeRelationship(item)
		if note != "" {
			x.note("relationship %d: %s", i, note)
		}
		if ok {
			x.Relationships = append(x.Relationships, r)
		}
	}
	if n := len(x.Relationships) - maxRelationships; n > 0 {
		x.note("%d relationships over the cap of %d: the rest are not read", n, maxRelationships)
		x.Relationships = x.Relationships[:maxRelationships]
	}
	// 4. proposed_types — NOT sliced: the service evaluates at most
	// MaxProposalsPerSession and reports every excess one by name (G2b).
	props, err := arrayField(top, "proposed_types")
	if err != nil {
		x.note("proposed_types: %v; none read", err)
	}
	for i, item := range props {
		var p alaya.ProposedType
		if err := json.Unmarshal(item, &p); err != nil {
			x.note("proposed_types %d: not a proposal (%v); dropped", i, err)
			continue
		}
		x.ProposedTypes = append(x.ProposedTypes, p)
	}
	return x, nil
}

// arrayField reads one top-level array leniently: a missing or null field
// is empty; a single object reads as one item; an object keyed by
// numerals reads in key order (models sometimes number their items);
// anything else is an error naming the shape found.
func arrayField(top map[string]json.RawMessage, name string) ([]json.RawMessage, error) {
	raw, ok := top[name]
	if !ok || isNull(raw) {
		return nil, nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err == nil {
		return arr, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		if looksLikeItem(obj) {
			return []json.RawMessage{raw}, nil
		}
		keys := make([]int, 0, len(obj))
		byKey := map[int]json.RawMessage{}
		for k, v := range obj {
			n, err := strconv.Atoi(k)
			if err != nil {
				return nil, fmt.Errorf("is an object, not an array")
			}
			keys = append(keys, n)
			byKey[n] = v
		}
		sort.Ints(keys)
		out := make([]json.RawMessage, 0, len(keys))
		for _, k := range keys {
			out = append(out, byKey[k])
		}
		return out, nil
	}
	return nil, fmt.Errorf("is %s, not an array", rawTypeName(raw))
}

// looksLikeItem reports whether an object carries the keys of an item of
// any of the four arrays.
func looksLikeItem(obj map[string]json.RawMessage) bool {
	for _, k := range []string{"kind", "name", "from", "type", "parent", "definition"} {
		if _, ok := obj[k]; ok {
			return true
		}
	}
	return false
}

// decodeObservation reads one observation; ok is false when the item must
// be dropped (not an object, an unknown kind, no content to be had).
func decodeObservation(item json.RawMessage) (domain.Observation, string, bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(item, &fields); err != nil {
		return domain.Observation{}, "is not an object; dropped", false
	}
	kind, _ := stringField(fields, "kind")
	if k := domain.MemoryKind(kind); !k.Valid() {
		return domain.Observation{}, fmt.Sprintf("kind %q is not one of the five; dropped", kind), false
	}
	content, note, ok := coerceText(fields["content"])
	if !ok {
		return domain.Observation{}, "content " + note + "; dropped", false
	}
	note = prefixNote("content ", note)
	o := domain.Observation{Kind: domain.MemoryKind(kind), Content: content}
	if s, isStr := stringField(fields, "subject"); isStr {
		o.Subject = s
	} else if shape, present := nonStringShape(fields, "subject"); present {
		note = joinNote(note, "subject is "+shape+"; the default applies")
	}
	var n string
	if o.Tags, n = coerceStringList(fields["tags"]); n != "" {
		note = joinNote(note, "tags "+n)
	}
	if o.Confidence, n = coerceFloat(fields["confidence"]); n != "" {
		note = joinNote(note, "confidence "+n)
	}
	if o.Entities, n = coerceRefs(fields["entities"]); n != "" {
		note = joinNote(note, "entities "+n)
	}
	if raw := fields["message"]; !isNull(raw) { // A6: the cited transcript line
		var f float64
		if json.Unmarshal(raw, &f) == nil && f >= 1 && f == math.Floor(f) {
			o.Message = int(f)
		} else {
			note = joinNote(note, "message is not a positive integer; ignored")
		}
	}
	if raw := fields["valid_from"]; !isNull(raw) { // X3: when it became true
		var v string
		if json.Unmarshal(raw, &v) == nil {
			o.ValidFrom = strings.TrimSpace(v)
		}
	}
	return o, note, true
}

// decodeEntity reads one entity; the name must be a string; a missing
// type stays empty (alaya resolves it), a present non-string one drops
// the item — the service would have to guess.
func decodeEntity(item json.RawMessage) (extractionEntity, string, bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(item, &fields); err != nil {
		return extractionEntity{}, "is not an object; dropped", false
	}
	name, ok := stringField(fields, "name")
	if !ok || strings.TrimSpace(name) == "" {
		return extractionEntity{}, "has no name; dropped", false
	}
	e := extractionEntity{Name: name}
	if t, isStr := stringField(fields, "type"); isStr {
		e.Type = t
	} else if shape, present := nonStringShape(fields, "type"); present {
		return extractionEntity{}, "type is " + shape + "; dropped", false
	}
	aliases, n := coerceStringList(fields["aliases"])
	e.Aliases = aliases
	return e, prefixNote("aliases ", n), true
}

// decodeRelationship reads one relationship; from, to and type must be
// strings; evidence slots are read leniently (a non-integer entry is
// unusable, -1); basis is lowercased, a non-string basis stays empty
// (the service refuses it and reports).
func decodeRelationship(item json.RawMessage) (extractionRelationship, string, bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(item, &fields); err != nil {
		return extractionRelationship{}, "is not an object; dropped", false
	}
	r := extractionRelationship{}
	for _, f := range []struct {
		key string
		dst *string
	}{{"from", &r.From}, {"to", &r.To}, {"type", &r.Type}} {
		v, ok := stringField(fields, f.key)
		if !ok || strings.TrimSpace(v) == "" {
			return extractionRelationship{}, f.key + " is missing or not a string; dropped", false
		}
		*f.dst = v
	}
	slots, note := coerceSlots(fields["evidence_observations"])
	r.EvidenceObservations = slots
	note = prefixNote("evidence_observations ", note)
	if b, isStr := stringField(fields, "basis"); isStr {
		r.Basis = strings.ToLower(strings.TrimSpace(b))
	} else if _, present := nonStringShape(fields, "basis"); present {
		note = joinNote(note, "basis is not a string; left empty")
	}
	return r, note, true
}

// --- field readers ---------------------------------------------------------

func isNull(raw json.RawMessage) bool { return len(raw) == 0 || string(raw) == "null" }

// stringField reads a string field; ok is false for missing, null and
// non-string.
func stringField(fields map[string]json.RawMessage, key string) (string, bool) {
	raw, ok := fields[key]
	if !ok || isNull(raw) {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

// nonStringShape names a field that is present but not a string: its
// shape ("a number") and whether it is there at all.
func nonStringShape(fields map[string]json.RawMessage, key string) (string, bool) {
	raw, ok := fields[key]
	if !ok || isNull(raw) {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return "", false
	}
	return rawTypeName(raw), true
}

// rawTypeName names a JSON value's shape in words.
func rawTypeName(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "unreadable"
	}
	switch v.(type) {
	case string:
		return "a string"
	case float64:
		return "a number"
	case bool:
		return "a boolean"
	case nil:
		return "null"
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	}
	return "unreadable"
}
