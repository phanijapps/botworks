package distiller

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

// The extraction contract's parsing and bounds (knowledge-ontology
// D-O5): four arrays — observations, entities, relationships and
// proposed_types — validated here for shape and count; the ontology
// validates the types (alaya), never this file.

// extraction is the model's JSON.
type extraction struct {
	Observations []domain.Observation `json:"observations"`
	Entities     []struct {
		Name    string   `json:"name"`
		Type    string   `json:"type"`
		Aliases []string `json:"aliases"`
	} `json:"entities"`
	Relationships []struct {
		From string `json:"from"`
		To   string `json:"to"`
		Type string `json:"type"`
		// EvidenceObservations are ORIGINAL zero-based slots into the
		// model's observations array; Basis is stated | implied | inferred
		// (distill-relations D-R4).
		// EvidenceObservations decodes leniently: a null or non-integer entry
		// is UNUSABLE (-1), never 0 — `[null]` must not become "slot 0" (G2 P1-4)
		EvidenceObservations []json.RawMessage `json:"evidence_observations"`
		Basis                string            `json:"basis"`
	} `json:"relationships"`
	// slotMap is the parser's record: original slot → the compacted index
	// in Observations, or -1 for a capped or invalid entry (unusable).
	slotMap []int
	// ProposedTypes is the fourth array (an omitted array reads as empty).
	ProposedTypes []alaya.ProposedType `json:"proposed_types"`
}

// toExtraction maps the JSON onto alaya's DistillationExtraction: entity
// types are the NAMES the model used (alaya resolves them against the
// registry — never a collapse here); relationships keep their names.
func (x *extraction) toExtraction(sess Session) alaya.DistillationExtraction {
	out := alaya.DistillationExtraction{Observations: x.Observations, ProposedTypes: x.ProposedTypes}
	for _, e := range x.Entities {
		out.Entities = append(out.Entities, alaya.DistillationEntity{Name: e.Name, Type: e.Type, Aliases: e.Aliases})
	}
	for _, r := range x.Relationships {
		rel := alaya.DistillationRelationship{From: r.From, To: r.To, Type: r.Type, Basis: strings.ToLower(strings.TrimSpace(r.Basis))}
		for _, raw := range r.EvidenceObservations { // remap ORIGINAL slots to the compacted ones; unusable → -1
			var slot *int // a pointer: JSON null decodes to nil, never to 0 (G2b P1-1)
			if err := json.Unmarshal(raw, &slot); err != nil || slot == nil || *slot < 0 || *slot >= len(x.slotMap) {
				rel.EvidenceSlots = append(rel.EvidenceSlots, -1)
				continue
			}
			rel.EvidenceSlots = append(rel.EvidenceSlots, x.slotMap[*slot])
		}
		out.Relationships = append(out.Relationships, rel)
	}
	return out
}

// extract runs one completion and bounds the output. A malformed object
// fails the attempt; dropping more than half the observations means the
// extraction is garbage.
func (d *Distiller) extract(ctx context.Context, settings Settings, prompt, input string) (*extraction, error) {
	raw, err := d.llm.Complete(ctx, settings.Provider, settings.Model, prompt, input)
	if err != nil {
		return nil, fmt.Errorf("llm: %w", err)
	}
	jsonStr := strings.TrimSpace(raw)
	if idx := strings.Index(jsonStr, "{"); idx > 0 {
		jsonStr = jsonStr[idx:]
	}
	if idx := strings.LastIndex(jsonStr, "}"); idx >= 0 {
		jsonStr = jsonStr[:idx+1]
	}
	var out extraction
	if err := json.Unmarshal([]byte(jsonStr), &out); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	// Observations are capped and compacted, but the ORIGINAL slots survive
	// in slotMap (distill-relations G1 #1): a relationship citing slot 2
	// still names the model's third observation after an invalid first one
	// is dropped; capped and invalid slots read as unusable (-1).
	obs := out.Observations
	out.Observations = nil
	out.slotMap = make([]int, len(obs))
	dropped := 0
	for i, o := range obs {
		if i >= 20 || !o.Kind.Valid() || strings.TrimSpace(o.Content) == "" {
			out.slotMap[i] = -1
			if i < 20 {
				dropped++
			}
			continue
		}
		if len(o.Tags) > 8 {
			o.Tags = o.Tags[:8]
		}
		out.slotMap[i] = len(out.Observations)
		out.Observations = append(out.Observations, o)
	}
	if len(obs) > 0 && dropped*2 > len(obs) {
		return nil, fmt.Errorf("extraction invalid: %d/%d observations failed schema validation", dropped, len(obs))
	}
	if len(out.Entities) > 20 {
		out.Entities = out.Entities[:20]
	}
	if len(out.Relationships) > 20 {
		out.Relationships = out.Relationships[:20]
	}
	// ProposedTypes is NOT sliced: the service evaluates at most
	// MaxProposalsPerSession and reports every excess one by name (G2b —
	// a silent slice here hid the fourth from the operator)
	return &out, nil
}

// renderTranscript renders the newest N messages as role: content lines.
func renderTranscript(msgs []SessionMessage, newest int) string {
	if len(msgs) > newest {
		msgs = msgs[len(msgs)-newest:]
	}
	var b strings.Builder
	for _, m := range msgs {
		fmt.Fprintf(&b, "%s: %s\n", strings.ToUpper(m.Role), m.Content)
	}
	if b.Len() == 0 {
		b.WriteString("(empty session)")
	}
	return b.String()
}
