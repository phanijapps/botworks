package distiller

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"zbot/zh/domain"
)

// A1 — the lenient decode. One malformed item drops that item and is
// reported; the batch is never lost to one field. The live failure this
// answers: `observations[14].content` as an object dead-lettered the
// session on every attempt.

func mustDecode(t *testing.T, raw string) *extraction {
	t.Helper()
	x, err := decodeExtraction(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return x
}

func TestDecodeCoercions(t *testing.T) {
	x := mustDecode(t, `{
	  "observations": [
	    {"kind": "fact", "content": {"text": "Uses pnpm", "note": "x"}, "tags": "user.tooling", "confidence": "0.9", "entities": [{"name": "pnpm"}, "Ollama"]},
	    {"kind": "preference", "content": ["Prefers concise answers", "with examples"], "subject": 7},
	    {"kind": "observation", "content": 42},
	    {"kind": "fact", "content": {"nested": {"deep": "no text here"}}},
	    "not an object",
	    {"kind": "wish", "content": "not a kind"}
	  ],
	  "entities": [
	    {"name": "pnpm", "type": "tool", "aliases": "npm alternative"},
	    {"name": "Ollama", "type": 5},
	    {"name": "", "type": "tool"}
	  ],
	  "relationships": [
	    {"from": "user", "to": "pnpm", "type": "uses", "evidence_observations": "0", "basis": "STATED"},
	    {"from": "user", "to": "Ollama", "type": 9},
	    {"from": "user", "to": "pnpm", "type": "uses", "evidence_observations": [0, null, "1"], "basis": true}
	  ],
	  "proposed_types": [{"kind": "entity", "name": "editor", "definition": "An editor.", "parent": "tool"}, "garbage"]
	}`)
	// Observations: 0 (object content), 1 (array content), 2 (number) kept; 3, 4, 5 dropped → slotMap.
	if len(x.Observations) != 3 {
		t.Fatalf("want 3 observations, got %d: %+v", len(x.Observations), x.Observations)
	}
	if got := x.Observations[0].Content; got != "Uses pnpm" {
		t.Errorf("object content: want the longest string under the content keys, got %q", got)
	}
	if len(x.Observations[0].Tags) != 1 || x.Observations[0].Tags[0] != "user.tooling" {
		t.Errorf("tags string → one entry, got %v", x.Observations[0].Tags)
	}
	if x.Observations[0].Confidence == nil || *x.Observations[0].Confidence != 0.9 {
		t.Errorf("confidence string → 0.9, got %v", x.Observations[0].Confidence)
	}
	if len(x.Observations[0].Entities) != 2 || x.Observations[0].Entities[0] != "pnpm" || x.Observations[0].Entities[1] != "Ollama" {
		t.Errorf("entities: objects by name, strings as is; got %v", x.Observations[0].Entities)
	}
	if got := x.Observations[1].Content; got != "Prefers concise answers\nwith examples" {
		t.Errorf("array content joined with a newline, got %q", got)
	}
	if got := x.Observations[2].Content; got != "42" {
		t.Errorf("number content formatted, got %q", got)
	}
	want := []int{0, 1, 2, -1, -1, -1}
	for i, s := range x.slotMap {
		if s != want[i] {
			t.Fatalf("slotMap: want %v, got %v", want, x.slotMap)
		}
	}
	// Entities: the numeric type drops the item; the empty name drops it.
	if len(x.Entities) != 1 || x.Entities[0].Name != "pnpm" || len(x.Entities[0].Aliases) != 1 {
		t.Fatalf("entities: want pnpm alone with one alias, got %+v", x.Entities)
	}
	// Relationships: the string slot parses; the numeric type drops; the bad basis stays empty.
	if len(x.Relationships) != 2 {
		t.Fatalf("want 2 relationships, got %+v", x.Relationships)
	}
	if r := x.Relationships[0]; len(r.EvidenceObservations) != 1 || r.EvidenceObservations[0] != 0 || r.Basis != "stated" {
		t.Errorf("relationship 0: slot 0, basis stated; got %+v", r)
	}
	if r := x.Relationships[1]; len(r.EvidenceObservations) != 3 || r.EvidenceObservations[0] != 0 || r.EvidenceObservations[1] != -1 || r.EvidenceObservations[2] != -1 || r.Basis != "" {
		t.Errorf("relationship 1: [0, -1, -1] — null and a string ELEMENT stay unusable, never 0 — and an empty basis; got %+v", r)
	}
	// Proposed types: the garbage item drops.
	if len(x.ProposedTypes) != 1 || x.ProposedTypes[0].Name != "editor" {
		t.Fatalf("proposed_types: want editor alone, got %+v", x.ProposedTypes)
	}
	// Every coercion and drop is a note in the model's own terms.
	joined := strings.Join(x.notes, "\n")
	for _, want := range []string{
		`observation 0: content was an object; took "text"; tags was a string; read as one entry; confidence was a string; parsed; entities had 1 object entry read by name`,
		`observation 1: content was an array; joined 2 part(s); subject is a number; the default applies`,
		`observation 2: content was a number; formatted`,
		`observation 3: content was an object with no text; dropped`,
		`observation 4: is not an object; dropped`,
		`observation 5: kind "wish" is not one of the five; dropped`,
		`entity 0: aliases was a string; read as one entry`,
		`entity 1: type is a number; dropped`,
		`entity 2: has no name; dropped`,
		`relationship 0: evidence_observations was a string; parsed`,
		`relationship 1: type is missing or not a string; dropped`,
		`relationship 2: evidence_observations had 2 unusable entries; basis is not a string; left empty`,
		`proposed_types 1: not a proposal`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("notes missing %q:\n%s", want, joined)
		}
	}
}

// The live failure's shape: an object-valued content in one of twenty
// observations, cited by a relationship whose slot must still remap.
func TestLiveFailureShapeIsRead(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"observations": [`)
	for i := 0; i < 20; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		if i == 14 {
			b.WriteString(`{"kind": "fact", "content": {"summary": "FLUX 3 Image Klein only", "detail": "dropped FLUX.1-dev"}}`)
			continue
		}
		b.WriteString(`{"kind": "fact", "content": "statement ` + string(rune('a'+i)) + `"}`)
	}
	b.WriteString(`], "entities": [{"name": "pixelforge", "type": "project"}, {"name": "FLUX 3 Image Klein", "type": "tool"}],
	  "relationships": [{"from": "pixelforge", "to": "FLUX 3 Image Klein", "type": "uses", "evidence_observations": [14], "basis": "stated"}],
	  "proposed_types": []}`)
	x := mustDecode(t, b.String())
	if len(x.Observations) != 20 || x.slotMap[14] != 14 {
		t.Fatalf("all twenty read, slot 14 intact: %d observations, slotMap[14]=%d", len(x.Observations), x.slotMap[14])
	}
	if got := x.Observations[14].Content; got != "FLUX 3 Image Klein only" {
		t.Errorf("slot 14 content: want the summary text, got %q", got)
	}
	rel := x.toExtraction(Session{}).Relationships[0]
	if len(rel.EvidenceSlots) != 1 || rel.EvidenceSlots[0] != 14 {
		t.Fatalf("the citation still names the model's 15th observation: %+v", rel.EvidenceSlots)
	}
}

func TestDecodeShapes(t *testing.T) {
	t.Run("a single object reads as one item", func(t *testing.T) {
		x := mustDecode(t, `{"observations": {"kind": "fact", "content": "one"}}`)
		if len(x.Observations) != 1 {
			t.Fatalf("got %d", len(x.Observations))
		}
	})
	t.Run("an object keyed by numerals reads in key order", func(t *testing.T) {
		x := mustDecode(t, `{"observations": {"1": {"kind": "fact", "content": "second"}, "0": {"kind": "fact", "content": "first"}}}`)
		if len(x.Observations) != 2 || x.Observations[0].Content != "first" || x.Observations[1].Content != "second" {
			t.Fatalf("got %+v", x.Observations)
		}
	})
	t.Run("a string where observations belong is the whole-document failure", func(t *testing.T) {
		_, err := decodeExtraction(`{"observations": "none"}`)
		var pe *ParseError
		if !errors.As(err, &pe) || pe.Path != "observations" || !strings.Contains(pe.Msg, "a string") {
			t.Fatalf("want a ParseError at observations naming the shape, got %v", err)
		}
	})
	t.Run("prose around the object is trimmed", func(t *testing.T) {
		x := mustDecode(t, "Here you go:\n{\"observations\": [{\"kind\": \"fact\", \"content\": \"ok\"}]}\nHope that helps.")
		if len(x.Observations) != 1 {
			t.Fatalf("got %d", len(x.Observations))
		}
	})
	t.Run("the garbage guard holds", func(t *testing.T) {
		_, err := decodeExtraction(`{"observations": [{"kind": "fact", "content": "ok"}, {"kind": "nope", "content": "x"}, "content"]}`)
		if err == nil || !strings.Contains(err.Error(), "extraction invalid: 2/3") {
			t.Fatalf("want the garbage guard, got %v", err)
		}
	})
	t.Run("a bad entities array is reported, not fatal", func(t *testing.T) {
		x := mustDecode(t, `{"observations": [{"kind": "fact", "content": "ok"}], "entities": 3}`)
		if len(x.Entities) != 0 || !strings.Contains(strings.Join(x.notes, "\n"), "entities: is a number, not an array; none read") {
			t.Fatalf("got %+v / %v", x.Entities, x.notes)
		}
	})
	t.Run("the caps hold and are reported", func(t *testing.T) {
		var b strings.Builder
		b.WriteString(`{"observations": [`)
		for i := 0; i < 25; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"kind": "fact", "content": "s"}`)
		}
		b.WriteString(`]}`)
		x := mustDecode(t, b.String())
		if len(x.Observations) != 20 || !strings.Contains(strings.Join(x.notes, "\n"), "5 observations over the cap of 20") {
			t.Fatalf("got %d / %v", len(x.Observations), x.notes)
		}
	})
	t.Run("empty content is dropped and noted", func(t *testing.T) {
		x := mustDecode(t, `{"observations": [{"kind": "fact", "content": "   "}, {"kind": "fact", "content": "ok"}]}`)
		if len(x.Observations) != 1 || !strings.Contains(strings.Join(x.notes, "\n"), "observation 0: content is empty; dropped") {
			t.Fatalf("got %+v / %v", x.Observations, x.notes)
		}
	})
}

// A2 — a reply that is not the JSON object gets ONE corrective completion
// within the attempt; the second failure counts the attempt.
func TestParseFailureGetsOneCorrection(t *testing.T) {
	llm := &scriptedLLM{responses: []string{"not json at all", sampleExtraction()}}
	sess := Session{ID: "s-fix", ExecutionID: "e", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "I use pnpm."}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	d.Pass(context.Background())
	page, err := sys.History(context.Background(), domain.HistoryRequest{Limit: 20})
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("committed after one correction: %d records (%v)", len(page.Items), err)
	}
	markers, _ := sys.DistillationMarkers(context.Background())
	if m := markers["s-fix"]; m.Attempts != 0 || m.DeadLetter {
		t.Fatalf("a success marker, no attempt counted: %+v", m)
	}
	llm.mu.Lock()
	n := len(llm.prompts)
	second := llm.prompts[1]
	llm.mu.Unlock()
	if n != 2 {
		t.Fatalf("exactly one corrective completion, got %d calls", n)
	}
	if !strings.Contains(second, "CORRECTION: your previous reply could not be read as the required JSON object") || !strings.Contains(second, "$:") {
		t.Fatalf("the correction names what was wrong and where:\n%s", second)
	}
}

func TestParseTwiceFailsTheAttemptWithAReason(t *testing.T) {
	llm := &scriptedLLM{responses: []string{"nope", "still nope"}}
	sess := Session{ID: "s-bad2", ExecutionID: "e", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "hi"}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	d.Pass(context.Background())
	markers, _ := sys.DistillationMarkers(context.Background())
	m := markers["s-bad2"]
	if m.Attempts != 1 || m.DeadLetter || !strings.Contains(m.Reason, "parse:") || !strings.Contains(m.Reason, "$") {
		t.Fatalf("attempt 1 recorded WITH the reason: %+v", m)
	}
	llm.mu.Lock()
	calls := len(llm.prompts)
	llm.mu.Unlock()
	if calls != 2 {
		t.Fatalf("one attempt = the call and its correction, got %d", calls)
	}
}

func TestDeadLetterMarkerCarriesTheReason(t *testing.T) {
	llm := &fakeLLM{response: "not json at all"}
	sess := Session{ID: "s-dead", ExecutionID: "e", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "hi"}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	for i := 0; i < 3; i++ {
		d.Pass(context.Background())
	}
	markers, _ := sys.DistillationMarkers(context.Background())
	m := markers["s-dead"]
	if !m.DeadLetter || m.Attempts != 3 || !strings.Contains(m.Reason, "parse:") {
		t.Fatalf("the dead letter says why: %+v", m)
	}
}

// A2 — the distiller asks for JSON mode when the caller can.
func TestJSONCallerIsUsedWhenAvailable(t *testing.T) {
	jl := &jsonOnlyLLM{response: sampleExtraction()}
	sess := Session{ID: "s-json", ExecutionID: "e", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "x"}}}
	d, _, _ := newDistillerForTest(t, jl, []Session{sess})
	d.Pass(context.Background())
	if jl.jsonCalls != 1 || jl.plainCalls != 0 {
		t.Fatalf("CompleteJSON once, Complete never: json=%d plain=%d", jl.jsonCalls, jl.plainCalls)
	}
}

type jsonOnlyLLM struct {
	response   string
	jsonCalls  int
	plainCalls int
}

func (f *jsonOnlyLLM) Complete(ctx context.Context, provider, model, system, user string) (string, error) {
	f.plainCalls++
	return f.response, nil
}

func (f *jsonOnlyLLM) CompleteJSON(ctx context.Context, provider, model, system, user string) (string, error) {
	f.jsonCalls++
	return f.response, nil
}

// A1 — every coercion and drop reaches the worker log.
func TestDecodeNotesAreLogged(t *testing.T) {
	llm := &fakeLLM{response: `{"observations": [{"kind": "fact", "content": {"text": "Uses pnpm"}}], "entities": [], "relationships": [], "proposed_types": []}`}
	sess := Session{ID: "s-notes", ExecutionID: "e", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "I use pnpm."}}}
	d, _, _ := newDistillerForTest(t, llm, []Session{sess})
	var lines []string
	d.log = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	d.Pass(context.Background())
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, `distiller: session s-notes: observation 0: content was an object; took "text"`) {
		t.Fatalf("the note reaches the log:\n%s", joined)
	}
}
