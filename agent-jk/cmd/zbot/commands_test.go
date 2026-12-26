package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

// fakeAPI drives the commands without a daemon (the commands depend on
// the API seam, not on the generated client).
type fakeAPI struct {
	health       *c.Health
	agents       *c.AgentList
	agentDetails map[string]*c.AgentDetail
	createdAgent *c.AgentCreate
	updatedAgent *c.AgentUpdate
	deletedAgent string
	wards        *c.WardList
	sessions     *c.SessionList
	states       map[string]*c.SessionState
	pages        map[int]*c.ChatSync // afterSeq → page
	prefs        *c.UiPreferences
	frames       []sse.Frame
	err          error
	streamErr    error
	// shutdownErr is what Shutdown returns; healthAfter is what Health
	// returns once Shutdown succeeded (nil = still answering).
	shutdownErr  error
	healthAfter  error
	shutdownDone bool
	tail         *c.ChatSync
}

func (f *fakeAPI) Address() string { return "http://fake" }
func (f *fakeAPI) Health(ctx context.Context) (*c.Health, error) {
	if f.shutdownDone && f.healthAfter != nil {
		return nil, f.healthAfter
	}
	return f.health, f.err
}
func (f *fakeAPI) ListAgents(ctx context.Context) (*c.AgentList, error) { return f.agents, f.err }
func (f *fakeAPI) GetAgent(ctx context.Context, name string) (*c.AgentDetail, error) {
	if f.err != nil {
		return nil, f.err
	}
	if d, ok := f.agentDetails[name]; ok {
		return d, nil
	}
	return nil, &APIError{Status: 404, Code: "not_found", Message: "no such agent"}
}
func (f *fakeAPI) CreateAgent(ctx context.Context, body c.AgentCreate) (*c.AgentDetail, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.createdAgent = &body
	sp := ""
	if body.SystemPrompt != nil {
		sp = *body.SystemPrompt
	}
	d := &c.AgentDetail{
		Name: body.Name, DisplayName: body.DisplayName, Description: body.Description,
		SystemPrompt: sp, Ward: body.Ward, Folder: body.Folder, Model: body.Model,
		Tools: body.Tools, Mcps: body.Mcps, MaxSteps: body.MaxSteps, MaxParallel: body.MaxParallel,
		Skills: true, MemoryRecall: true, MemoryRecallLimit: 8,
	}
	if f.agentDetails == nil {
		f.agentDetails = map[string]*c.AgentDetail{}
	}
	f.agentDetails[body.Name] = d
	return d, nil
}
func (f *fakeAPI) UpdateAgent(ctx context.Context, name string, body c.AgentUpdate) (*c.AgentDetail, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.updatedAgent = &body
	sp := ""
	if body.SystemPrompt != nil {
		sp = *body.SystemPrompt
	}
	d := &c.AgentDetail{
		Name: name, DisplayName: body.DisplayName, Description: body.Description,
		SystemPrompt: sp, Ward: body.Ward, Folder: body.Folder, Model: body.Model,
		Tools: body.Tools, Mcps: body.Mcps, MaxSteps: body.MaxSteps, MaxParallel: body.MaxParallel,
		Skills: true, MemoryRecall: true, MemoryRecallLimit: 8,
	}
	if f.agentDetails == nil {
		f.agentDetails = map[string]*c.AgentDetail{}
	}
	f.agentDetails[name] = d
	return d, nil
}
func (f *fakeAPI) DeleteAgent(ctx context.Context, name string) error {
	if f.err != nil {
		return f.err
	}
	f.deletedAgent = name
	delete(f.agentDetails, name)
	return nil
}
func (f *fakeAPI) ListWards(ctx context.Context) (*c.WardList, error) { return f.wards, f.err }
func (f *fakeAPI) ListSessions(ctx context.Context) (*c.SessionList, error) {
	return f.sessions, f.err
}
func (f *fakeAPI) GetSessionState(ctx context.Context, id string) (*c.SessionState, error) {
	if f.err != nil {
		return nil, f.err
	}
	st, ok := f.states[id]
	if !ok {
		return nil, &APIError{Status: 404, Code: "not_found", Message: "no such session"}
	}
	return st, nil
}
func (f *fakeAPI) SyncChatMessages(ctx context.Context, id string, afterSeq int) (*c.ChatSync, error) {
	return f.pages[afterSeq], f.err
}
func (f *fakeAPI) GetUiPreferences(ctx context.Context) (*c.UiPreferences, error) {
	return f.prefs, f.err
}
func (f *fakeAPI) CreateSession(ctx context.Context, title *string) (*c.Session, error) {
	return &c.Session{Id: "new-1", Type: "research", Status: "created", IsWarden: false}, f.err
}
func (f *fakeAPI) FirstModel(ctx context.Context) (string, error) { return "ollama/m", f.err }
func (f *fakeAPI) StreamChat(ctx context.Context, model, sessionID, text string) (<-chan sse.Frame, <-chan error, func(), error) {
	ch := make(chan sse.Frame, len(f.frames)+1)
	for _, fr := range f.frames {
		ch <- fr
	}
	close(ch)
	errs := make(chan error)
	close(errs)
	return ch, errs, func() {}, f.streamErr
}
func (f *fakeAPI) SyncChatTail(ctx context.Context, id string, limit int) (*c.ChatSync, error) {
	return f.tail, f.err
}
func (f *fakeAPI) Shutdown(ctx context.Context, token string) error {
	if f.shutdownErr == nil {
		f.shutdownDone = true
	}
	return f.shutdownErr
}
func (f *fakeAPI) Stream(ctx context.Context, id string) (<-chan sse.Frame, <-chan error, func(), error) {
	if f.streamErr != nil {
		return nil, nil, nil, f.streamErr
	}
	ch := make(chan sse.Frame, len(f.frames)+1)
	for _, fr := range f.frames {
		ch <- fr
	}
	close(ch)
	errs := make(chan error)
	close(errs)
	return ch, errs, func() {}, nil
}

func run(t *testing.T, f *fakeAPI, args ...string) (string, error) {
	t.Helper()
	root := rootCmd(func() API { return f })
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func sp(s string) *string { return &s }

func TestHealthAndErrors(t *testing.T) {
	out, err := run(t, &fakeAPI{health: &c.Health{Service: "zbotd", Status: "ok", Version: "dev"}}, "health")
	if err != nil || !strings.Contains(out, "service zbotd · status ok · version dev") {
		t.Fatalf("health: %q %v", out, err)
	}
	_, err = run(t, &fakeAPI{err: &transportError{addr: "http://x", err: errors.New("refused")}}, "health")
	if err == nil || !strings.Contains(err.Error(), "daemon unreachable at http://x: refused") {
		t.Fatalf("transport error: %v", err)
	}
	_, err = run(t, &fakeAPI{}, "sessions", "show", "nope")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != "not_found" || err.Error() != "not_found: no such session" {
		t.Fatalf("API error: %v", err)
	}
}

func TestSessionsListAndShow(t *testing.T) {
	ward := "stock-analysis"
	title := "Latest"
	f := &fakeAPI{
		sessions: &c.SessionList{Sessions: []c.SessionSummary{{Id: "r1", Type: "research", Ward: &ward, Status: "completed", Title: &title, UpdatedAt: time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)}}, Truncated: true, NextCursor: sp("100")},
		states: map[string]*c.SessionState{"r1": {
			Session: c.Session{Id: "r1", Type: "research", Status: "completed", Ward: &ward},
		}},
		tail: &c.ChatSync{Messages: []c.ChatMessage{{Seq: 1, Role: "user", Content: "hi\nthere"}, {Seq: 2, Role: "assistant", Content: "hello"}}},
	}
	out, err := run(t, f, "sessions", "list")
	if err != nil || !strings.Contains(out, "r1") || !strings.Contains(out, "stock-analysis") || !strings.Contains(out, "… truncated (next cursor 100)") {
		t.Fatalf("list: %q %v", out, err)
	}
	out, err = run(t, f, "sessions", "show", "r1")
	if err != nil || !strings.Contains(out, "ward stock-analysis") ||
		!strings.Contains(out, "[1] user hi ⏎ there") || !strings.Contains(out, "[2] assistant hello") {
		t.Fatalf("show (the tail in one request): %q %v", out, err)
	}
	// a truncated tail teaches the cursor
	f.tail = &c.ChatSync{Messages: []c.ChatMessage{{Seq: 5, Role: "user", Content: "latest"}}, NextCursor: 5, Truncated: true}
	out, err = run(t, f, "sessions", "show", "r1")
	if err != nil || !strings.Contains(out, "[5] user latest") || !strings.Contains(out, "earlier messages (truncated; page back with before_seq=5)") {
		t.Fatalf("show (truncated tail): %q %v", out, err)
	}
}

func TestWatchPrintsFramesAndFormats(t *testing.T) {
	f := &fakeAPI{frames: []sse.Frame{
		{Event: "agent_step", Data: `{"kind":"agent_step","text":"step one"}`},
		{Event: "", Data: `{"kind":"tool_call","text":"x"}`}, // data-only: the kind comes from the data
		{Event: "raw", Data: `not json`},
	}}
	out, err := run(t, f, "sessions", "watch", "r1")
	if err != nil {
		t.Fatalf("watch: %v", err)
	}
	for _, want := range []string{"agent_step step one", "tool_call x", "raw not json"} {
		if !strings.Contains(out, want) {
			t.Errorf("watch output lacks %q:\n%s", want, out)
		}
	}
	if _, err := run(t, &fakeAPI{streamErr: &APIError{Status: 404, Code: "not_found", Message: "no such session"}}, "sessions", "watch", "nope"); err == nil {
		t.Fatal("a stream that fails to open is an error")
	}
}

func TestWardsAndPrefs(t *testing.T) {
	f := &fakeAPI{
		wards: &c.WardList{Wards: []c.WardSummary{{Name: "stock-analysis", CanonicalTitle: sp("Stock Analysis"), LintStatus: "clean", FindingCount: 0, Archetype: "research"}, {Name: "bare"}}},
		prefs: &c.UiPreferences{Epoch: sp2(7)},
	}
	out, err := run(t, f, "wards", "list")
	if err != nil || !strings.Contains(out, "stock-analysis") || !strings.Contains(out, "Stock Analysis") || !strings.Contains(out, "bare") {
		t.Fatalf("wards: %q %v", out, err)
	}
	out, err = run(t, f, "prefs", "get")
	var printed map[string]any
	if err != nil || json.Unmarshal([]byte(out), &printed) != nil || printed["epoch"] != float64(7) {
		t.Fatalf("prefs get: %q %v", out, err)
	}
}

func sp2(i int) *int { return &i }

// web-replay-parity D-W2: the control frame marks the boundary (once, to
// stderr), never prints as an event; a seam repeat is dropped by the
// frame's own id; the idle hint is not suppressed by the control frame.
func TestWatchReplayBoundary(t *testing.T) {
	f := &fakeAPI{frames: []sse.Frame{
		{Event: "agent_step", Data: `{"id":"e1","kind":"agent_step","text":"replayed one"}`},
		{Event: "agent_step", Data: `{"id":"e2","kind":"agent_step","text":"replayed two"}`},
		{Event: "replay_done", Data: `{"type":"replay_done","last_event_id":"e2","count":2}`},
		{Event: "agent_step", Data: `{"id":"e2","kind":"agent_step","text":"the seam repeat of a replayed frame"}`},
		{Event: "agent_step", Data: `{"id":"e3","kind":"agent_step","text":"live"}`},
	}}
	out, err := run(t, f, "sessions", "watch", "r1")
	if err != nil {
		t.Fatalf("watch: %v", err)
	}
	if !strings.Contains(out, "-- replay done (2 events) --") || strings.Count(out, "replay done") != 1 {
		t.Fatalf("the boundary marker once: %q", out)
	}
	if strings.Contains(out, "seam repeat") || !strings.Contains(out, "live") {
		t.Fatalf("a seam repeat is dropped, a live frame prints: %q", out)
	}
	if strings.Contains(out, "no events yet") {
		t.Fatalf("a control frame must not count as an event for the idle hint: %q", out)
	}
}

// A LONE control frame is not an event: the idle hint still fires.
func TestWatchLoneControlFrameStillHints(t *testing.T) {
	old := idleHintDelay
	idleHintDelay = 60 * time.Millisecond
	t.Cleanup(func() { idleHintDelay = old })
	f := &fakeAPI{frames: []sse.Frame{{Event: "replay_done", Data: `{"type":"replay_done","last_event_id":"","count":0}`}}}
	out, err := run(t, f, "sessions", "watch", "r1")
	if err != nil {
		t.Fatalf("watch: %v", err)
	}
	if !strings.Contains(out, "no events yet") || strings.Contains(out, "replay done (0 events) --\nagent") {
		t.Fatalf("a lone control frame must still hint, and print only the marker: %q", out)
	}
}
