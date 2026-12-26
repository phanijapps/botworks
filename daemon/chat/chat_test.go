package chat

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

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/sysprompt"
	tools "zbot/shard/tools/core"
	"zbot/zh/domain" // the daemon is a composer: it may name a shard (rule 6.4)
	"zbot/zh/eventbus"
)

// fakeCompleter scripts completion responses.
type fakeCompleter struct {
	mu           sync.Mutex
	responses    []providers.ChatResponse
	errs         []error
	calls        int
	seenTools    []int // tools offered per call
	lastMessages []providers.ChatMessage
	allMessages  [][]providers.ChatMessage // every call's request (29: where the note is, and is not)
}

func (f *fakeCompleter) ChatCompletion(_ context.Context, _ providers.Provider, _, _ string, messages []providers.ChatMessage, defs []providers.ChatToolDef) (providers.ChatResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seenTools = append(f.seenTools, len(defs))
	f.lastMessages = messages
	f.allMessages = append(f.allMessages, messages)
	i := f.calls
	f.calls++
	if i < len(f.errs) && f.errs[i] != nil {
		return providers.ChatResponse{}, f.errs[i]
	}
	if i >= len(f.responses) {
		return providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: "done"}}, nil
	}
	return f.responses[i], nil
}

func toolCallResp(id, name, args string) providers.ChatResponse {
	r := providers.ChatResponse{FinishReason: "tool_calls"}
	r.Message.Role = "assistant"
	r.Message.ToolCalls = []providers.ChatToolCall{{ID: id, Type: "function"}}
	r.Message.ToolCalls[0].Function.Name = name
	r.Message.ToolCalls[0].Function.Arguments = args
	return r
}

func plainResp(content string) providers.ChatResponse {
	return providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: content}, FinishReason: "stop"}
}

var errProvider = &providers.Failure{Reason: providers.ReasonUnreachable, Err: fmt.Errorf("dial refused")}

func newService(t testing.TB, completer Completer) (*Service, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	bus := eventbus.New()
	lookup := func(name string) (providers.Provider, error) {
		return providers.Provider{Name: name, BaseURL: "http://fake.invalid/v1"}, nil
	}
	resolve := func(ctx context.Context, p providers.Provider) (string, error) { return "", nil }
	return New(st, lookup, resolve, completer, tools.BuiltinProvider{}, bus, nil), st
}

func TestSendPlainRoundTrip(t *testing.T) {
	fc := &fakeCompleter{responses: []providers.ChatResponse{plainResp("hello there")}}
	svc, st := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "hi", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if len(out.Rows) != 2 || out.Rows[0].Role != "user" || out.Rows[1].Content != "hello there" {
		t.Fatalf("rows: %+v", out.Rows)
	}
	if out.Rows[1].Provider != "ollama" || out.Rows[1].Model != "m1" {
		t.Fatalf("provenance: %+v", out.Rows[1])
	}
	if out.EndCursor != out.Rows[1].Seq {
		t.Fatalf("cursor: %d", out.EndCursor)
	}
	executions, err := st.SessionExecutions(DefaultSessionID)
	if err != nil || len(executions) != 1 || executions[0].Status != "completed" ||
		!executions[0].FinishedAt.Equal(out.Rows[1].CreatedAt) {
		t.Fatalf("saved reply did not complete the execution: %+v, %v", executions, err)
	}
	// Durable events: session rows surround the measured model call.
	events, _ := st.Events(DefaultSessionID, "", 100)
	if len(events) != 3 || events[0].Kind != "session" || events[1].Kind != "agent_step" || !strings.Contains(events[1].Payload, "engine: thinking · context") || events[2].Kind != "session" {
		t.Fatalf("events: %+v", events)
	}
}

func TestSyncEmptyQuickChatDoesNotOpenExecution(t *testing.T) {
	svc, st := newService(t, &fakeCompleter{})
	if _, _, _, err := svc.SyncIn(DefaultSessionID, 0, 10); err != nil {
		t.Fatal(err)
	}
	if executions, err := st.SessionExecutions(DefaultSessionID); err != nil || len(executions) != 0 {
		t.Fatalf("sync opened a quick chat execution: %+v, %v", executions, err)
	}
}

func TestSendOneToolRound(t *testing.T) {
	fc := &fakeCompleter{responses: []providers.ChatResponse{
		toolCallResp("c1", "clock.now", `{}`),
		plainResp("it is noon"),
	}}
	svc, st := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "time?", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	// user, intent, tool result, final = 4 rows.
	if len(out.Rows) != 4 {
		t.Fatalf("rows: %+v", out.Rows)
	}
	if out.Rows[1].ToolCalls == "" || out.Rows[2].Role != "tool" || out.Rows[2].ToolCallID != "c1" || out.Rows[2].ToolName != "clock.now" {
		t.Fatalf("tool rows: %+v", out.Rows[1:3])
	}
	if out.Rows[3].Content != "it is noon" {
		t.Fatalf("final: %+v", out.Rows[3])
	}
	events, _ := st.Events(DefaultSessionID, "", 100)
	kinds := map[string]int{}
	for _, e := range events {
		kinds[e.Kind]++
	}
	if kinds["session"] != 4 || kinds["tool_call"] != 1 {
		t.Fatalf("event kinds: %+v", kinds)
	}
	// Tool result row content is the executed clock value.
	if !strings.Contains(out.Rows[2].Content, "T") {
		t.Fatalf("clock output: %q", out.Rows[2].Content)
	}
}

func TestSendToolRoundCap(t *testing.T) {
	// Model requests tools forever; the final round offers none and the
	// scripted last response is a plain answer (script MaxToolRounds
	// tool rounds, then the answer).
	fc := &fakeCompleter{responses: []providers.ChatResponse{
		toolCallResp("c1", "echo", `{"text":"a"}`),
		toolCallResp("c2", "echo", `{"text":"b"}`),
		toolCallResp("c3", "echo", `{"text":"c"}`),
		toolCallResp("c4", "echo", `{"text":"d"}`),
		toolCallResp("c5", "echo", `{"text":"e"}`),
		toolCallResp("c6", "echo", `{"text":"f"}`),
		plainResp("stopped asking"),
	}}
	svc, _ := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "loop", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if fc.seenTools[len(fc.seenTools)-1] != 0 {
		t.Fatalf("final round must offer no tools: %v", fc.seenTools)
	}
	// 29: the note rides the final round's request — the only one
	for i, req := range fc.allMessages {
		has := false
		for _, m := range req {
			if strings.Contains(m.Content, "Tool rounds for this message") {
				has = true
			}
		}
		if has != (i == MaxToolRounds) {
			t.Fatalf("request %d: note present = %v", i, has)
		}
	}
	if out.Rows[len(out.Rows)-1].Content != "stopped asking" {
		t.Fatalf("final: %+v", out.Rows[len(out.Rows)-1])
	}
}

func TestSendProviderFailureKeepsUserRow(t *testing.T) {
	fc := &fakeCompleter{errs: []error{errProvider}}
	svc, st := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "hello?", "ollama", "m1")
	if out.Err == nil {
		t.Fatal("want typed failure")
	}
	if providers.ReasonOf(out.Err) != providers.ReasonUnreachable {
		t.Fatalf("reason: %v", out.Err)
	}
	if len(out.Rows) != 1 || out.Rows[0].Role != "user" {
		t.Fatalf("user row must persist: %+v", out.Rows)
	}
	if out.EndCursor != out.Rows[0].Seq {
		t.Fatalf("failure cursor: %d", out.EndCursor)
	}
	rows, _ := st.Replay(DefaultSessionID, 0, 100)
	if len(rows) != 1 {
		t.Fatalf("transcript: %+v", rows)
	}
	// The root row EnsureSession reopened as 'running' is CLOSED by the
	// failed exchange: nothing else would ever close it, and it read as a
	// live run forever (2026-12-01 — the orphan class).
	if status, _, _ := st.ExecutionResult("exec-root-" + DefaultSessionID); status != "interrupted" {
		t.Fatalf("root execution must be closed as interrupted after a failed exchange, got %q", status)
	}
}

func TestSendFailureAfterToolRoundKeepsCommittedRows(t *testing.T) {
	fc := &fakeCompleter{
		responses: []providers.ChatResponse{toolCallResp("c1", "echo", `{"text":"x"}`)},
		errs:      []error{nil, errProvider},
	}
	svc, st := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "try tools then fail", "ollama", "m1")
	if out.Err == nil {
		t.Fatal("want failure")
	}
	// user + intent + tool row committed; no final assistant row.
	if len(out.Rows) != 3 {
		t.Fatalf("rows: %+v", out.Rows)
	}
	all, _ := st.Replay(DefaultSessionID, 0, 100)
	if len(all) != 3 || all[2].Role == "assistant" && all[2].ToolCalls == "" {
		t.Fatalf("committed rows: %+v", all)
	}
}

func TestSendUnknownToolModelSeesError(t *testing.T) {
	fc := &fakeCompleter{responses: []providers.ChatResponse{
		toolCallResp("c1", "does-not-exist", `{}`),
		plainResp("handled"),
	}}
	svc, _ := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "?", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if !strings.Contains(out.Rows[2].Content, "unknown tool") {
		t.Fatalf("model-visible error: %+v", out.Rows[2])
	}
}

func TestSendSerializedTwoClients(t *testing.T) {
	fc := &fakeCompleter{responses: []providers.ChatResponse{plainResp("a"), plainResp("b")}}
	svc, st := newService(t, fc)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out := svc.SendIn(context.Background(), DefaultSessionID, fmt.Sprintf("q%d", i), "ollama", "m1")
			if out.Err != nil {
				t.Error(out.Err)
			}
		}(i)
	}
	wg.Wait()
	rows, _ := st.Replay(DefaultSessionID, 0, 100)
	// 4 rows: two complete exchanges, user/assistant adjacent — never
	// interleaved (user,user,assistant,assistant).
	if len(rows) != 4 {
		t.Fatalf("rows: %+v", rows)
	}
	if rows[0].Role == rows[1].Role {
		t.Fatalf("exchanges interleaved: %+v", rows)
	}
	if rows[2].Role == rows[3].Role {
		t.Fatalf("exchanges interleaved: %+v", rows)
	}
}

func TestSyncPagination(t *testing.T) {
	fc := &fakeCompleter{}
	for i := 0; i < 3; i++ {
		fc.responses = append(fc.responses, plainResp(fmt.Sprintf("r%d", i)))
	}
	svc, _ := newService(t, fc)
	for i := 0; i < 3; i++ {
		if out := svc.SendIn(context.Background(), DefaultSessionID, fmt.Sprintf("q%d", i), "ollama", "m"); out.Err != nil {
			t.Fatal(out.Err)
		}
	}
	rows, next, truncated, err := svc.SyncIn(DefaultSessionID, 0, 3)
	if err != nil || len(rows) != 3 || !truncated || next != 3 {
		t.Fatalf("page1: rows=%d next=%d trunc=%v err=%v", len(rows), next, truncated, err)
	}
	rows, next, truncated, _ = svc.SyncIn(DefaultSessionID, next, 100)
	if len(rows) != 3 || truncated || next != 6 {
		t.Fatalf("page2: rows=%d next=%d trunc=%v", len(rows), next, truncated)
	}
}

func TestNeedsCompactionSurfaces(t *testing.T) {
	fc := &fakeCompleter{}
	for i := 0; i < 5; i++ {
		fc.responses = append(fc.responses, plainResp("r"))
	}
	svc, _ := newService(t, fc)
	for i := 0; i < 5; i++ {
		if out := svc.SendIn(context.Background(), DefaultSessionID, "q", "ollama", "m"); out.Err != nil {
			t.Fatal(out.Err)
		}
	}
	hw, err := svc.store.HistoryWindow(t.Context(), DefaultSessionID, "", 5)
	if err != nil {
		t.Fatal(err)
	}
	// 10 rows > bound 5 — but the service sends with bound 200, so this
	// asserts the store signal the service would forward at its bound.
	if !hw.NeedsCompaction {
		t.Fatal("store must signal compaction over bound")
	}
	var _ = json.Marshal
}

// A broken composed persona FAILS the chat exchange before the model
// call (phase-3 gate: chat never runs persona-less); a working persona
// rides as the first system message, ahead of any compaction summary.
func TestChatPersona(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	fc := &fakeCompleter{}
	svc := New(st, func(string) (providers.Provider, error) { return providers.Provider{Name: "p"}, nil },
		func(context.Context, providers.Provider) (string, error) { return "tok", nil },
		fc, tools.BuiltinProvider{}, nil, nil)
	svc.SetPromptComposer(func(context.Context, string) (ComposedPrompt, error) {
		return ComposedPrompt{}, errors.New("role missing")
	})
	if out := svc.SendIn(context.Background(), DefaultSessionID, "hi", "p", "m"); out.Err == nil || !strings.Contains(out.Err.Error(), "role missing") {
		t.Fatalf("broken persona must fail the exchange: %+v", out.Err)
	}
	svc.SetPromptComposer(func(context.Context, string) (ComposedPrompt, error) {
		return ComposedPrompt{System: "## Role\n\nI am Karta."}, nil
	})
	if out := svc.SendIn(context.Background(), DefaultSessionID, "hi", "p", "m"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if len(fc.lastMessages) == 0 || fc.lastMessages[0].Role != "system" || !strings.Contains(fc.lastMessages[0].Content, "I am Karta.") {
		t.Fatalf("persona must lead the messages: %+v", fc.lastMessages)
	}
}

// The ward tool plane mounts on chat exchanges, and the Active Ward
// section composes onto the prompt once a ward is entered (the chat IS
// the research surface — operator direction).
func TestChatWardPlane(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	fc := &fakeCompleter{}
	svc := New(st, func(string) (providers.Provider, error) { return providers.Provider{Name: "p"}, nil },
		func(context.Context, providers.Provider) (string, error) { return "tok", nil },
		fc, tools.BuiltinProvider{}, nil, nil)

	svc.SetExtraTools(func() []domain.Tool {
		return []domain.Tool{stubTool{name: "wards"}, stubTool{name: "ward_use"}}
	})
	svc.SetPromptComposer(func(context.Context, string) (ComposedPrompt, error) {
		return ComposedPrompt{System: "## Role\n\nI am Karta."}, nil
	})
	svc.SetActiveWard(func() string { return "" }) // no ward yet

	if out := svc.SendIn(context.Background(), DefaultSessionID, "what wards exist", "p", "m"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if len(fc.seenTools) == 0 || fc.seenTools[0] < 2 {
		t.Fatalf("ward tools not offered: %v", fc.seenTools)
	}
	// First system message: persona, no Active Ward.
	if !strings.Contains(fc.lastMessages[0].Content, "I am Karta.") || strings.Contains(fc.lastMessages[0].Content, "Active Ward") {
		t.Fatalf("prompt: %.120s", fc.lastMessages[0].Content)
	}

	// A ward becomes active → the section composes after the persona.
	svc.SetActiveWard(func() string { return "## Active Ward\n\nstock-analysis" })
	if out := svc.SendIn(context.Background(), DefaultSessionID, "continue", "p", "m"); out.Err != nil {
		t.Fatalf("send 2: %v", out.Err)
	}
	if !strings.Contains(fc.lastMessages[0].Content, "## Active Ward") || !strings.Contains(fc.lastMessages[0].Content, "stock-analysis") {
		t.Fatalf("active ward missing: %.200s", fc.lastMessages[0].Content)
	}
}

// stubTool is a named no-op tool for inventory assertions.
type stubTool struct{ name string }

func (s stubTool) Def() domain.Def                            { return domain.Def{Name: s.name, Description: "stub"} }
func (s stubTool) Exec(context.Context, string) domain.Result { return domain.Result{Output: "ok"} }

// TestSessionRouting (add-chat-modes 2.1): the session's TYPE routes
// the exchange — chat sessions run the lean exchange, research
// sessions run the wired research path (the engine pipeline), unknown
// ids fail typed, and the default session is created on first use.
func TestSessionRouting(t *testing.T) {
	t.Run("chat routes lean", func(t *testing.T) {
		fc := &fakeCompleter{responses: []providers.ChatResponse{plainResp("lean reply")}}
		svc, st := newService(t, fc)
		called := false
		svc.SetResearchPath(func(ctx context.Context, sessionID, text, providerName, model string) SendOutcome {
			called = true
			return SendOutcome{}
		})
		out := svc.SendIn(context.Background(), DefaultSessionID, "hi", "p", "m")
		if out.Err != nil || called {
			t.Fatalf("lean route: err=%v researchCalled=%v", out.Err, called)
		}
		if len(out.Rows) != 2 || out.Rows[1].Content != "lean reply" {
			t.Fatalf("rows: %+v", out.Rows)
		}
		sess, err := st.Session(DefaultSessionID)
		if err != nil || sess == nil || sess.Type != "chat" {
			t.Fatalf("default session: %v %+v", err, sess)
		}
	})
	t.Run("research routes the engine path", func(t *testing.T) {
		fc := &fakeCompleter{responses: []providers.ChatResponse{plainResp("should not run")}}
		svc, st := newService(t, fc)
		if _, err := st.EnsureSession("research-1", "research"); err != nil {
			t.Fatal(err)
		}
		gotSession := ""
		svc.SetResearchPath(func(ctx context.Context, sessionID, text, providerName, model string) SendOutcome {
			gotSession = sessionID
			return SendOutcome{Rows: []store.Message{{ID: "x", SessionID: sessionID, Seq: 1, Role: "assistant", Content: "engine ran"}}}
		})
		out := svc.SendIn(context.Background(), "research-1", "deep question", "p", "m")
		if out.Err != nil {
			t.Fatalf("research route: %v", out.Err)
		}
		if gotSession != "research-1" {
			t.Fatalf("research path session: %q", gotSession)
		}
		if len(out.Rows) != 1 || out.Rows[0].Content != "engine ran" {
			t.Fatalf("rows: %+v", out.Rows)
		}
	})
	t.Run("research without wiring falls back lean", func(t *testing.T) {
		fc := &fakeCompleter{responses: []providers.ChatResponse{plainResp("lean fallback")}}
		svc, st := newService(t, fc)
		if _, err := st.EnsureSession("research-2", "research"); err != nil {
			t.Fatal(err)
		}
		out := svc.SendIn(context.Background(), "research-2", "q", "p", "m")
		if out.Err != nil {
			t.Fatalf("fallback: %v", out.Err)
		}
		if out.Rows[1].Content != "lean fallback" {
			t.Fatalf("rows: %+v", out.Rows)
		}
	})
	t.Run("unknown session fails typed", func(t *testing.T) {
		fc := &fakeCompleter{}
		svc, _ := newService(t, fc)
		out := svc.SendIn(context.Background(), "nope", "hi", "p", "m")
		if !errors.Is(out.Err, ErrUnknownSession) {
			t.Fatalf("want ErrUnknownSession, got %v", out.Err)
		}
	})
	t.Run("streaming routes research as a unit", func(t *testing.T) {
		fc := &fakeCompleter{}
		svc, st := newService(t, fc)
		if _, err := st.EnsureSession("research-3", "research"); err != nil {
			t.Fatal(err)
		}
		svc.SetResearchPath(func(ctx context.Context, sessionID, text, providerName, model string) SendOutcome {
			return SendOutcome{Rows: []store.Message{{ID: "y", SessionID: sessionID, Seq: 1, Role: "assistant", Content: "unit"}}}
		})
		var deltas int
		out := svc.SendStreamIn(context.Background(), "research-3", "q", "p", "m", func(Delta) { deltas++ })
		if out.Err != nil || deltas != 0 {
			t.Fatalf("unit completion: err=%v deltas=%d", out.Err, deltas)
		}
	})
}

// TestQuickChatKindOneSystemMessage (27, S0): the exchange's system
// message is the quick_chat kind with the role first — and, since S0, the
// recall is NOT inside it: the composer returns the recall apart, and it
// rides the request's message for the turn. One system message per exchange.
func TestQuickChatKindOneSystemMessage(t *testing.T) {
	fc := &fakeCompleter{responses: []providers.ChatResponse{plainResp("ok")}}
	svc, _ := newService(t, fc)
	kinds := filepath.Join(t.TempDir(), "kinds")
	if err := os.MkdirAll(kinds, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kinds, "quick_chat.yaml"), []byte("- role!: role\n- soul: soul\n- method: method\n- context: $recall\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snap := func() registry.Snapshot {
		return registry.Snapshot{Prompts: map[string]registry.Prompt{
			"role":   {Name: "role", Raw: "# Role\n\nI am Karta."},
			"soul":   {Name: "soul", Raw: "Short sentences."},
			"method": {Name: "method", Raw: "Print the fact, not the document."},
		}}
	}
	r := sysprompt.NewRenderer(kinds, snap, nil)
	hits := []string{"user prefers concise answers", "user is in Bangalore"}
	svc.SetPromptComposer(func(ctx context.Context, text string) (ComposedPrompt, error) {
		kind, err := r.PinSplitter("quick_chat")
		if err != nil {
			return ComposedPrompt{}, err
		}
		system, turn, err := kind.Split(sysprompt.Inputs{"recall": func() (string, error) { return sysprompt.RecallBody(hits), nil }}, "recall")
		return ComposedPrompt{System: system, Turn: turn}, err
	})
	if out := svc.SendIn(context.Background(), DefaultSessionID, "hi", "p", "m"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	var system []providers.ChatMessage
	for _, m := range fc.lastMessages {
		if m.Role == "system" {
			system = append(system, m)
		}
	}
	if len(system) != 1 {
		t.Fatalf("one system message per exchange, got %d: %+v", len(system), system)
	}
	got := system[0].Content
	last := -1
	for _, want := range []string{"<role>\n# Role\n\nI am Karta.\n</role>", "<soul>", "<method>"} {
		i := strings.Index(got, want)
		if i < 0 || i < last {
			t.Fatalf("%q missing or out of order in the system message:\n%s", want, got)
		}
		last = i
	}
	if strings.Contains(got, "<context>") || strings.Contains(got, "Bangalore") {
		t.Fatalf("the recall must not be in the system message (S0):\n%s", got)
	}
	if strings.Contains(got, "## ") {
		t.Fatalf("no markdown section headings in the kind:\n%s", got)
	}
	// the recall rides the turn: the request's last message, before the text
	turn := fc.lastMessages[len(fc.lastMessages)-1]
	if turn.Role != "user" || !strings.HasPrefix(turn.Content, "<context>\n") || !strings.HasSuffix(turn.Content, "\n</context>\n\nhi") {
		t.Fatalf("the recall must open the turn's message, the text after it:\n%+v", turn)
	}
	// an empty recall skips the section and leaves the turn bare; a broken
	// kind fails the exchange
	hits = nil
	if out := svc.SendIn(context.Background(), DefaultSessionID, "and now?", "p", "m"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if n := len(fc.lastMessages); fc.lastMessages[n-1].Content != "and now?" {
		t.Fatalf("an empty recall must leave the turn bare — the person's text alone:\n%+v", fc.lastMessages[n-1])
	}
	svc.SetPromptComposer(func(ctx context.Context, text string) (ComposedPrompt, error) {
		kind, err := r.PinSplitter("research") // no such kind under this directory
		if err != nil {
			return ComposedPrompt{}, err
		}
		system, turn, err := kind.Split(nil, "recall")
		return ComposedPrompt{System: system, Turn: turn}, err
	})
	if out := svc.SendIn(context.Background(), DefaultSessionID, "hi", "p", "m"); out.Err == nil {
		t.Fatal("a broken kind must fail the exchange")
	}
	// a kind that renders nothing: the exchange must not run without a
	// system prompt
	svc.SetPromptComposer(func(context.Context, string) (ComposedPrompt, error) { return ComposedPrompt{System: "  "}, nil })
	if out := svc.SendIn(context.Background(), DefaultSessionID, "hi", "p", "m"); out.Err == nil || !strings.Contains(out.Err.Error(), "rendered nothing") {
		t.Fatalf("a prompt that renders nothing must fail the exchange: %+v", out.Err)
	}
}

// TestResearchSessionBusyGuard (gate fix): one live engine run per
// research session — an overlapping send fails typed ErrSessionBusy
// instead of interleaving transcripts; the guard releases when the
// run drains.
func TestResearchSessionBusyGuard(t *testing.T) {
	fc := &fakeCompleter{}
	svc, st := newService(t, fc)
	if _, err := st.EnsureSession("research-busy", "research"); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	started := make(chan struct{})
	done := make(chan struct{})
	svc.SetResearchPath(func(ctx context.Context, sessionID, text, providerName, model string) SendOutcome {
		close(started)
		<-release
		return SendOutcome{Rows: []store.Message{{ID: "x", SessionID: sessionID, Seq: 1, Role: "assistant", Content: "done"}}}
	})
	go func() {
		defer close(done)
		out := svc.SendIn(context.Background(), "research-busy", "first", "p", "m")
		if out.Err != nil {
			t.Errorf("first send: %v", out.Err)
		}
	}()
	<-started
	// Overlapping sends (sync and streaming) fail typed while the run is live.
	for _, send := range []func() SendOutcome{
		func() SendOutcome { return svc.SendIn(context.Background(), "research-busy", "second", "p", "m") },
		func() SendOutcome {
			return svc.SendStreamIn(context.Background(), "research-busy", "second", "p", "m", nil)
		},
	} {
		out := send()
		if !errors.Is(out.Err, ErrSessionBusy) {
			t.Fatalf("want ErrSessionBusy, got %v", out.Err)
		}
	}
	// A different session is unaffected (swap to an immediate path so
	// the probe does not block on the first run's release).
	svc.SetResearchPath(func(ctx context.Context, sessionID, text, providerName, model string) SendOutcome {
		return SendOutcome{Rows: []store.Message{{ID: "z", SessionID: sessionID, Seq: 1, Role: "assistant", Content: "other"}}}
	})
	if _, err := st.EnsureSession("research-other", "research"); err != nil {
		t.Fatal(err)
	}
	out := svc.SendIn(context.Background(), "research-other", "q", "p", "m")
	if errors.Is(out.Err, ErrSessionBusy) || out.Err != nil {
		t.Fatalf("busy leaked across sessions: %v", out.Err)
	}
	close(release)
	<-done // the first run drained and released the guard
	// The guard released: a new send in the first session routes again.
	out = svc.SendIn(context.Background(), "research-busy", "third", "p", "m")
	if out.Err != nil || len(out.Rows) != 1 || out.Rows[0].Content != "other" {
		t.Fatalf("after release: %+v (%v)", out.Rows, out.Err)
	}
}

// TestChatToolPlaneIsWardAndMCPOnly (operator direction): the lean
// exchange's offered tools come from the EXTRA plane (ward + MCP
// wired by the daemon) — the BASE provider (clock/echo/alaya) is
// empty on quick chat.
func TestChatToolPlaneIsWardAndMCPOnly(t *testing.T) {
	fc := &fakeCompleter{responses: []providers.ChatResponse{plainResp("ok")}}
	// Mirror the daemon wiring: an EMPTY base plane (no clock/echo/
	// alaya on quick chat) + the extra plane.
	st, err := store.Open(filepath.Join(t.TempDir(), "plane.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	lookup := func(name string) (providers.Provider, error) {
		return providers.Provider{Name: name, BaseURL: "http://fake.invalid/v1"}, nil
	}
	resolve := func(ctx context.Context, p providers.Provider) (string, error) { return "", nil }
	svc := New(st, lookup, resolve, fc, emptyBase{}, eventbus.New(), nil)
	mounted := []string{"ward_use", "read", "write", "shell", "mcp_ddg_search"}
	svc.SetExtraTools(func() []domain.Tool {
		var out []domain.Tool
		for _, n := range mounted {
			out = append(out, stubTool{n})
		}
		return out
	})
	out := svc.SendIn(context.Background(), DefaultSessionID, "hi", "p", "m")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	// The base plane offered nothing: the only tool defs the model saw
	// are the extra-plane ones (count = len(mounted), not +clock/echo).
	if len(fc.seenTools) == 0 || fc.seenTools[0] != len(mounted) {
		t.Fatalf("quick chat must offer exactly the ward+MCP plane (%d), got %v", len(mounted), fc.seenTools)
	}
}

// emptyBase offers nothing (the daemon's quick-chat base plane).
type emptyBase struct{}

func (emptyBase) Tools() []domain.Tool { return nil }

// TestChatWindowSkipsScriptRows (20): a tool row a script made through a
// run's bridge (`script:<n>`) is never replayed to the chat model as an
// orphan tool message.
func TestChatWindowSkipsScriptRows(t *testing.T) {
	fc := &fakeCompleter{responses: []providers.ChatResponse{plainResp("ok")}}
	svc, _ := newService(t, fc)
	svc.SetPromptComposer(func(context.Context, string) (ComposedPrompt, error) {
		return ComposedPrompt{System: "<role>Karta.</role>"}, nil
	})
	sid := DefaultSessionID
	if _, err := svc.store.EnsureSession(sid, "chat"); err != nil {
		t.Fatal(err)
	}
	for _, m := range []store.Message{
		{ID: "m1", SessionID: sid, ExecutionID: "exec-root-" + sid, Role: "user", Content: "earlier"},
		{ID: "m2", SessionID: sid, ExecutionID: "exec-root-" + sid, Role: "assistant", Content: "", ToolCalls: `[{"id":"c1","type":"function","function":{"name":"bash","arguments":"{}"}}]`},
		{ID: "m3", SessionID: sid, ExecutionID: "exec-root-" + sid, Role: "tool", ToolCallID: "c1", ToolName: "shell", Content: "the script's output"},
		{ID: "m4", SessionID: sid, ExecutionID: "exec-root-" + sid, Role: "tool", ToolCallID: "script:1", ToolName: "memory_recall", Content: `{"items":[{"record":{"content":"INNER-SECRET"}}]}`},
		{ID: "m5", SessionID: sid, ExecutionID: "exec-root-" + sid, Role: "assistant", Content: "done earlier"},
	} {
		if _, err := svc.store.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	if out := svc.SendIn(context.Background(), sid, "hi", "p", "m"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	for _, m := range fc.lastMessages {
		if m.Role == "tool" && (m.ToolCallID == "script:1" || strings.Contains(m.Content, "INNER-SECRET")) {
			t.Fatalf("a script row reached the chat model: %+v", m)
		}
	}
	var sawShell bool
	for _, m := range fc.lastMessages {
		if m.Role == "tool" && m.ToolCallID == "c1" {
			sawShell = true
		}
	}
	if !sawShell {
		t.Fatal("the shell step's own row must still be replayed (paired with its call)")
	}
}

// sixToolRounds scripts the cap: a tool call on every offered round.
func sixToolRounds() []providers.ChatResponse {
	var rs []providers.ChatResponse
	for _, id := range []string{"c1", "c2", "c3", "c4", "c5", "c6"} {
		rs = append(rs, toolCallResp(id, "echo", `{"text":"x"}`))
	}
	return rs
}

// TestSendFinalRoundToolCallStillAnswers (29): a model that calls a tool
// on the final round — none are offered — is told once, and its next text
// is the answer. The send never fails there: the rounds' rows are already
// the person's, and a failed send left them as a ghost run with an error
// toast ("chat: tool rounds exhausted").
func TestSendFinalRoundToolCallStillAnswers(t *testing.T) {
	fc := &fakeCompleter{responses: append(sixToolRounds(),
		toolCallResp("c7", "echo", `{"text":"y"}`), // the final round, no tools offered
		plainResp("from what I gathered: 42"),
	)}
	svc, st := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "dig", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	last := out.Rows[len(out.Rows)-1]
	if last.Role != "assistant" || last.ToolCalls != "" || last.Content != "from what I gathered: 42" {
		t.Fatalf("the send must end with the answer: %+v", last)
	}
	// the note is on every final-round request — the first one and the retry —
	// and on none before the cap; only the retry carries the dropped pair
	for i, req := range fc.allMessages {
		notes := 0
		for _, m := range req {
			if strings.Contains(m.Content, "Tool rounds for this message") {
				notes++
			}
		}
		if i < MaxToolRounds && notes != 0 {
			t.Fatalf("call %d (before the cap) carries %d notes", i, notes)
		}
		if i >= MaxToolRounds && notes != 1 {
			t.Fatalf("final-round request %d carries %d notes, want 1", i, notes)
		}
		if i == MaxToolRounds && strings.Contains(req[len(req)-1].Content, "answer in text") {
			t.Fatalf("the first final-round request carries a dropped pair before there was one")
		}
	}
	// the refused call is neither executed nor stored: no intent without a result
	for _, r := range out.Rows {
		if r.ToolCallID == "c7" || strings.Contains(r.ToolCalls, `"c7"`) {
			t.Fatalf("the final round's tool call leaked into the transcript: %+v", r)
		}
	}
	if n := len(out.Rows); n != 1+2*MaxToolRounds+1 {
		t.Fatalf("rows = %d, want user + %d rounds + the answer", n, MaxToolRounds)
	}
	// exactly the cap's rounds plus the final round and one retry, the last
	// two offering no tools
	if len(fc.seenTools) != MaxToolRounds+2 {
		t.Fatalf("calls = %d, want %d", len(fc.seenTools), MaxToolRounds+2)
	}
	if got := fc.seenTools[len(fc.seenTools)-2:]; got[0] != 0 || got[1] != 0 {
		t.Fatalf("tools offered on the final round: %v", fc.seenTools)
	}
	// the note leads the request (merged into the system prompt, or a
	// leading system message), exactly once
	notes := 0
	for i, m := range fc.lastMessages {
		if strings.Contains(m.Content, "Tool rounds for this message") {
			notes++
			if i != 0 || m.Role != "system" {
				t.Fatalf("the note must be the leading system message, got position %d role %q", i, m.Role)
			}
		}
	}
	if notes != 1 {
		t.Fatalf("the retry carries %d notes, want 1", notes)
	}
	// the retry shows the model its dropped call, answered: a well-formed pair
	pairs := 0
	for i, m := range fc.lastMessages {
		if m.Role == "assistant" && len(m.ToolCalls) > 0 && m.ToolCalls[0].ID == "c7" {
			if next := fc.lastMessages[i+1]; next.Role != "tool" || next.ToolCallID != "c7" || !strings.Contains(next.Content, "answer in text") {
				t.Fatalf("the dropped call is not answered in the retry: %+v", next)
			}
			pairs++
		}
	}
	if pairs != 1 {
		t.Fatalf("the retry carries %d dropped calls, want 1", pairs)
	}
	rows, _ := st.Replay(DefaultSessionID, 0, 100)
	if len(rows) != len(out.Rows) {
		t.Fatalf("the note or the refused call was stored: %d rows, want %d", len(rows), len(out.Rows))
	}
	for _, r := range rows {
		if strings.Contains(r.Content, "Tool rounds for this message") {
			t.Fatalf("the note is request-only, not a transcript row: %+v", r)
		}
	}
}

// TestSendFinalRoundSpentAnswer (29): a model that still calls a tool
// after the note gets the spent answer — an honest row, not a failed send.
func TestSendFinalRoundSpentAnswer(t *testing.T) {
	fc := &fakeCompleter{responses: append(sixToolRounds(),
		toolCallResp("c7", "echo", `{"text":"y"}`),
		toolCallResp("c8", "echo", `{"text":"z"}`), // after the note: still a tool call, no text
	)}
	svc, st := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "dig", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	last := out.Rows[len(out.Rows)-1]
	if last.Role != "assistant" || last.ToolCalls != "" || last.Content != roundsSpentAnswer {
		t.Fatalf("the send must end with the spent answer: %+v", last)
	}
	if len(fc.seenTools) != MaxToolRounds+2 {
		t.Fatalf("calls = %d, want %d tool rounds + the final round + one retry", len(fc.seenTools), MaxToolRounds)
	}
	rows, _ := st.Replay(DefaultSessionID, 0, 100)
	for _, row := range rows {
		if row.ToolCallID == "c7" || row.ToolCallID == "c8" || strings.Contains(row.ToolCalls, `"c7"`) || strings.Contains(row.ToolCalls, `"c8"`) {
			t.Fatalf("an unexecuted call reached the transcript: %+v", row)
		}
	}
}

// TestSendFinalRoundTextWithTheCallIsNotTheAnswer (29): text that rides
// along a final-round tool call is a preamble, not the answer — the note
// comes first.
func TestSendFinalRoundTextWithTheCallIsNotTheAnswer(t *testing.T) {
	preamble := toolCallResp("c7", "echo", `{"text":"y"}`)
	preamble.Message.Content = "Let me check one more thing."
	fc := &fakeCompleter{responses: append(sixToolRounds(), preamble, plainResp("the answer"))}
	svc, _ := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "dig", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if last := out.Rows[len(out.Rows)-1]; last.Content != "the answer" {
		t.Fatalf("a preamble became the answer: %+v", last)
	}
}

// TestSendFinalRoundCallWithStopReasonIsTold (29, reviewer round 1): a
// final-round tool call that the provider marks finished ("stop") is
// still a call — the model is told once more, not handed the preamble.
func TestSendFinalRoundCallWithStopReasonIsTold(t *testing.T) {
	stray := toolCallResp("c7", "echo", `{"text":"y"}`)
	stray.FinishReason = "stop"
	stray.Message.Content = "Checking one more thing."
	fc := &fakeCompleter{responses: append(sixToolRounds(), stray, plainResp("the answer"))}
	svc, _ := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "dig", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if last := out.Rows[len(out.Rows)-1]; last.Content != "the answer" || last.ToolCalls != "" {
		t.Fatalf("a stray call with finish_reason stop became the answer: %+v", last)
	}
	if len(fc.seenTools) != MaxToolRounds+2 {
		t.Fatalf("calls = %d, want %d", len(fc.seenTools), MaxToolRounds+2)
	}
}

// TestSendFinalRoundTextAfterTheNoteIsTheAnswer (29, reviewer round 1):
// after the note, text that rides one more call is the answer.
func TestSendFinalRoundTextAfterTheNoteIsTheAnswer(t *testing.T) {
	last := toolCallResp("c8", "echo", `{"text":"z"}`)
	last.Message.Content = "That is all I have: 3 entries."
	fc := &fakeCompleter{responses: append(sixToolRounds(),
		toolCallResp("c7", "echo", `{"text":"y"}`), last)}
	svc, _ := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "dig", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if n := len(out.Rows); n != 1+2*MaxToolRounds+1 {
		t.Fatalf("rows = %d, want the rounds + the answer", n)
	}
	if got := out.Rows[len(out.Rows)-1]; got.Role != "assistant" || got.Content != "That is all I have: 3 entries." || got.ToolCalls != "" {
		t.Fatalf("the text riding the call must be the answer: %+v", got)
	}
}

// TestSendFinalRoundProviderFailureKeepsRows (29, reviewer round 1): a
// provider failure on the final round is the unchanged typed failure —
// the rounds' rows stay, no answer row.
func TestSendFinalRoundProviderFailureKeepsRows(t *testing.T) {
	fc := &fakeCompleter{responses: append(sixToolRounds(), toolCallResp("c7", "echo", `{"text":"y"}`))}
	fc.errs = make([]error, len(fc.responses)+1)
	fc.errs[len(fc.errs)-1] = errProvider // the retry
	svc, st := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "dig", "ollama", "m1")
	if out.Err == nil || providers.ReasonOf(out.Err) != providers.ReasonUnreachable {
		t.Fatalf("want the typed failure, got %v", out.Err)
	}
	rows, _ := st.Replay(DefaultSessionID, 0, 100)
	if len(rows) != 1+2*MaxToolRounds {
		t.Fatalf("rows = %d, want the user row and the committed rounds", len(rows))
	}
	if rows[len(rows)-1].Role == "assistant" && rows[len(rows)-1].ToolCalls == "" {
		t.Fatalf("no answer row on failure: %+v", rows[len(rows)-1])
	}
}

// TestSendFinalRoundUsageRidesTheAnswer (29, reviewer round 1): the
// answer row carries the usage of every call behind it, the dropped one
// included.
func TestSendFinalRoundUsageRidesTheAnswer(t *testing.T) {
	script := append(sixToolRounds(), toolCallResp("c7", "echo", `{"text":"y"}`), plainResp("done"))
	for i := range script {
		script[i].Usage = providers.ChatUsage{PromptTokens: int64(100 + i), CompletionTokens: int64(10 + i)}
	}
	fc := &fakeCompleter{responses: script}
	svc, _ := newService(t, fc)
	out := svc.SendIn(context.Background(), DefaultSessionID, "dig", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	last := out.Rows[len(out.Rows)-1]
	var wantP, wantC int64
	for _, r := range script {
		wantP += r.Usage.PromptTokens
		wantC += r.Usage.CompletionTokens
	}
	if !last.PromptTokens.Valid || last.PromptTokens.Int64 != wantP || !last.CompletionTokens.Valid || last.CompletionTokens.Int64 != wantC {
		t.Fatalf("usage = %v/%v, want %d/%d", last.PromptTokens, last.CompletionTokens, wantP, wantC)
	}
}

// TestWithNote (29, reviewer round 2): both shapes — a request with a
// leading system prompt gets the note as its last lines, the prompt
// itself untouched; a request without one gets a leading system message.
func TestWithNote(t *testing.T) {
	req := []providers.ChatMessage{{Role: "system", Content: "You are Karta."}, {Role: "user", Content: "hi"}}
	got := withNote(req, finalRoundNote)
	if len(got) != 2 || got[0].Role != "system" || got[0].Content != "You are Karta.\n\n"+finalRoundNote || got[1].Content != "hi" {
		t.Fatalf("merged note: %+v", got)
	}
	if req[0].Content != "You are Karta." {
		t.Fatalf("the caller's prompt was mutated: %q", req[0].Content)
	}
	plain := []providers.ChatMessage{{Role: "user", Content: "hi"}}
	got = withNote(plain, finalRoundNote)
	if len(got) != 2 || got[0].Role != "system" || got[0].Content != finalRoundNote || got[1].Content != "hi" {
		t.Fatalf("leading note: %+v", got)
	}
	if len(plain) != 1 || plain[0].Content != "hi" || plain[0].Role != "user" {
		t.Fatalf("the caller's request was mutated: %+v", plain)
	}
}
