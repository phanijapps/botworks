package distiller

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// fakeAlaya implements the distiller's Alaya subset over a real fake
// driver System (memory semantics for free).
type fakeAlaya struct {
	sys *alaya.System
}

func (f fakeAlaya) OntologySnapshot(ctx context.Context) (alaya.OntologySnapshot, error) {
	return f.sys.OntologySnapshot(ctx)
}
func (f fakeAlaya) Distilled(ctx context.Context, sessionID string) (bool, int, bool, error) {
	return f.sys.Distilled(ctx, sessionID)
}

func (f fakeAlaya) ApplyDistillation(ctx context.Context, session string, x alaya.DistillationExtraction, host domain.AlayaHostContext) (domain.DistillationOutcome, error) {
	return f.sys.ApplyDistillation(ctx, session, x, host)
}
func (f fakeAlaya) MarkDistilled(ctx context.Context, sessionID string, attempts int, deadLetter bool) error {
	return f.sys.MarkDistilled(ctx, sessionID, attempts, deadLetter)
}
func (f fakeAlaya) MarkDistillationFailure(ctx context.Context, sessionID string, attempts int, deadLetter bool, reason, errorCode string) error {
	return f.sys.MarkDistillationFailure(ctx, sessionID, attempts, deadLetter, reason, errorCode)
}
func (f fakeAlaya) DistillationMarkers(ctx context.Context) (map[string]domain.DistillationMarker, error) {
	return f.sys.DistillationMarkers(ctx)
}

// fakeLLM returns a canned extraction (or error).
type fakeLLM struct {
	mu       sync.Mutex
	response string
	err      error
	calls    int
}

func (f *fakeLLM) Complete(ctx context.Context, provider, model, system, user string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.response, f.err
}

// fakeSource serves sessions.
type fakeSource struct {
	sessions []Session
	skipped  []string // the sessions the skip ruled out, in order
}

// FinishedSessions honours the skip like the real source does: terminal
// sessions are left out, never counted toward the limit.
func (f *fakeSource) FinishedSessions(ctx context.Context, limit int, skip func(sessionID string) bool) ([]Session, error) {
	var out []Session
	for _, s := range f.sessions {
		if skip(s.ID) {
			f.skipped = append(f.skipped, s.ID)
			continue
		}
		if len(out) == limit {
			break
		}
		out = append(out, s)
	}
	return out, nil
}

type staticSettings struct{ s Settings }

func (s staticSettings) Read(ctx context.Context) (Settings, error) { return s.s, nil }

func newDistillerForTest(t *testing.T, llm LLMCaller, sessions []Session) (*Distiller, *alaya.System, *fakeLLM) {
	t.Helper()
	bus := eventbus.New()
	sys, _ := alaya.OpenInMemory(bus)
	d := New(fakeAlaya{sys}, &fakeSource{sessions: sessions}, llm,
		staticSettings{Settings{Provider: "ollama", Model: "x", Prompt: defaultPrompt}}, nil)
	if f, ok := llm.(*fakeLLM); ok {
		return d, sys, f
	}
	return d, sys, &fakeLLM{}
}

func sampleExtraction() string {
	return `{
  "observations": [
    {"kind": "preference", "subject": "user", "content": "Prefers concise answers with code examples",
     "tags": ["user.communication", "epistemic:convention"], "confidence": 0.9, "entities": []},
    {"kind": "fact", "subject": "user", "content": "Uses pnpm as the package manager",
     "tags": ["user.tooling", "epistemic:current"], "confidence": 0.95, "entities": ["pnpm"]},
    {"kind": "observation", "subject": "user", "content": "Delegating chart generation worked well",
     "tags": ["episode", "epistemic:procedural"], "confidence": 0.7, "entities": []}
  ],
  "entities": [
    {"name": "pnpm", "type": "tool", "aliases": ["npm alternative"]},
    {"name": "user", "type": "person"}
  ],
  "relationships": [
    {"from": "user", "to": "pnpm", "type": "uses", "evidence_observations": [1], "basis": "stated"}
  ],
  "proposed_types": []
}`
}

func TestPassDistillsAndMarks(t *testing.T) {
	llm := &fakeLLM{response: sampleExtraction()}
	sess := Session{ID: "s1", ExecutionID: "e1", Finished: true, Messages: []SessionMessage{
		{Role: "user", Content: "I use pnpm. Keep answers concise with code examples."},
		{Role: "assistant", Content: "Noted."},
	}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	d.Pass(context.Background())

	// Observations persisted with distiller provenance; transcript text absent.
	page, err := sys.History(context.Background(), domain.HistoryRequest{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 3 {
		t.Fatalf("want 3 observations, got %d", len(page.Items))
	}
	found := map[string]bool{}
	for _, r := range page.Items {
		if r.Provenance.Source != domain.SourceDistiller || r.Provenance.SessionID != "s1" {
			t.Fatalf("distiller provenance expected: %+v", r.Provenance)
		}
		if strings.Contains(r.Content, "Noted.") || strings.Contains(r.Content, "I use pnpm. Keep answers") {
			t.Fatal("raw transcript text must never persist")
		}
		found[string(r.Kind)] = true
	}
	if !found["preference"] || !found["fact"] || !found["observation"] {
		t.Fatalf("kinds mapped: %v", found)
	}
	// Markers: s1 marked.
	markers, _ := sys.DistillationMarkers(context.Background())
	if m, ok := markers["s1"]; !ok || m.DeadLetter {
		t.Fatalf("s1 must be marked distilled: %+v", m)
	}
	// Second pass is a no-op.
	d.Pass(context.Background())
	page2, _ := sys.History(context.Background(), domain.HistoryRequest{Limit: 20})
	if len(page2.Items) != 3 {
		t.Fatalf("re-pass must not duplicate: %d", len(page2.Items))
	}
}

func TestMalformedOutputFailsAttempts(t *testing.T) {
	llm := &fakeLLM{response: "not json at all"}
	sess := Session{ID: "s-bad", ExecutionID: "e", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "hi"}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	d.Pass(context.Background())
	markers, _ := sys.DistillationMarkers(context.Background())
	m, ok := markers["s-bad"]
	if !ok || m.Attempts != 1 || m.DeadLetter {
		t.Fatalf("attempt 1 recorded, not dead: %+v", m)
	}
	// Two more failing passes → dead-letter at 3 attempts.
	d.Pass(context.Background())
	d.Pass(context.Background())
	markers, _ = sys.DistillationMarkers(context.Background())
	if m := markers["s-bad"]; !m.DeadLetter {
		t.Fatalf("dead-letter after 3 attempts: %+v", m)
	}
	// Dead-lettered sessions are skipped.
	llm.mu.Lock()
	llm.response = sampleExtraction()
	llm.mu.Unlock()
	d.Pass(context.Background())
	page, _ := sys.History(context.Background(), domain.HistoryRequest{Limit: 20})
	if len(page.Items) != 0 {
		t.Fatal("dead-lettered session must be skipped")
	}
}

func TestRelationshipsAndEntitiesDistilled(t *testing.T) {
	llm := &fakeLLM{response: sampleExtraction()}
	sess := Session{ID: "s-rel", ExecutionID: "e", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "pnpm stuff"}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	d.Pass(context.Background())
	dossier, err := sys.About(context.Background(), domain.ExploreRequest{Target: "user", Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	// "user uses pnpm" edge exists (the distiller's endpoints are the
	// extraction's declared entities — no create-on-miss on this path).
	if len(dossier.Neighborhood.Edges) == 0 {
		t.Fatal("relationship must be connected")
	}
}

func TestModelSwapIdempotent(t *testing.T) {
	llm := &fakeLLM{response: sampleExtraction()}
	sess := Session{ID: "s-swap", ExecutionID: "e", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "x"}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	d.Pass(context.Background())
	// "Swap model": same extraction content, different session →
	// converges instead of duplicating (same alaya System).
	sess2 := Session{ID: "s-swap-2", ExecutionID: "e2", Finished: true, Messages: sess.Messages}
	d.source = &fakeSource{sessions: []Session{sess2}}
	d.Pass(context.Background())
	page, _ := sys.History(context.Background(), domain.HistoryRequest{Limit: 20})
	if len(page.Items) != 3 {
		t.Fatalf("cross-session re-extraction must merge (want 3 records, got %d)", len(page.Items))
	}
	for _, r := range page.Items {
		if r.MentionCount < 2 {
			t.Fatalf("distinct sessions must converge confidence/mentions: %+v", r)
		}
	}
}

func TestPromptResolution(t *testing.T) {
	dir := t.TempDir()
	fs := &FileSettings{Dir: dir}
	// No files → embedded default.
	s, _ := fs.Read(context.Background())
	if !strings.Contains(s.Prompt, "memory extraction system") {
		t.Fatal("embedded default expected")
	}
	// File override wins.
	custom := "CUSTOM PROMPT BODY"
	if err := writeFile(filepathJoin(dir, "distillation-prompt.md"), custom); err != nil {
		t.Fatal(err)
	}
	s, _ = fs.Read(context.Background())
	if !strings.Contains(s.Prompt, "CUSTOM PROMPT BODY") {
		t.Fatal("file override expected")
	}
	// JSON prompt wins over file.
	if err := writeFile(filepathJoin(dir, "distillation.json"), `{"provider":"p","model":"m","prompt":"JSON PROMPT"}`); err != nil {
		t.Fatal(err)
	}
	s, _ = fs.Read(context.Background())
	if s.Prompt != "JSON PROMPT" || s.Provider != "p" || s.Model != "m" {
		t.Fatalf("json settings must win: %+v", s)
	}
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}

func filepathJoin(parts ...string) string { return filepath.Join(parts...) }

// A scripted LLM: each call returns the next response.
type scriptedLLM struct {
	mu        sync.Mutex
	responses []string
	prompts   []string
}

func (f *scriptedLLM) Complete(ctx context.Context, provider, model, system, user string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts = append(f.prompts, system+"\n\n"+user)
	if len(f.responses) == 0 {
		return "", errors.New("no scripted response")
	}
	r := f.responses[0]
	f.responses = f.responses[1:]
	return r, nil
}

// An undeclared entity type gets ONE correction completion within the
// attempt; the corrected extraction commits (knowledge-ontology D-O5).
func TestUndeclaredTypeGetsOneCorrection(t *testing.T) {
	bad := strings.Replace(sampleExtraction(), `"type": "person"`, `"type": "human_being"`, 1)
	llm := &scriptedLLM{responses: []string{bad, sampleExtraction()}}
	sess := Session{ID: "s2", ExecutionID: "e2", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "I use pnpm."}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	d.Pass(context.Background())
	if len(llm.prompts) != 2 {
		t.Fatalf("two completions: %d", len(llm.prompts))
	}
	if !strings.Contains(llm.prompts[1], "CORRECTION:") || !strings.Contains(llm.prompts[1], "human_being") || !strings.Contains(llm.prompts[1], "accepted entity types instead (") {
		t.Fatalf("the correction names the labels and the choices: %q", llm.prompts[1][:200])
	}
	markers, _ := sys.DistillationMarkers(context.Background())
	if m, ok := markers["s2"]; !ok || m.DeadLetter || m.Attempts != 0 {
		t.Fatalf("the corrected extraction committed: %+v", m)
	}
}

// A second undeclared output fails the attempt naming the labels; at
// the attempt limit the session is dead-lettered.
func TestUndeclaredTwiceFailsTheAttempt(t *testing.T) {
	bad := strings.Replace(sampleExtraction(), `"type": "person"`, `"type": "human_being"`, 1)
	llm := &scriptedLLM{responses: []string{bad, bad}}
	sess := Session{ID: "s3", ExecutionID: "e3", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "I use pnpm."}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	d.attempts = 1
	d.Pass(context.Background())
	markers, _ := sys.DistillationMarkers(context.Background())
	if m, ok := markers["s3"]; !ok || !m.DeadLetter {
		t.Fatalf("dead-lettered after the limit: %+v", m)
	}
	page, _ := sys.History(context.Background(), domain.HistoryRequest{Limit: 20})
	if len(page.Items) != 0 {
		t.Fatalf("nothing may persist: %d", len(page.Items))
	}
}

// The prompt: the user's part, then the authoritative contract and the
// registry — for the default AND for an older override that still says
// "exactly three fields".
func TestComposedPromptCarriesContractAndOntology(t *testing.T) {
	snap := alaya.OntologySnapshot{Accepted: []alaya.SnapshotType{{Kind: domain.KindEntity, Key: "tool", Definition: "Software or an instrument used to do work."}},
		Pending: []alaya.SnapshotType{{Kind: domain.KindEntity, Key: "editor", Definition: "A text editor.", Parent: "tool", Support: 2}}}
	for name, user := range map[string]string{"default": "", "old override": "Return a JSON object with EXACTLY these three fields: observations, entities, relationships."} {
		p := ComposePrompt(user, snap)
		if !strings.Contains(p, "OUTPUT CONTRACT (authoritative") || !strings.Contains(p, "proposed_types") || !strings.Contains(p, "tool — Software or an instrument") || !strings.Contains(p, "editor — A text editor. (parent tool; 2 supporting") {
			t.Fatalf("%s: the contract and the ontology must follow the user's part: %q", name, p[len(p)-600:])
		}
		if name == "old override" && strings.Index(p, "three fields") > strings.Index(p, "OUTPUT CONTRACT") {
			t.Fatal("the contract must come AFTER the override's wording")
		}
	}
}

// A proposal flows through: entities typed with a pending proposal carry
// its parent until the registry accepts it.
func TestProposalFlowsThrough(t *testing.T) {
	raw := `{"observations":[{"kind":"fact","content":"Uses Neovim","entities":["Neovim"]}],
	  "entities":[{"name":"Neovim","type":"editor"}],
	  "relationships":[],"proposed_types":[{"kind":"entity","name":"editor","definition":"A text editor.","parent":"tool"}]}`
	llm := &scriptedLLM{responses: []string{raw}}
	sess := Session{ID: "s4", ExecutionID: "e4", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "Neovim."}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	d.Pass(context.Background())
	page, err := sys.FindEntities(context.Background(), domain.EntitySearchRequest{Prefix: "neovim", Limit: 5})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("Neovim: %v %+v", err, page)
	}
	if nv := page.Items[0]; nv.Type != "tool" || nv.OntologyType != "tool" {
		t.Fatalf("a pending proposal's entities carry its parent: %+v", nv)
	}
	ty, _, _ := sys.GetOntologyType(context.Background(), "entity:editor")
	if ty.Status != domain.TypeProposed || ty.Support != 1 {
		t.Fatalf("the proposal is one vote: %+v", ty)
	}
}

// G2b: four model proposals — the service evaluates three and refuses the
// fourth by name (no vote, no row), the worker logs the account, and the
// fourth proposal's entity is omitted, reported — never silently sliced.
func TestFourthProposalIsRefusedAndLogged(t *testing.T) {
	raw := `{"observations":[],"entities":[{"name":"Vim","type":"editor"},{"name":"Fourth","type":"fourth_thing"}],
	  "relationships":[],"proposed_types":[{"kind":"entity","name":"editor","definition":"A text editor.","parent":"tool"},
	  {"kind":"entity","name":"ide","definition":"An IDE.","parent":"tool"},
	  {"kind":"entity","name":"terminal","definition":"A terminal.","parent":"tool"},
	  {"kind":"entity","name":"fourth_thing","definition":"One too many.","parent":"tool"}]}`
	llm := &scriptedLLM{responses: []string{raw}}
	sess := Session{ID: "s4th", ExecutionID: "e4th", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "Editors."}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	var lines []string
	d.log = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	d.Pass(context.Background())
	ctx := context.Background()
	for _, id := range []string{"entity:editor", "entity:ide", "entity:terminal"} {
		if ty, _, _ := sys.GetOntologyType(ctx, id); ty.Status != domain.TypeProposed || ty.Support != 1 {
			t.Fatalf("%s is one vote: %+v", id, ty)
		}
	}
	if ty, props, _ := sys.GetOntologyType(ctx, "entity:fourth_thing"); ty.ID != "" || len(props) != 0 {
		t.Fatalf("the fourth has no row and no vote: %+v %v", ty, props)
	}
	if page, _ := sys.FindEntities(ctx, domain.EntitySearchRequest{Prefix: "fourth", Limit: 5}); len(page.Items) != 0 {
		t.Fatalf("the fourth proposal's entity is omitted: %+v", page.Items)
	}
	if page, _ := sys.FindEntities(ctx, domain.EntitySearchRequest{Prefix: "vim", Limit: 5}); len(page.Items) != 1 {
		t.Fatalf("the evaluated proposals' entities commit: %+v", page.Items)
	}
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"fourth_thing|entity: beyond the cap of 3 proposals", "entity Fourth: omitted"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("the operator log carries %q:\n%s", want, joined)
		}
	}
}

// conflictingAlaya answers one session with alaya's "already distilled" conflict — the
// state a pass meets when its marker snapshot and alaya's marker disagree.
type conflictingAlaya struct {
	fakeAlaya
	session string
}

func (c conflictingAlaya) ApplyDistillation(ctx context.Context, session string, x alaya.DistillationExtraction, host domain.AlayaHostContext) (domain.DistillationOutcome, error) {
	if session == c.session {
		return domain.DistillationOutcome{}, domain.NewAlayaError(domain.ErrConflict, "session %s is already distilled", session)
	}
	return c.fakeAlaya.ApplyDistillation(ctx, session, x, host)
}

// A session alaya already holds a distillation for is DONE. Counting the conflict as
// an attempt wrote a retry marker over the done one and dead-lettered a finished
// session (live: `attempt 1: session … is already distilled`, three times over).
func TestAlreadyDistilledConflictIsCountedNotAttempted(t *testing.T) {
	bus := eventbus.New()
	sys, _ := alaya.OpenInMemory(bus)
	sess := Session{ID: "s9", ExecutionID: "e9", Finished: true, Messages: []SessionMessage{
		{Role: "user", Content: "I use pnpm."},
		{Role: "assistant", Content: "Noted."},
	}}
	var lines []string
	d := New(conflictingAlaya{fakeAlaya{sys}, "s9"}, &fakeSource{sessions: []Session{sess}},
		&fakeLLM{response: sampleExtraction()}, staticSettings{Settings{Provider: "ollama", Model: "x", Prompt: defaultPrompt}},
		func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) })
	d.Pass(context.Background())
	if d.last == nil || d.last.Distilled != 1 || d.last.Failed != 0 {
		t.Fatalf("the conflict is a success: %+v", d.last)
	}
	// No attempt marker was written over the done session's state.
	if markers, _ := sys.DistillationMarkers(context.Background()); len(markers) != 0 {
		t.Fatalf("no retry marker for a session alaya already holds: %+v", markers)
	}
	if !slices.Contains(lines, "distiller: session s9: already distilled — counted as distilled, no attempt (snapshot attempts=0, live attempts=0 dead=false)") {
		t.Fatalf("said so, with its reason: %v", lines)
	}
}

// terminalAlaya answers Distilled with a finished marker for one session — the
// state a pass meets when its snapshot is stale.
type terminalAlaya struct {
	fakeAlaya
	session string
}

func (t terminalAlaya) Distilled(ctx context.Context, sessionID string) (bool, int, bool, error) {
	if sessionID == t.session {
		return true, 0, false, nil
	}
	return t.fakeAlaya.Distilled(ctx, sessionID)
}

// bombLLM fails the test if asked for anything.
type bombLLM struct{ called *bool }

func (b bombLLM) Complete(ctx context.Context, provider, model, systemPrompt, userPrompt string) (string, error) {
	*b.called = true
	return "", errors.New("the extraction must not run")
}

// A session alaya finished after the pass's snapshot costs NO extraction and is
// neither distilled nor failed. How the snapshot and the marker came to disagree
// once is still unexplained; the log line names both states when it happens again.
func TestSessionFinishedAfterTheSnapshotCostsNoExtraction(t *testing.T) {
	bus := eventbus.New()
	sys, _ := alaya.OpenInMemory(bus)
	sess := Session{ID: "s10", ExecutionID: "e10", Finished: true, Messages: []SessionMessage{
		{Role: "user", Content: "I use pnpm."},
		{Role: "assistant", Content: "Noted."},
	}}
	called := false
	var lines []string
	d := New(terminalAlaya{fakeAlaya{sys}, "s10"}, &fakeSource{sessions: []Session{sess}}, bombLLM{&called},
		staticSettings{Settings{Provider: "ollama", Model: "x", Prompt: defaultPrompt}},
		func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) })
	d.Pass(context.Background())
	if called {
		t.Fatal("an extraction was paid for a session that was already finished")
	}
	if d.last == nil || d.last.Distilled != 0 || d.last.Failed != 0 {
		t.Fatalf("neither distilled nor failed: %+v", d.last)
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "s10: skipped — terminal at extraction time: session s10 (snapshot attempts=0, live attempts=0 dead=false)") {
		t.Fatalf("the line names both states: %v", lines)
	}
}
