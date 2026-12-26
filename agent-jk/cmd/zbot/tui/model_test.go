package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbletea"
	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

// fakeAPI drives the model without a daemon (the CLI's fake, narrowed to
// the TUI's interface).
type fakeAPI struct {
	list    *c.SessionList
	model   string
	chat    []sse.Frame
	chatErr error
	created *c.Session
}

func (f *fakeAPI) Address() string                                      { return "http://fake" }
func (f *fakeAPI) ListSessions(context.Context) (*c.SessionList, error) { return f.list, nil }
func (f *fakeAPI) CreateSession(context.Context, *string) (*c.Session, error) {
	if f.created == nil {
		f.created = &c.Session{Id: "new-1", Type: "research", Status: "created", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	}
	return f.created, nil
}
func (f *fakeAPI) FirstModel(context.Context) (string, error) { return f.model, nil }
func (f *fakeAPI) StreamChat(_ context.Context, _, _, text string) (<-chan sse.Frame, <-chan error, func(), error) {
	ch := make(chan sse.Frame, len(f.chat))
	for _, fr := range f.chat {
		ch <- fr
	}
	close(ch)
	errs := make(chan error, 1)
	if f.chatErr != nil {
		errs <- f.chatErr
	}
	close(errs)
	return ch, errs, func() {}, nil
}
func (f *fakeAPI) Stream(context.Context, string) (<-chan sse.Frame, <-chan error, func(), error) {
	ch := make(chan sse.Frame)
	close(ch)
	errs := make(chan error)
	close(errs)
	return ch, errs, func() {}, nil
}

func sp(s string) *string { return &s }

func newModel(t *testing.T) (*Model, *fakeAPI) {
	t.Helper()
	api := &fakeAPI{model: "ollama/m", list: &c.SessionList{Sessions: []c.SessionSummary{
		{Id: "r-plain", Type: "research", Status: "created", Title: sp("plain shell"), UpdatedAt: time.Now()},
		{Id: "default", Type: "chat", Status: "completed", UpdatedAt: time.Now()},
		{Id: "ward-briefs", Type: "research", Status: "completed", Ward: sp("briefs"), IsWarden: true, UpdatedAt: time.Now()},
		{Id: "r-stock", Type: "research", Status: "completed", Ward: sp("stock"), Title: sp("stock work"), UpdatedAt: time.Now()},
		{Id: "ward-stock", Type: "research", Status: "completed", Ward: sp("stock"), IsWarden: true, UpdatedAt: time.Now()},
	}}}
	m := New(api, Opts{})
	m.ctx = context.Background()
	return m, api
}

func frame(event string, data string) sse.Frame { return sse.Frame{Event: event, Data: data} }

// D-T1: the roster groups as the web sidebar does — Chat, Ward Bots by ward
// with the warden first, Research.
func TestRosterGroupsLikeTheSidebar(t *testing.T) {
	m, _ := newModel(t)
	m.Update(rosterMsg{list: m.api.(*fakeAPI).list})
	var got []string
	for _, r := range m.rows {
		got = append(got, r.group+":"+r.session.Id)
	}
	want := []string{"Chat:default", "Ward Bots:ward-briefs", "Ward Bots:ward-stock", "Ward Bots:r-stock", "Research:r-plain"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("rows = %v", got)
	}
	view := m.View()
	for _, s := range []string{"Chat", "Ward Bots", "Research", "Warden", "stock work", "plain shell"} {
		if !strings.Contains(view, s) {
			t.Errorf("view lacks %q:\n%s", s, view)
		}
	}
}

// D-T3: replay → the replay_done boundary → live; a seam repeat renders once.
func TestThreadReplayBoundaryAndDedupe(t *testing.T) {
	m, _ := newModel(t)
	m.Update(rosterMsg{list: m.api.(*fakeAPI).list})
	m.cursor = 3 // r-stock
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.selected != "r-stock" || m.focus != focusThread {
		t.Fatalf("select: %q focus %v", m.selected, m.focus)
	}
	m.Update(framesMsg{id: "r-stock", frames: []sse.Frame{
		frame("agent_step", `{"id":"e1","kind":"agent_step","text":"reading the ward"}`),
		frame("tool_call", `{"id":"e2","kind":"tool_call","text":"clock_now","agent":"root"}`),
		frame("analysis_completed", `{"id":"e3","kind":"analysis_completed","intent_analysis":{"status":"analyzed","primary_intent":"compare GPUs"}}`),
		frame("agent_step", `{"id":"e1","kind":"agent_step","text":"reading the ward"}`), // a repeat
	}})
	if m.live {
		t.Fatal("live before the control frame")
	}
	m.Update(framesMsg{id: "r-stock", frames: []sse.Frame{
		frame("replay_done", `{"type":"replay_done","last_event_id":"e3","count":3}`),
		frame("agent_step", `{"id":"e1","kind":"agent_step","text":"reading the ward"}`), // the seam repeat
		frame("agent_step", `{"id":"e4","kind":"agent_step","text":"live step"}`),
	}})
	if !m.live {
		t.Fatal("the control frame must mark the boundary")
	}
	view := m.View()
	if strings.Count(view, "reading the ward") != 1 || !strings.Contains(view, "live ──") || !strings.Contains(view, "live step") || !strings.Contains(view, "compare GPUs") {
		t.Fatalf("view:\n%s", view)
	}
}

// D-T4: the composer sends through the streaming endpoint; deltas stream
// into the pending line; the terminal exchange replaces it; a typed failure
// renders inline.
func TestComposerSendsAndStreams(t *testing.T) {
	m, api := newModel(t)
	m.Update(rosterMsg{list: api.list})
	m.Update(modelMsg{model: "ollama/m"})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("hi")})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // selects cursor 0: the default chat
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")})
	if m.focus != focusComposer {
		t.Fatalf("i must focus the composer (focus %v)", m.focus)
	}
	for _, r := range "hello" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	// The Cmd is never run (D-T5: no program in unit tests) — the send's
	// effects on the model are what a Cmd run cannot change.
	cmd := m.key(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || !m.sending || m.draft != "" {
		t.Fatalf("enter must send: cmd=%v sending=%v draft=%q", cmd, m.sending, m.draft)
	}
	if c2 := m.key(tea.KeyMsg{Type: tea.KeyEnter}); c2 != nil || m.draft != "" {
		t.Fatal("enter while sending must not send again")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("more")})
	if m.draft != "" {
		t.Fatal("typing while sending must not edit the draft")
	}
	api.chat = []sse.Frame{
		frame("chat_delta", `{"kind":"reasoning","text":"thinking"}`),
		frame("chat_delta", `{"kind":"content","text":"the answer"}`),
		frame("chat_exchange", `{"messages":[{"role":"user","content":"hello"},{"role":"assistant","content":"the answer"}],"end_cursor":2}`),
	}
	// the Cmd's goroutine would Send; drive the model directly with the same messages
	m.Update(sendFramesMsg{session: m.selected, frames: api.chat[:2]})
	view := m.View()
	if !strings.Contains(view, "thinkingthe answer") {
		t.Fatalf("deltas must stream into the pending line:\n%s", view)
	}
	m.Update(sendFramesMsg{session: m.selected, frames: api.chat[2:]})
	m.Update(sendDoneMsg{session: m.selected})
	view = m.View()
	if !strings.Contains(view, "▸ the answer") || m.sending {
		t.Fatalf("the exchange must settle the line:\n%s", view)
	}
	// a typed failure
	api.chatErr = nil
	api.chat = []sse.Frame{frame("chat_exchange", `{"messages":[],"end_cursor":0,"error":{"code":"provider_unavailable","message":"no such model","reason":"unreachable"}}`)}
	m.focus = focusComposer
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	_ = m.key(tea.KeyMsg{Type: tea.KeyEnter})
	m.Update(sendFramesMsg{session: m.selected, frames: api.chat})
	m.Update(sendDoneMsg{session: m.selected})
	view = m.View()
	if !strings.Contains(view, "provider_unavailable: no such model") {
		t.Fatalf("a typed failure must render inline:\n%s", view)
	}
	// a failure BEFORE any frame (a 409 busy, a transport error): the send's own error
	m.focus = focusComposer
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	_ = m.key(tea.KeyMsg{Type: tea.KeyEnter})
	m.Update(sendDoneMsg{session: m.selected, err: errors.New("409 conflict: the session is busy")})
	if m.sending || !strings.Contains(m.View(), "✗ 409 conflict: the session is busy") {
		t.Fatalf("a pre-stream failure must render inline:\n%s", m.View())
	}
	// a send that outlives a move to another thread never renders there
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("z")})
	_ = m.key(tea.KeyMsg{Type: tea.KeyEnter})
	m.focus = focusList
	m.cursor = 1
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})                                                                                  // open another thread mid-send
	m.Update(sendFramesMsg{session: "default", frames: []sse.Frame{frame("chat_delta", `{"kind":"content","text":"leak"}`)}}) // the send's session, not the open one
	m.Update(sendDoneMsg{session: "default", err: errors.New("boom")})
	if strings.Contains(m.View(), "leak") || strings.Contains(m.View(), "boom") || m.sending {
		t.Fatalf("the send's frames must not leak into another thread:\n%s", m.View())
	}
	// a stream error names its thread
	other := m.selected
	m.Update(streamErrMsg{id: other, err: errors.New("eof")})
	if m.status != "stream: eof" {
		t.Fatalf("status = %q", m.status)
	}
	// a stream error for a thread that is not open is ignored; the stream's end clears the live flag
	m.Update(streamErrMsg{id: "default", err: errors.New("ignored")})
	if m.status != "stream: eof" {
		t.Fatalf("a closed thread's error must be ignored: %q", m.status)
	}
	m.Update(framesMsg{id: other, done: true})
	if m.live || m.status != "stream ended" {
		t.Fatalf("live=%v status=%q", m.live, m.status)
	}
	// the warden-first order holds for three sessions in one ward
	m.Update(rosterMsg{list: &c.SessionList{Sessions: []c.SessionSummary{
		{Id: "a", Ward: sp("w")}, {Id: "W", Ward: sp("w"), IsWarden: true}, {Id: "b", Ward: sp("w")},
	}}})
	if ids := []string{m.rows[0].session.Id, m.rows[1].session.Id, m.rows[2].session.Id}; strings.Join(ids, ",") != "W,a,b" {
		t.Fatalf("warden-first must be stable: %v", ids)
	}
}

// The remaining marks and paths the G2 review named untested: --session,
// the alaya mark, Ctrl-C, the tool_call payload shape, repeated id-less
// deltas, a multi-row draft, and the trim's pending correction.
func TestMarksPathsAndTrim(t *testing.T) {
	m, _ := newModel(t)
	m.opts.Session = "ward-stock"
	m.Update(rosterMsg{list: m.api.(*fakeAPI).list})
	if m.selected != "ward-stock" || m.focus != focusThread {
		t.Fatalf("--session must open the thread: %q %v", m.selected, m.focus)
	}
	m.Update(framesMsg{id: "ward-stock", frames: []sse.Frame{
		frame("alaya_tool_invoked", `{"id":"c1","kind":"alaya_tool_invoked","text":"memory.search"}`),
		frame("tool_call", `{"id":"t1","kind":"tool_call","tool_call":{"tool":"ward.lint"}}`), // the stored payload shape
	}})
	view := m.View()
	if !strings.Contains(view, "◈ memory.search") || !strings.Contains(view, "⚙ ward.lint") {
		t.Fatalf("marks:\n%s", view)
	}
	if cmd := m.key(tea.KeyMsg{Type: tea.KeyCtrlC}); cmd == nil || !m.quitting {
		t.Fatal("ctrl+c must quit")
	}
	// identical id-less deltas are both kept; a multi-row delta stays one row
	m.pending = len(m.lines)
	m.lines = append(m.lines, line{mark: "▸"})
	m.applyFrame(frame("chat_delta", `{"kind":"content","text":"a\n"}`))
	m.applyFrame(frame("chat_delta", `{"kind":"content","text":"a\n"}`))
	if n := len(m.lines) - m.pending; n != 1 || m.lines[m.pending].text != "a ⏎ a ⏎ " {
		t.Fatalf("rows after the pending line: %d, text %q", n, m.lines[m.pending].text)
	}
	// a live frame after the draft is kept by the settle
	m.applyFrame(frame("agent_step", `{"id":"l1","kind":"agent_step","text":"after"}`))
	p := m.pending
	m.applyFrame(frame("chat_exchange", `{"messages":[{"role":"assistant","content":"settled"}]}`))
	if len(m.lines) != p+2 || m.lines[p].text != "settled" || m.lines[p+1].text != "after" || m.pending != -1 {
		t.Fatalf("the settle must replace only the draft: %+v", m.lines[p:])
	}
	// the trim corrects the pending index by the number dropped
	for i := 0; i < maxLines+10; i++ {
		m.lines = append(m.lines, line{mark: "·", text: "x"})
	}
	m.trim()
	m.pending = len(m.lines) - 1
	m.lines = append(m.lines[:m.pending], line{mark: "▸"})
	m.lines = append(m.lines, make([]line, 5)...)
	m.trim()
	if m.pending != maxLines-6 || m.lines[m.pending].mark != "▸" {
		t.Fatalf("pending after trim: %d (mark %q)", m.pending, m.lines[m.pending].mark)
	}
	// long text is cut on a rune boundary
	if r := []rune(firstLine(strings.Repeat("é", 401))); len(r) != 401 || r[len(r)-1] != '…' {
		t.Fatalf("firstLine must cut on a rune boundary: %d runes", len(r))
	}
}

// D-T1: the focus cycle; n creates research; q quits.
func TestFocusCycleNewResearchAndQuit(t *testing.T) {
	m, _ := newModel(t)
	m.Update(rosterMsg{list: m.api.(*fakeAPI).list})
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != focusThread {
		t.Fatalf("tab → thread (focus %v)", m.focus)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != focusComposer {
		t.Fatalf("tab → composer (focus %v)", m.focus)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != focusList {
		t.Fatalf("tab → list (focus %v)", m.focus)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.focus != focusComposer || m.draft != "" {
		t.Fatalf("shift+tab → composer (focus %v)", m.focus)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.focus != focusThread {
		t.Fatalf("esc → thread (focus %v)", m.focus)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if len(m.rows) != 5 {
		t.Fatal("n must issue a create Cmd (resolved by createdMsg)")
	}
	m.Update(createdMsg{sess: &c.Session{Id: "new-1", Type: "research", Status: "created"}})
	m.Update(rosterMsg{list: &c.SessionList{Sessions: append(m.api.(*fakeAPI).list.Sessions, c.SessionSummary{Id: "new-1", Type: "research", Status: "created"})}})
	if m.selected != "new-1" {
		t.Fatalf("the new session must be selected: %q", m.selected)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil {
		t.Fatal("q must quit (a QuitMsg Cmd)")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("q must produce a QuitMsg: %T", cmd())
	}
	// the help line names the keys; the focused pane is marked
	view := m.View()
	for _, s := range []string{"↑/↓ move", "Enter select", "Tab focus", "i compose", "n new research", "q quit"} {
		if !strings.Contains(view, s) {
			t.Errorf("help lacks %q", s)
		}
	}
}
