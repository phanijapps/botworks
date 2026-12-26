package distiller

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

// The extraction contract's parsing and bounds (knowledge-ontology
// D-O5): four arrays — observations, entities, relationships and
// proposed_types — validated here for shape and count; the ontology
// validates the types (alaya), never this file.
//
// Decoding is LENIENT, item by item: a malformed item drops that item
// and is reported in a note; the batch is never lost to one field. The
// live failure this answers: a flash model emitting `content` as an
// object in one of twenty observations dead-lettered every long session
// (about half of all sessions). The ONE whole-document failure left is a reply
// that is not the JSON object at all — the corrective retry answers it.

// The caps the parser enforces; the output contract states them.
const (
	maxObservations  = 20
	maxEntities      = 20
	maxRelationships = 20
	maxTags          = 8
)

// contentKeys are the keys an object-valued `content` may hide its text
// under; the longest string among them wins.
var contentKeys = []string{"text", "content", "summary", "value", "body", "statement", "note", "description"}

// ParseError is the whole-document failure: the reply is not a JSON
// object with the expected arrays.
type ParseError struct {
	Path string
	Msg  string
}

func (e *ParseError) Error() string { return e.Path + ": " + e.Msg }

// extraction is the model's JSON, decoded.
type extraction struct {
	Observations  []domain.Observation
	Entities      []extractionEntity
	Relationships []extractionRelationship
	ProposedTypes []alaya.ProposedType
	// slotMap is the parser's record: original slot → the compacted index
	// in Observations, or -1 for a capped or invalid entry (unusable).
	slotMap []int
	// notes report every coercion and drop, in the model's own terms
	// ("observation 17: content was an object; took \"text\"").
	notes []string
}

type extractionEntity struct {
	Name    string
	Type    string
	Aliases []string
}

type extractionRelationship struct {
	From string
	To   string
	Type string
	// EvidenceObservations are ORIGINAL zero-based slots into the model's
	// observations array; Basis is stated | implied | inferred
	// (distill-relations D-R4). An unusable entry is -1, never 0 —
	// `[null]` must not become "slot 0" (G2 P1-4).
	EvidenceObservations []int
	Basis                string
}

func (x *extraction) note(format string, args ...any) {
	x.notes = append(x.notes, fmt.Sprintf(format, args...))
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
		rel := alaya.DistillationRelationship{From: r.From, To: r.To, Type: r.Type, Basis: r.Basis}
		for _, slot := range r.EvidenceObservations { // remap ORIGINAL slots to the compacted ones; unusable → -1
			if slot < 0 || slot >= len(x.slotMap) {
				rel.EvidenceSlots = append(rel.EvidenceSlots, -1)
				continue
			}
			rel.EvidenceSlots = append(rel.EvidenceSlots, x.slotMap[slot])
		}
		out.Relationships = append(out.Relationships, rel)
	}
	return out
}

// jsonCaller is the optional capability of an LLMCaller that can ask the
// provider for a JSON-mode reply (A2); a caller without it is used as is.
type jsonCaller interface {
	CompleteJSON(ctx context.Context, provider, model, system, user string) (string, error)
}

// extract runs one completion and bounds the output. A reply that is not
// the JSON object fails the attempt; dropping more than half the
// observations means the extraction is garbage.
func (d *Distiller) extract(ctx context.Context, settings Settings, prompt, input string) (*extraction, error) {
	var raw string
	var err error
	if jc, ok := d.llm.(jsonCaller); ok {
		raw, err = jc.CompleteJSON(ctx, settings.Provider, settings.Model, prompt, input)
	} else {
		raw, err = d.llm.Complete(ctx, settings.Provider, settings.Model, prompt, input)
	}
	if err != nil {
		return nil, fmt.Errorf("llm: %w", err)
	}
	x, err := decodeExtraction(raw)
	if err != nil {
		var pe *ParseError
		if errors.As(err, &pe) {
			return nil, fmt.Errorf("parse: %w", err)
		}
		return nil, err
	}
	return x, nil
}

// renderTranscript renders the newest N messages as `[seq] ROLE: content`
// lines, so an observation can cite the message it restates (A6).
func renderTranscript(msgs []SessionMessage, newest int) string {
	if len(msgs) > newest {
		msgs = msgs[len(msgs)-newest:]
	}
	var b strings.Builder
	for _, m := range msgs {
		if m.Seq > 0 {
			fmt.Fprintf(&b, "[%d] %s: %s\n", m.Seq, strings.ToUpper(m.Role), m.Content)
		} else {
			fmt.Fprintf(&b, "%s: %s\n", strings.ToUpper(m.Role), m.Content)
		}
	}
	if b.Len() == 0 {
		b.WriteString("(empty session)")
	}
	return b.String()
}
