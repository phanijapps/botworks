package boot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zbot/daemon/chat"
	"zbot/engine/einohand"
	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
	"zbot/zh/progress"
)

type turnCase struct {
	name              string
	chat              bool
	tools, history    int
	failure, cancel   bool
	stream, retry     bool
	size              int
	repeat            bool
	failures, stallAt int
	alternate         bool
	target            int
	readBatch         bool
	rootPrep          *einohand.RootPrep
}

var turnCases = []turnCase{
	{name: "plain", chat: true},
	{name: "stream", chat: true, stream: true},
	{name: "chat_retry", chat: true, tools: 6, retry: true},
	{name: "agent"},
	{name: "one", tools: 1},
	{name: "many", tools: 4},
	{name: "large", tools: 1},
	{name: "history", history: 1000},
	{name: "chat_history", chat: true, history: 1000},
	{name: "loop", tools: 6},
	{name: "slow", tools: 1},
	{name: "cancel", tools: 1, cancel: true},
	{name: "failure", failure: true},
}

type turnFixture struct {
	turnCase
	db              *store.Store
	bus             *eventbus.Bus
	service         *chat.Service
	engine          *einohand.Engine
	provider        providers.Provider
	rounds, calls   atomic.Int32
	validate        bool
	checkRequest    func([]providers.ChatMessage, int) bool
	probe           *prefixProbe
	reads           *readFixture
	modelToolTokens atomic.Int64
	unread          []string
}

func (f *turnFixture) ResolvedLookup(context.Context, string) (providers.Provider, string, error) {
	return f.provider, "fixture", nil
}

func (f *turnFixture) Name() string    { return "shell" }
func (f *turnFixture) Def() domain.Def { return domain.Def{Name: "shell", Description: "fixture"} }
func (f *turnFixture) Exec(ctx context.Context, _ string) domain.Result {
	n := f.calls.Add(1)
	if int(n) <= f.failures && f.size == 0 {
		return domain.Result{Failed: true, Output: "evidence: tool failed"}
	}
	if f.size > 0 {
		prefix := fmt.Sprintf("evidence-%d:", n)
		if f.repeat {
			prefix = "evidence-1:"
		}
		return domain.Result{Failed: int(n) <= f.failures, Output: prefix + strings.Repeat("x", f.size-len(prefix))}
	}
	if f.cancel {
		scope, _ := domain.RunScopeFrom(ctx)
		if err := f.engine.Cancel(ctx, scope.SessionID); err != nil {
			return domain.Result{Err: err}
		}
		return domain.Result{Err: ctx.Err()}
	}
	if f.name == "slow" {
		time.Sleep(20 * time.Millisecond)
	}
	if f.name == "large" {
		return domain.Result{Output: strings.Repeat("x", 100*1024)}
	}
	return domain.Result{Output: "evidence"}
}

func (f *turnFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	round := int(f.rounds.Add(1))
	if f.probe != nil {
		if err := f.probe.record(r.Body); err != nil {
			f.rounds.Store(-1)
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
	} else if f.validate {
		var request struct {
			Messages []providers.ChatMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || !f.validRequest(request.Messages, round) {
			f.rounds.Store(-1)
			http.Error(w, "fixture mismatch", http.StatusBadRequest)
			return
		}
	} else {
		_, _ = io.Copy(io.Discard, r.Body)
	}
	if f.failure {
		http.Error(w, "fixture failure", http.StatusBadRequest)
		return
	}
	if f.stream {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: "+`{"choices":[{"delta":{"reasoning_content":"think"}}]}`+"\n\n")
		fmt.Fprint(w, "data: "+`{"choices":[{"delta":{"content":"ans"}}]}`+"\n\n")
		fmt.Fprint(w, "data: "+`{"choices":[{"delta":{"content":"wer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`+"\n\ndata: [DONE]\n\n")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	msg := providers.ChatMessage{Role: "assistant", Content: "answer"}
	finish := "stop"
	if f.readBatch && round == 1 {
		finish = "tool_calls"
		msg.Content = ""
		for i := range f.tools {
			call := providers.ChatToolCall{ID: fmt.Sprintf("call-%d", i+1), Type: "function"}
			call.Function.Name = "bash"
			call.Function.Arguments = fmt.Sprintf(`{"command":"karta agent show item%d","description":"read"}`, i)
			msg.ToolCalls = append(msg.ToolCalls, call)
		}
	} else if !f.readBatch && (round <= f.tools || (f.retry && round == f.tools+1)) {
		finish = "tool_calls"
		call := providers.ChatToolCall{ID: fmt.Sprintf("call-%d", round), Type: "function"}
		call.Function.Name = "bash"
		if f.chat {
			call.Function.Name = "shell"
		}
		call.Function.Arguments = `{"command":"fixture","description":"read"}`
		if f.alternate && round%2 == 0 {
			call.Function.Arguments = `{"command":"other","description":"read"}`
		}
		msg.Content = ""
		msg.ToolCalls = []providers.ChatToolCall{call}
	}
	if err := json.NewEncoder(w).Encode(map[string]any{"id": "fixture", "object": "chat.completion", "choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 10, "total_tokens": 110}}); err != nil {
		f.rounds.Store(-1)
	}
}

func (f *turnFixture) validRequest(messages []providers.ChatMessage, round int) bool {
	if f.checkRequest != nil && !f.checkRequest(messages, round) {
		return false
	}
	foundGoal, foundHistory := false, false
	tools := 0
	toolBytes := 0
	for _, m := range messages {
		if m.Role == "user" && (m.Content == "question" || strings.HasPrefix(m.Content, "question\n\nUser files") || strings.HasPrefix(f.name, "quick-") && strings.HasSuffix(m.Content, "\n\nquestion")) {
			foundGoal = true
		}
		if m.Content == "previous fact" {
			foundHistory = true
		}
		if m.Role == "tool" && tools < f.tools {
			tools++
			if m.ToolCallID != fmt.Sprintf("call-%d", tools) || m.Content == "" {
				return false
			}
			if f.size > 0 {
				if !f.repeat && !strings.Contains(m.Content, fmt.Sprintf("evidence-%d:", tools)) {
					return false
				}
				if tools == round-1 {
					body, _, _ := strings.Cut(m.Content, "\n\n[step ")
					f.unread = append(f.unread, body)
				}
				toolBytes += len(m.Content)
			}
			if f.name != "large" && !strings.Contains(m.Content, "evidence") {
				return false
			}
		}
	}
	f.modelToolTokens.Add(int64((toolBytes + 2) / 3))
	if f.readBatch && round == 2 {
		return foundGoal && tools == f.tools
	}
	return foundGoal && (f.history == 0 || foundHistory) && tools == min(f.tools, round-1)
}

// Validate the scripted request contents outside the measured runs.
func TestTurnFixture(t *testing.T) {
	for _, c := range turnCases {
		t.Run(c.name, func(t *testing.T) {
			f := newTurnFixture(t, c)
			f.validate = true
			for _, observe := range []bool{false, true} {
				id := fmt.Sprintf("fixture-%t", observe)
				f.seed(t, id)
				ctx := t.Context()
				if observe {
					ctx = domain.WithTurnObserver(ctx, func(domain.TurnReport) {})
				}
				out := f.send(ctx, id)
				f.check(t, id, out)
			}
		})
	}
}

func newTurnFixture(t testing.TB, c turnCase) *turnFixture {
	t.Helper()
	home := t.TempDir()
	db, err := store.Open(filepath.Join(home, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	f := &turnFixture{turnCase: c, db: db, bus: bus}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	f.provider = providers.Provider{Name: "fixture", BaseURL: server.URL}
	f.wire(home)
	return f
}

func (f *turnFixture) wire(home string) {
	c, db, bus := f.turnCase, f.db, f.bus
	var tools listProv
	if c.retry || c.size > 0 || c.failures > 0 {
		tools.tools = []domain.Tool{f}
	}
	f.service = chat.New(db, func(string) (providers.Provider, error) { return f.provider, nil }, func(context.Context, providers.Provider) (string, error) { return "fixture", nil }, providers.NewChatClient(), tools, bus, nil)
	agentTools := listProv{tools: []domain.Tool{f}}
	if c.readBatch {
		f.reads = &readFixture{f: f}
		agentTools = listProv{tools: []domain.Tool{f.reads}}
		f.service.SetExtraToolsForModel(func(id string, _ providers.Provider, _ string) []domain.Tool {
			return einohand.NewCommandTools(einohand.CommandToolOptions{SessionID: id, Store: db, Tools: agentTools, Bus: bus})
		})
	}
	f.engine = einohand.New(einohand.Deps{RunPrep: c.rootPrep, ContextPolicyFor: c.policy, Providers: f, Store: db, Bus: bus, Tools: agentTools, MaxSteps: 12, InputBudget: func(string, string) int { return 128000 }, RunDir: func(s string) string { return filepath.Join(home, s) }})
	wireResearchPath(f.service, nil, f.engine, db, false)
}

func (f *turnFixture) seed(t testing.TB, id string) {
	t.Helper()
	f.calls.Store(0)
	f.rounds.Store(0)
	typ := "research"
	if f.chat {
		typ = "chat"
	}
	root, err := f.db.EnsureSession(id, typ)
	if err != nil {
		t.Fatal(err)
	}
	for i := range f.history {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		_, err = f.db.Append(store.Message{ID: fmt.Sprintf("%s-%d", id, i), SessionID: id, ExecutionID: root, Role: role, Content: "previous fact"})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.FinishExecution(root, "completed", "", 0, 0); err != nil {
		t.Fatal(err)
	}
}

func (f *turnFixture) send(ctx context.Context, id string) chat.SendOutcome {
	if f.stream {
		return f.service.SendStreamIn(ctx, id, "question", "fixture", "model", func(chat.Delta) {})
	}
	return f.service.SendIn(ctx, id, "question", "fixture", "model")
}

func (f *turnFixture) check(t testing.TB, id string, out chat.SendOutcome) {
	t.Helper()
	status, _, err := f.db.ExecutionResult("exec-root-" + id)
	if err != nil {
		t.Fatal(err)
	}
	want := "completed"
	rounds := f.tools + 1
	if f.readBatch {
		rounds = 2
	}
	if f.retry {
		rounds++
	}
	if f.cancel {
		want = "cancelled"
		rounds = 1
	}
	if f.failure {
		want = "failed"
	}
	calls := f.tools
	if f.stallAt > 0 {
		want = "failed"
		calls, rounds = f.stallAt, f.stallAt
		if out.Err == nil || !strings.Contains(out.Err.Error(), "stalled") || len(out.Rows) != 1+2*calls {
			t.Fatal("missing stalled outcome or evidence", out.Err)
		}
	}
	if status != want || int(f.calls.Load()) != calls || int(f.rounds.Load()) != rounds || (out.Err != nil) != (f.failure || f.stallAt > 0) {
		t.Fatalf("status %s, calls %d, rounds %d, error %v", status, f.calls.Load(), f.rounds.Load(), out.Err)
	}
	rows := 2 + 2*f.tools
	if f.readBatch {
		rows = 3 + f.tools
		for i, row := range out.Rows[2 : len(out.Rows)-1] {
			if row.ToolCallID != fmt.Sprintf("call-%d", i+1) || !strings.Contains(row.Content, fmt.Sprintf("item%d", i)) {
				t.Fatal("out-of-order result")
			}
		}
	}
	if !f.cancel && !f.failure && f.stallAt == 0 && (len(out.Rows) != rows || out.Rows[len(out.Rows)-1].Content != "answer") {
		t.Fatal("missing answer or evidence")
	}
}

func (f *turnFixture) compactions(t testing.TB, id string) int {
	t.Helper()
	events, err := f.db.Events(id, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range events {
		if event.Kind == string(domain.EventCompactionTriggered) {
			count++
		}
	}
	return count
}

func (c turnCase) policy(string, string) compaction.ContextPolicy {
	return compaction.One{Clearing: compaction.Clearing{WorkingTokens: c.target}}
}

func BenchmarkWorkingTargets(b *testing.B) {
	for _, target := range []int{16384, 32768, 65536} {
		for _, c := range []turnCase{{name: "chat", chat: true, tools: 6, size: 12000}, {name: "agent", tools: 10, size: 12000}} {
			c.name = fmt.Sprintf("%s_%d", c.name, target)
			c.target = target
			benchmarkCase(b, c, true)
		}
	}
}

func BenchmarkContinuity(b *testing.B) {
	for _, c := range []turnCase{
		{name: "chat", chat: true, tools: 6, size: 12000, repeat: true},
		{name: "agent", tools: 10, size: 12000, repeat: true},
	} {
		benchmarkCase(b, c, true)
	}
}

func BenchmarkStalls(b *testing.B) {
	for _, c := range []turnCase{
		{name: "chat", chat: true, tools: 6, failures: 6, alternate: true, stallAt: 5},
		{name: "agent", tools: 10, failures: 10, alternate: true, stallAt: 5},
		{name: "chat_retry", chat: true, tools: 5, failures: 3},
		{name: "agent_retry", tools: 10, failures: 3},
	} {
		benchmarkCase(b, c, true)
	}
}

func BenchmarkContext(b *testing.B) {
	for _, c := range []turnCase{
		{name: "chat", chat: true, tools: 6, size: 12000},
		{name: "agent", tools: 10, size: 12000},
		{name: "output10", tools: 4, size: 10000},
		{name: "output100", tools: 4, size: 100000},
		{name: "output1000", tools: 4, size: 1000000},
	} {
		benchmarkCase(b, c, true)
	}
}

func TestEvidenceRounds(t *testing.T) {
	for _, c := range []turnCase{
		{name: "chat", chat: true, tools: 6, size: 12000},
		{name: "agent", tools: 10, size: 12000},
		{name: "output10", tools: 4, size: 10000},
		{name: "output100", tools: 4, size: 100000},
		{name: "output1000", tools: 4, size: 1000000},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newTurnFixture(t, c)
			f.validate = true
			f.service.SetInputBudget(func(string, string) int { return 128000 })
			f.service.SetContextPolicy(chat.ClearingPolicy(c.policy))
			f.seed(t, "fixture")
			out := f.send(t.Context(), "fixture")
			f.check(t, "fixture", out)
			var saved []string
			for _, row := range out.Rows {
				if row.Role == "tool" {
					saved = append(saved, row.Content)
				}
			}
			if !slices.Equal(f.unread, saved) {
				t.Fatal("newest evidence differed from saved results")
			}
			for i, body := range saved {
				if !strings.HasPrefix(body, fmt.Sprintf("evidence-%d:", i+1)) || strings.Contains(body, compaction.EvidencePrefix) {
					t.Fatal("changed saved evidence")
				}
			}
			t.Logf("model tool tokens %d, compaction events %d", f.modelToolTokens.Load(), f.compactions(t, "fixture"))
		})
	}
}

func BenchmarkTurnReference(b *testing.B) { benchmarkTurn(b, false) }
func BenchmarkTurnObserved(b *testing.B)  { benchmarkTurn(b, true) }

func benchmarkTurn(b *testing.B, observe bool) {
	for _, c := range turnCases {
		benchmarkCase(b, c, observe)
	}
}

func benchmarkCase(b *testing.B, c turnCase, observe bool) {
	b.Run(c.name, func(b *testing.B) {
		f := newTurnFixture(b, c)
		if strings.HasPrefix(c.name, "quick-") {
			setupQuickChat(b, f)
		}
		if c.name == "prefix-chat" || c.name == "prefix-agent" {
			f.probe = &prefixProbe{}
			f.service.SetExtraToolsForModel(func(id string, _ providers.Provider, _ string) []domain.Tool {
				return einohand.NewCommandTools(einohand.CommandToolOptions{SessionID: id, Store: f.db})
			})
			f.service.SetPromptComposer(func(context.Context, string) (chat.ComposedPrompt, error) {
				return chat.ComposedPrompt{System: "Fixture instructions. Use only authorized tools."}, nil
			})
		}
		if c.size > 0 {
			f.service.SetInputBudget(func(string, string) int { return 128000 })
			f.service.SetContextPolicy(chat.ClearingPolicy(c.policy))
		}
		var samples []int64
		var events, recoveries, stops int
		var changes int64
		measureWrites := strings.HasPrefix(c.name, "quick-")
		if measureWrites {
			f.db.DB().SetMaxOpenConns(1)
		}
		var reports []domain.TurnReport
		ctx := context.Background()
		if observe {
			ctx = domain.WithTurnObserver(ctx, func(r domain.TurnReport) { reports = append(reports, r) })
		}
		b.ResetTimer()
		for i := -1; i < b.N; i++ {
			b.StopTimer()
			id := fmt.Sprintf("session-%d", i)
			f.seed(b, id)
			var before int64
			if measureWrites {
				if err := f.db.DB().QueryRow("SELECT total_changes()").Scan(&before); err != nil {
					b.Fatal(err)
				}
			}
			if f.probe != nil {
				if i == 0 {
					*f.probe = prefixProbe{}
				}
				f.probe.previous = wireRequest{}
			}
			if i >= 0 {
				b.StartTimer()
			}
			started := time.Now()
			out := f.send(ctx, id)
			elapsed := time.Since(started)
			b.StopTimer()
			f.check(b, id, out)
			if i >= 0 {
				samples = append(samples, elapsed.Microseconds())
				if measureWrites {
					var after int64
					if err := f.db.DB().QueryRow("SELECT total_changes()").Scan(&after); err != nil {
						b.Fatal(err)
					}
					changes += after - before
				}
				if c.failures > 0 {
					rows, err := f.db.Events(id, "", 1000)
					if err != nil {
						b.Fatal(err)
					}
					for _, ev := range rows {
						if ev.Kind != string(domain.EventAgentStep) {
							continue
						}
						if strings.Contains(ev.Payload, progress.RetryNote) || strings.Contains(ev.Payload, progress.AlternativeNote) {
							recoveries++
						}
						if strings.Contains(ev.Payload, progress.Stalled) {
							stops++
						}
					}
				}
				if c.size > 0 {
					events += f.compactions(b, id)
				}
			}
		}
		reportPercentiles(b, "", samples)
		if measureWrites {
			b.ReportMetric(float64(changes)/float64(b.N), "db_changes/op")
		}
		if f.probe != nil {
			f.probe.report(b)
		}
		if f.reads != nil {
			b.ReportMetric(float64(f.reads.peak.Load()), "peak_tools")
			var sum int64
			for _, r := range reports[1:] {
				sum += r.Phases[domain.ToolCall].Duration.Microseconds()
			}
			b.ReportMetric(float64(sum)/float64(b.N), "sum_tool_us")
		}
		if c.size > 0 {
			b.ReportMetric(float64(events)/float64(b.N), "events/op")
		}
		if c.failures > 0 {
			b.ReportMetric(float64(recoveries)/float64(b.N), "recoveries/op")
			b.ReportMetric(float64(stops)/float64(b.N), "stops/op")
		}
		if observe {
			if len(reports) != b.N+1 {
				b.Fatal("missing reports")
			}
			reportPhases(b, c, reports[1:])
		}
	})
}

func reportPercentiles(b *testing.B, name string, samples []int64) {
	slices.Sort(samples)
	b.ReportMetric(float64(samples[(len(samples)-1)/2]), name+"p50_us")
	b.ReportMetric(float64(samples[(len(samples)*95-1)/100]), name+"p95_us")
}

func reportPhases(b *testing.B, c turnCase, reports []domain.TurnReport) {
	b.Helper()
	want := domain.Success
	if c.cancel {
		want = domain.Cancelled
	}
	if c.failure {
		want = domain.Failed
	}
	calls := c.tools
	if c.stallAt > 0 {
		want = domain.Failed
		calls = c.stallAt
	}
	for _, r := range reports {
		if r.Outcome != want || int(r.Tools) != calls || r.Usage.Cached.Reports != 0 || (r.Phases[domain.FirstAnswer].Calls != 0) != c.stream || (r.Phases[domain.FirstReasoning].Calls != 0) != c.stream || (r.Retries != 0) != c.retry {
			b.Fatal("unexpected outcome or counters", r)
		}
		if !c.failure && (r.Usage.Input.Value != int64(r.Rounds)*100 || r.Usage.Output.Value != int64(r.Rounds)*10) {
			b.Fatal("incorrect usage", r.Usage)
		}
		if c.failure && r.Usage.Input.Reports != 0 {
			b.Fatal("invented usage")
		}
	}
	reportWork(b, reports)
}

// All release fixtures report the same bounded phase and work counters.
func reportWork(b *testing.B, reports []domain.TurnReport) {
	b.Helper()
	first := reports[0]
	var bytes, estimate int64
	for _, r := range reports {
		if r.Outcome != first.Outcome || r.Rounds != first.Rounds || r.Tools != first.Tools || r.Retries != first.Retries || r.Usage != first.Usage || r.Dropped != 0 {
			b.Fatal("workload changed between samples", r)
		}
		bytes += r.Bytes
		estimate += r.Estimate
	}
	var initial, final, toolBytes int
	for _, span := range first.Spans {
		if span.Phase == domain.ProviderCall {
			if initial == 0 {
				initial = span.Estimate
			}
			final = span.Estimate
		}
		if span.Phase == domain.ToolCall {
			toolBytes += span.Bytes
		}
	}
	b.ReportMetric(float64(initial), "initial_tokens")
	b.ReportMetric(float64(final), "final_tokens")
	b.ReportMetric(float64(toolBytes), "tool_B")
	b.ReportMetric(float64(first.Rounds), "rounds")
	b.ReportMetric(float64(first.Tools), "tools")
	b.ReportMetric(float64(first.Retries), "retries")
	b.ReportMetric(float64(bytes)/float64(len(reports)), "request_B")
	b.ReportMetric(float64(estimate)/float64(len(reports)), "estimated_tokens")
	for name, counter := range map[string]domain.Counter{"input": first.Usage.Input, "output": first.Usage.Output, "cached": first.Usage.Cached} {
		if counter.Reports > 0 {
			b.ReportMetric(float64(counter.Value), name+"_tokens")
			b.ReportMetric(float64(counter.Reports), name+"_reports")
		}
	}
	for phase, name := range []string{"admit", "lock", "history", "recall", "rank", "prompt", "provider", "reasoning", "answer", "tool", "prep", "start", "wait", "output", "persist", "delivery", "compact", "routing", "prehook", "posthook", "bridge", "shell_args", "workspace", "environment", "shim", "capture", "summary", "shell_save", "publish", "local", "first_delivery", "session", "resolve", "defs"} {
		var samples []int64
		for _, r := range reports {
			if v := r.Phases[phase]; v.Calls > 0 {
				samples = append(samples, v.Duration.Microseconds())
			}
		}
		if len(samples) > 0 {
			b.ReportMetric(float64(len(samples)), name+"_n")
			reportPercentiles(b, name+"_", samples)
		}
	}
}
