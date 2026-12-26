package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The semantic fields' writer (35b): tests first — each failed on
// alpha-hand b7715c9 with the package's symbols undefined.

// fakeWriter is a writer over a temp index whose Ask answers from ans
// and records every prompt it was given.
type fakeWriter struct {
	w       *SemanticWriter
	asks    []string // model|skill name, one per call
	err     error
	block   chan struct{} // when set, Ask waits for it to close
	notes   []string
	mu      sync.Mutex
	answers map[string]string // skill name → answer; default answer otherwise
}

func newFakeWriter(t *testing.T, entries ...SkillEntry) *fakeWriter {
	t.Helper()
	f := &fakeWriter{answers: map[string]string{}}
	path := filepath.Join(t.TempDir(), "skills.json")
	if err := WriteSkillIndex(path, entries); err != nil {
		t.Fatal(err)
	}
	f.w = &SemanticWriter{
		Index: path,
		Ctx:   context.Background(),
		Pick:  func() (string, string) { return "p/m", "" },
		Ask: func(ctx context.Context, model, prompt string) (string, int, error) {
			f.mu.Lock()
			name := skillNameIn(prompt)
			f.asks = append(f.asks, model+"|"+name)
			answer, ok := f.answers[name]
			if !ok {
				answer = `{"semantic_meaning":"what ` + name + ` is for","usecases":["for ` + name + `"]}`
			}
			f.mu.Unlock()
			if f.block != nil {
				select {
				case <-f.block:
				case <-ctx.Done():
					return "", 0, ctx.Err()
				}
			}
			if f.err != nil {
				return "", 0, f.err
			}
			return answer, 30, nil
		},
		Logf: func(format string, args ...any) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.notes = append(f.notes, strings.TrimSpace(fmt.Sprintf(format, args...)))
		},
	}
	return f
}

// skillNameIn reads the skill name the prompt carries on its "name:" line.
func skillNameIn(prompt string) string {
	_, rest, ok := strings.Cut(prompt, "\nname: ")
	if !ok {
		return "?"
	}
	name, _, _ := strings.Cut(rest, "\n")
	return name
}

func (f *fakeWriter) skill(name string) (SkillEntry, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entries, err := ReadSkillIndex(f.w.Index)
	if err != nil {
		return SkillEntry{}, false
	}
	for _, e := range entries {
		if e.Name == name {
			return e, true
		}
	}
	return SkillEntry{}, false
}

// waitFor polls until cond holds (the writer runs in the background).
func waitForSemantic(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the writer")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestParseSemantic(t *testing.T) {
	// bare, with whitespace to collapse and empty usecases to drop
	m, u, err := ParseSemantic(`{"semantic_meaning":"Does   x, and\ny.","usecases":["a","","b"]}`)
	if err != nil || m != "Does x, and y." || len(u) != 2 || u[0] != "a" || u[1] != "b" {
		t.Fatalf("bare: %q %q %v", m, u, err)
	}
	// a code fence, prose around it
	m, u, err = ParseSemantic("Here it is:\n```json\n{\"semantic_meaning\":\"M\",\"usecases\":[\"one\"]}\n```\nDone.")
	if err != nil || m != "M" || len(u) != 1 {
		t.Fatalf("fenced: %q %q %v", m, u, err)
	}
	// a usecase given as one string, not a list
	if _, u, err = ParseSemantic(`{"semantic_meaning":"M","usecases":"only one"}`); err != nil || len(u) != 1 || u[0] != "only one" {
		t.Fatalf("string usecase: %q %v", u, err)
	}
	// too long is cut, not refused: the meaning to 400 runes, eight usecases of 120
	long := strings.Repeat("é", 1000)
	list := make([]string, 12)
	for i := range list {
		list[i] = long
	}
	payload, _ := json.Marshal(map[string]any{"semantic_meaning": long, "usecases": list})
	m, u, err = ParseSemantic(string(payload))
	if err != nil || len([]rune(m)) != 400 || len(u) != 8 {
		t.Fatalf("cut: %d runes, %d usecases, %v", len([]rune(m)), len(u), err)
	}
	if len([]rune(u[0])) != 120 {
		t.Fatalf("a usecase keeps %d runes", len([]rune(u[0])))
	}
	// a thinking model's prose may hold braces of its own before the object
	m, u, err = ParseSemantic("Let me see {not json, just thinking}. Also {\"note\": \"a brace in a string: }\"} …\nHere: {\"semantic_meaning\":\"M2\",\"usecases\":[\"x\"]}")
	if err != nil || m != "M2" || len(u) != 1 {
		t.Fatalf("after braces in prose: %q %q %v", m, u, err)
	}
	// a brace inside a string, before the meaning: still one object
	if m, _, err = ParseSemantic(`{"note": "a brace in a string: }", "semantic_meaning": "M3"}`); err != nil || m != "M3" {
		t.Fatalf("a brace in a string: %q %v", m, err)
	}
	// a later object without a meaning is no answer, and lends nothing to
	// the one before it (round 2: Unmarshal keeps the fields a span lacks)
	m, u, err = ParseSemantic("{\"semantic_meaning\":\"M\",\"usecases\":[\"one\",\"two\"]} then {\"usecases\":[\"x\"]}")
	if err != nil || m != "M" || len(u) != 2 {
		t.Fatalf("a trailing object without a meaning: %q %q %v", m, u, err)
	}
	// the last fenced block, after an earlier one
	if m, _, err = ParseSemantic("```\n{\"semantic_meaning\":\"first\"}\n```\nActually:\n```json\n{\"semantic_meaning\":\"second\"}\n```"); err != nil || m != "second" {
		t.Fatalf("two fences: %q %v", m, err)
	}
	// nothing to find, or no meaning
	for _, bad := range []string{``, `no json here`, `{"usecases":["a"]}`, `{"semantic_meaning":"   "}`, `{"semantic_meaning":42}`, `{unbalanced`} {
		if _, _, err := ParseSemantic(bad); err == nil {
			t.Fatalf("%q parsed", bad)
		}
	}
}

func TestSemanticPromptTrimsTheBodyAtALine(t *testing.T) {
	body := strings.Repeat("line of skill text\n", 1000) // 18 KB
	p := SemanticPrompt("alpha", "does alpha", body)
	for _, want := range []string{"name: alpha", "description: does alpha", `"semantic_meaning"`, `"usecases"`, "JSON"} {
		if !strings.Contains(p, want) {
			t.Fatalf("the prompt lacks %q", want)
		}
	}
	sent := p[strings.Index(p, "line of skill text"):]
	if n := strings.Count(sent, "line of skill text"); n > SemanticMaxBody/len("line of skill text\n") {
		t.Fatalf("%d lines sent — over the cap", n)
	}
	if !strings.HasSuffix(strings.TrimRight(sent, "\n"), "line of skill text") || !strings.Contains(p, "trimmed") {
		t.Fatalf("the body is not cut at a line and said so:\n%s", sent[len(sent)-120:])
	}
	// a short body goes whole, with nothing said
	if short := SemanticPrompt("a", "b", "tiny"); strings.Contains(short, "trimmed") || !strings.Contains(short, "tiny") {
		t.Fatalf("a short body: %q", short)
	}
}

func TestSemanticWriterFillsOnlyTheEmptyOnes(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"alpha", "beta", "hidden"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte("---\nname: "+name+"\n---\nbody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := func(e SkillEntry, name string) SkillEntry {
		e.Location = filepath.Join(dir, name, "SKILL.md")
		e.ContentHash = "h-" + name
		return e
	}
	// a shadowed ward skill is indexed but not offered while it is shadowed
	shadowed := at(func() SkillEntry {
		e := entry("beta", "the ward's beta")
		e.Source, e.ShadowedBy = "ward:thesis", "user"
		return e
	}(), "ward-beta")
	entries := []SkillEntry{at(entry("alpha", "a", "known"), "alpha"), at(entry("beta", "b"), "beta"), at(func() SkillEntry { e := entry("hidden", "h"); e.Disabled = true; return e }(), "hidden"), shadowed}
	f := newFakeWriter(t, entries...)
	f.w.Run(nil)

	after, err := ReadSkillIndex(f.w.Index)
	if err != nil || len(after) != 4 {
		t.Fatalf("index after: %+v %v", after, err)
	}
	if after[3].SemanticMeaning != "" {
		t.Fatalf("a shadowed skill was asked about: %+v", after[3])
	}
	if after[0].SemanticMeaning != "known" || after[1].SemanticMeaning != "what beta is for" || len(after[1].UseCases) != 1 || after[2].SemanticMeaning != "" {
		t.Fatalf("filled: %+v", after)
	}
	if len(f.asks) != 1 || f.asks[0] != "p/m|beta" {
		t.Fatalf("asks = %q", f.asks)
	}
	if st := f.w.Stats(); st.Filled != 1 || st.Failed != 0 || st.Tokens != 30 {
		t.Fatalf("stats = %+v", st)
	}
	// the caller's slice is never mutated
	if entries[1].SemanticMeaning != "" {
		t.Fatalf("the input was mutated: %+v", entries[1])
	}
	// a second run asks nothing more: everything is filled
	f.w.Run(nil)
	if len(f.asks) != 1 {
		t.Fatalf("asked again: %q", f.asks)
	}
	// one summary line
	if len(f.notes) != 1 || !strings.Contains(f.notes[0], "1 of 1 written") || !strings.Contains(f.notes[0], "p/m") || !strings.Contains(f.notes[0], "30") {
		t.Fatalf("notes = %q", f.notes)
	}
}

func TestSemanticWriterAsksOncePerSkillVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "beta", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nname: beta\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	beta := entry("beta", "b")
	beta.Location, beta.ContentHash = path, "h1"
	f := newFakeWriter(t, beta)
	f.err = errors.New("the model refused")
	f.w.Run(nil)
	st := f.w.Stats()
	if st.Filled != 0 || st.Failed != 1 || len(st.Failures) != 1 || !strings.HasPrefix(st.Failures[0], "beta: ") || !strings.Contains(st.Failures[0], "the model refused") {
		t.Fatalf("a failure is named once: %+v", st)
	}
	// the index is untouched by a failure
	if e, ok := f.skill("beta"); !ok || e.SemanticMeaning != "" {
		t.Fatalf("a failed skill was written: %+v", e)
	}
	// not asked again — the same skill version costs one call per lifetime
	f.w.Run(nil)
	if len(f.asks) != 1 {
		t.Fatalf("asked again: %q", f.asks)
	}
	// an unusable answer is a failure too: nothing of it reaches the index
	f.err = nil
	f.answers["beta"] = "I would rather not."
	beta.ContentHash = "h1b"
	if err := WriteSkillIndex(f.w.Index, []SkillEntry{beta}); err != nil {
		t.Fatal(err)
	}
	f.w.Run(nil)
	if st := f.w.Stats(); st.Failed != 2 || !strings.Contains(st.Failures[1], "the answer is unusable") {
		t.Fatalf("an unusable answer is named: %+v", st)
	}
	if e, _ := f.skill("beta"); e.SemanticMeaning != "" {
		t.Fatalf("a refused skill was written: %+v", e)
	}
	// an edited skill (a new hash) is a new version: asked again, and this time it answers
	delete(f.answers, "beta")
	beta.ContentHash = "h2"
	if err := WriteSkillIndex(f.w.Index, []SkillEntry{beta}); err != nil {
		t.Fatal(err)
	}
	f.w.Run(nil)
	if len(f.asks) != 3 {
		t.Fatalf("an edited skill was not asked: %q", f.asks)
	}
	if e, _ := f.skill("beta"); e.SemanticMeaning != "what beta is for" {
		t.Fatalf("not filled: %+v", e)
	}
}

func TestSemanticWriterEnsureIsSingleFlight(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "beta", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nname: beta\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newFakeWriter(t, entry("alpha", "a", "known"))
	f.block = make(chan struct{})
	beta := entry("beta", "b")
	beta.Location, beta.ContentHash = path, "h1"
	// a run's rows name a skill the index has not seen; three runs in a row
	for i := 0; i < 3; i++ {
		f.w.Ensure([]SkillEntry{entry("alpha", "a", "known"), beta})
	}
	waitForSemantic(t, func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.asks) == 1 })
	close(f.block)
	waitForSemantic(t, func() bool { return f.w.Stats().Filled == 1 })
	time.Sleep(20 * time.Millisecond)
	if st := f.w.Stats(); len(f.asks) != 1 || f.asks[0] != "p/m|beta" || st.Runs != 1 {
		t.Fatalf("three runs started %d drains and asked %q", st.Runs, f.asks)
	}
	// the new skill is in the index now, filled — a later run drains the leftover queue silently
	f.w.Run(nil)
	if e, ok := f.skill("beta"); !ok || e.SemanticMeaning != "what beta is for" || len(f.asks) != 1 {
		t.Fatalf("beta = %+v, asks = %q", e, f.asks)
	}
	// nothing offered lacks its meaning: Ensure starts nothing
	f.w.Ensure([]SkillEntry{entry("alpha", "a", "known")})
	time.Sleep(20 * time.Millisecond)
	if len(f.asks) != 1 {
		t.Fatalf("a complete index was asked again: %q", f.asks)
	}
}

func TestSemanticWriterMergesRowsSeenAfterBoot(t *testing.T) {
	dir := t.TempDir()
	// alpha is indexed at boot with an old hash; a run later sees it edited and a new gamma
	alpha := entry("alpha", "a", "the old meaning")
	alpha.Location, alpha.ContentHash = filepath.Join(dir, "alpha", "SKILL.md"), "h1"
	f := newFakeWriter(t, alpha)
	edited := entry("alpha", "a, edited")
	edited.Location, edited.ContentHash = alpha.Location, "h2"
	gamma := entry("gamma", "g")
	gamma.Location, gamma.ContentHash = filepath.Join(dir, "gamma", "SKILL.md"), "h3"
	for _, p := range []string{alpha.Location, gamma.Location} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("---\n---\nbody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.w.Ensure([]SkillEntry{edited, gamma})
	waitForSemantic(t, func() bool { return f.w.Stats().Filled == 2 })
	after, err := ReadSkillIndex(f.w.Index)
	if err != nil || len(after) != 2 {
		t.Fatalf("index after: %+v %v", after, err)
	}
	if after[0].Description != "a, edited" || after[0].SemanticMeaning == "" || after[0].ContentHash != "h2" || after[1].Name != "gamma" || after[1].SemanticMeaning == "" {
		t.Fatalf("merged: %+v", after)
	}
}

func TestSemanticWriterWithoutAModel(t *testing.T) {
	f := newFakeWriter(t, entry("beta", "b"))
	f.w.Pick = func() (string, string) { return "", "no model is configured" }
	f.w.Run(nil)
	f.w.Run(nil)
	if len(f.asks) != 0 {
		t.Fatalf("asked without a model: %q", f.asks)
	}
	if len(f.notes) != 1 || !strings.Contains(f.notes[0], "no model is configured") {
		t.Fatalf("the note is said once: %q", f.notes)
	}
	// a run starts a drain that finds no model and ends — without keeping
	// the run's rows (round 2, P2-2: a steady no-model state must not collect)
	before := f.w.Stats().Runs
	for i := 0; i < 3; i++ {
		f.w.Ensure([]SkillEntry{entry("gamma", "g")})
	}
	// the drains coalesce (one to three of them); each ends at the no-model
	// exit, which drops the queue — bounded poll: no sleep to assume
	waitForSemantic(t, func() bool { return f.w.Stats().Runs > before })
	kept := -1
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		f.w.mu.Lock()
		kept = len(f.w.queued)
		f.w.mu.Unlock()
		if kept == 0 {
			break
		}
	}
	if kept != 0 {
		t.Fatalf("%d row sets kept by no-model drains", kept)
	}
	if len(f.asks) != 0 || len(f.notes) != 1 {
		t.Fatalf("asks = %q notes = %q", f.asks, f.notes)
	}
	// a nil writer is no writer
	var none *SemanticWriter
	none.Ensure(nil)
	none.Run(nil)
}

func TestSemanticWriterStopsOnCancel(t *testing.T) {
	dir := t.TempDir()
	var entries []SkillEntry
	for _, name := range []string{"a", "b"} {
		p := filepath.Join(dir, name, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("---\n---\nbody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		e := entry(name, "d")
		e.Location, e.ContentHash = p, "h-"+name
		entries = append(entries, e)
	}
	f := newFakeWriter(t, entries...)
	ctx, cancel := context.WithCancel(context.Background())
	f.w.Ctx = ctx
	f.w.Ask = func(ctx context.Context, _, _ string) (string, int, error) {
		cancel() // the daemon stops mid-run
		return "", 0, ctx.Err()
	}
	f.w.Run(nil)
	if st := f.w.Stats(); st.Filled != 0 || st.Failed != 0 {
		t.Fatalf("a cancel is not a failure: %+v", st)
	}
	if e, _ := f.skill("a"); e.SemanticMeaning != "" {
		t.Fatalf("written after the cancel: %+v", e)
	}
}

func TestSemanticWriterRequiresAContext(t *testing.T) {
	// a writer built without a context is no writer (round 1, P2-2; go-rules
	// 2.2 — the writer starts no context of its own): nothing panics in a
	// goroutine nobody watches, nothing is asked
	f := newFakeWriter(t, entry("beta", "b"))
	f.w.Ctx = nil
	if f.w.Enabled() {
		t.Fatal("a writer without a context claims to be enabled")
	}
	f.w.Ensure([]SkillEntry{entry("beta", "b")})
	f.w.Run(nil)
	time.Sleep(20 * time.Millisecond)
	if st := f.w.Stats(); st.Runs != 0 || len(f.asks) != 0 {
		t.Fatalf("stats = %+v asks = %q", st, f.asks)
	}
}

func TestSemanticWriterWriteFailureKeepsNoFields(t *testing.T) {
	// the index cannot be written after the first answer, and can again after
	// the second: the file must hold only what was written — never a field a
	// failed write left in memory (round 1, P2-4)
	dir := t.TempDir()
	index := filepath.Join(dir, "indexes", "skills.json")
	var entries []SkillEntry
	for _, name := range []string{"a", "b"} {
		p := filepath.Join(filepath.Dir(dir), "skills", name, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("---\n---\nbody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		e := entry(name, "d")
		e.Location, e.ContentHash = p, "h-"+name
		entries = append(entries, e)
	}
	f := newFakeWriter(t, entries...)
	f.w.Index = index
	if err := WriteSkillIndex(index, entries); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(index), 0o755) })
	reads := 0
	f.w.ReadFile = func(path string) ([]byte, error) {
		reads++
		mode := os.FileMode(0o500) // a's answer cannot be written…
		if reads > 1 {
			mode = 0o755 // …b's can
		}
		if err := os.Chmod(filepath.Dir(index), mode); err != nil {
			return nil, err
		}
		return os.ReadFile(path)
	}
	f.w.Run(nil)
	st := f.w.Stats()
	if st.Filled != 1 || st.Failed != 1 || len(st.Failures) != 1 || !strings.Contains(st.Failures[0], "a: the index was not written") {
		t.Fatalf("stats = %+v", st)
	}
	after, err := ReadSkillIndex(index)
	if err != nil || len(after) != 2 || after[0].SemanticMeaning != "" || after[1].SemanticMeaning != "what b is for" {
		t.Fatalf("the file holds a field a failed write left: %+v %v", after, err)
	}
}

func TestSemanticWriterChecksPersistedWardSkillPolicy(t *testing.T) {
	protected := SkillEntry{Name: "private-skill", Source: "ward:private", ContentHash: "private", Location: "/private/SKILL.md"}
	f := newFakeWriter(t, protected)
	f.w.Allow = func(e SkillEntry) bool { return e.Source != "ward:private" }
	f.w.ReadFile = func(string) ([]byte, error) {
		t.Error("the persisted skill body was read despite policy")
		return nil, fmt.Errorf("unexpected read")
	}
	f.w.Run(nil)
	if len(f.asks) != 0 {
		t.Fatalf("protected skill reached the background model: %v", f.asks)
	}
}
