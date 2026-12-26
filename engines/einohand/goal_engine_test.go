package einohand

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func TestIncompleteAgentRound(t *testing.T) {
	for _, mode := range []string{"answer", "tool"} {
		t.Run(mode, func(t *testing.T) {
			partial := &schema.Message{Role: schema.Assistant, Content: "partial", ResponseMeta: &schema.ResponseMeta{FinishReason: "length"}}
			if mode == "tool" {
				partial.ToolCalls = toolStep("c1", "karta help").calls
			}
			h := newHarness(t, scriptStep{react: func([]*schema.Message) *schema.Message { return partial }})
			runToEnd(t, h)
			id := "s-" + t.Name()
			rows, err := h.st.Replay(id, 0, 20)
			status, _, statusErr := h.st.ExecutionResult("exec-root-" + id)
			if err != nil || statusErr != nil || status != "failed" || len(rows) != 1 || h.model.callCount() != 1 {
				t.Fatalf("incomplete response accepted: %s, rows %+v, errors %v %v", status, rows, err, statusErr)
			}
		})
	}
}

// TestEinohandEngineSeam: the engine answers through the seam, offers ONE
// definition on every request, cancels idempotently, bounds its steps,
// keeps Resume's parity, and refuses a hallucinated tool by name.
func TestEinohandEngineSeam(t *testing.T) {
	t.Run("name", func(t *testing.T) {
		if got := newHarness(t).start().Name(); got != "einohand" {
			t.Fatalf("Name() = %q", got)
		}
	})
	t.Run("quick run streams goal, step, completion, then closes", func(t *testing.T) {
		h := newHarness(t, scriptStep{text: "all done"})
		ch, err := h.run(context.Background(), "write the report")
		if err != nil {
			t.Fatal(err)
		}
		if !h.engine.IsLive("s-" + t.Name()) {
			t.Fatal("run not live right after start")
		}
		events := drain(t, ch)
		if len(events) < 3 {
			t.Fatalf("want goal, step and completion events, got %d", len(events))
		}
		if events[0].Kind != domain.EventSession || !strings.HasPrefix(events[0].Text, "goal: write the report") {
			t.Fatalf("first event = %s %q", events[0].Kind, events[0].Text)
		}
		if last := events[len(events)-1]; last.Kind != domain.EventSession || last.Text != "run completed" {
			t.Fatalf("last event = %s %q, want session run completed", last.Kind, last.Text)
		}
		for _, ev := range events {
			if ev.SessionID != "s-"+t.Name() || ev.ID == "" || ev.ExecutionID == "" {
				t.Fatalf("event %s missing session/id/execution: %+v", ev.Kind, ev)
			}
		}
		if h.engine.IsLive("s-" + t.Name()) {
			t.Fatal("run still live after close")
		}
		h.model.mu.Lock()
		defs := h.model.tools
		h.model.mu.Unlock()
		if len(defs) != 1 || len(defs[0]) != 1 || defs[0][0].Name != ToolName {
			t.Fatalf("every request must carry exactly one definition named bash; got %v", defs)
		}
	})
	t.Run("cancel is idempotent and ends the run cancelled", func(t *testing.T) {
		h := newHarness(t, scriptStep{block: true})
		ch, err := h.run(context.Background(), "wait for me")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return h.model.callCount() == 1 })
		if err := h.engine.Cancel(context.Background(), "s-"+t.Name()); err != nil {
			t.Fatal(err)
		}
		if err := h.engine.Cancel(context.Background(), "s-"+t.Name()); err != nil {
			t.Fatal("second cancel must succeed:", err)
		}
		if err := h.engine.Cancel(context.Background(), "nobody"); err != nil {
			t.Fatal("cancel on an idle session must succeed:", err)
		}
		events := drain(t, ch)
		last := events[len(events)-1]
		if last.Text != "run cancelled" {
			t.Fatalf("last event = %q, want run cancelled", last.Text)
		}
		if status, _, _ := h.st.ExecutionResult(last.ExecutionID); status != "cancelled" {
			t.Fatalf("execution status = %q, want cancelled", status)
		}
	})
	t.Run("the step bound stops a looping model", func(t *testing.T) {
		h := newHarness(t)
		for i := 0; i < 3; i++ {
			h.model.script = append(h.model.script, scriptStep{calls: []schema.ToolCall{{ID: "c" + strings.Repeat("x", i+1), Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta help")}}}})
		}
		// 33: at the bound the engine asks the model (tool-free); "finish" and
		// the answer are the last two scripted replies
		h.model.script = append(h.model.script, scriptStep{text: `{"decision":"finish"}`}, scriptStep{text: "looping no more"})
		h.start()
		ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "loop", Model: "fake/m", MaxSteps: 3})
		if err != nil {
			t.Fatal(err)
		}
		events := drain(t, ch)
		last := events[len(events)-1]
		if last.Text != "run completed" {
			t.Fatalf("last event = %q", last.Text)
		}
		if h.model.callCount() != 5 { // three tool steps, the checkpoint, the answer
			t.Fatalf("model called %d times, want 5 (the bound of 3, the checkpoint, the answer)", h.model.callCount())
		}
		if status, _, _ := h.st.ExecutionResult(last.ExecutionID); status != "completed" {
			t.Fatalf("status = %q, want completed", status)
		}
	})
	t.Run("a hallucinated tool is refused by name", func(t *testing.T) {
		h := newHarness(t, scriptStep{calls: []schema.ToolCall{{ID: "h1", Function: schema.FunctionCall{Name: "read_file", Arguments: `{"path":"x"}`}}}}, scriptStep{text: "done"})
		ch, _ := h.run(context.Background(), "read x")
		events := drain(t, ch)
		var refusal string
		for _, ev := range events {
			if ev.Kind == domain.EventToolCall && ev.ToolCall != nil && ev.ToolCall.Tool == "read_file" {
				refusal = ev.ToolCall.Output
			}
		}
		if !strings.Contains(refusal, CodeNotOffered) {
			t.Fatalf("hallucinated tool output = %q", refusal)
		}
		rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
		var toolRow *store.Message
		for i := range rows {
			if rows[i].Role == "tool" {
				toolRow = &rows[i]
			}
		}
		if toolRow == nil || toolRow.ToolName != "read_file" || toolRow.ToolCallID != "h1" {
			t.Fatalf("tool row = %+v", toolRow)
		}
	})
	t.Run("resume keeps the first engine's parity", func(t *testing.T) {
		ch, err := newHarness(t).start().Resume(context.Background(), "s", domain.UserInput{Text: "hi"})
		if err == nil || ch != nil {
			t.Fatalf("Resume = (%v, %v), want an error and a nil channel", ch, err)
		}
	})
	t.Run("model error describes the failure and closes", func(t *testing.T) {
		h := newHarness(t, scriptStep{err: errors.New("boom")})
		ch, _ := h.run(context.Background(), "fail")
		events := drain(t, ch)
		last := events[len(events)-1]
		if last.Kind != domain.EventAgentStep || !strings.HasPrefix(last.Text, "engine: model error: ") {
			t.Fatalf("last event = %s %q", last.Kind, last.Text)
		}
		if status, _, _ := h.st.ExecutionResult(last.ExecutionID); status != "failed" {
			t.Fatalf("status = %q", status)
		}
	})
	t.Run("a model timeout is named, not mistaken for a cancel", func(t *testing.T) {
		h := newHarness(t, scriptStep{err: context.DeadlineExceeded})
		h.start()
		ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "slow", Model: "fake/m", Budget: domain.GoalExecutionBudget{ModelTimeoutMS: 50}})
		if err != nil {
			t.Fatal(err)
		}
		events := drain(t, ch)
		last := events[len(events)-1]
		if last.Text != "engine: model timeout" {
			t.Fatalf("last event = %q", last.Text)
		}
		if status, _, _ := h.st.ExecutionResult(last.ExecutionID); status != "failed" {
			t.Fatalf("status = %q", status)
		}
	})
	t.Run("a goal deadline is a failure, not a cancel", func(t *testing.T) {
		h := newHarness(t, scriptStep{block: true})
		h.start()
		deadline := time.Now().Add(80 * time.Millisecond)
		ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "slow", Model: "fake/m", Deadline: deadline})
		if err != nil {
			t.Fatal(err)
		}
		events := drain(t, ch)
		last := events[len(events)-1]
		if last.Kind != domain.EventSession || last.Text != "goal deadline exceeded" {
			t.Fatalf("last event = %s %q", last.Kind, last.Text)
		}
		if status, _, _ := h.st.ExecutionResult(last.ExecutionID); status != "failed" {
			t.Fatalf("status = %q", status)
		}
	})
	t.Run("the model call limit stops the run before another call", func(t *testing.T) {
		h := newHarness(t)
		for i := 0; i < 4; i++ {
			h.model.script = append(h.model.script, scriptStep{calls: []schema.ToolCall{{ID: "c" + strings.Repeat("x", i+1), Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta help")}}}})
		}
		h.start()
		ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "loop", Model: "fake/m", MaxSteps: 10, Budget: domain.GoalExecutionBudget{MaxModelCalls: 2}})
		if err != nil {
			t.Fatal(err)
		}
		var events []domain.TimelineEvent
		for ev := range ch {
			events = append(events, ev)
		}
		if last := events[len(events)-1]; last.Text != "run stopped: model call limit reached" || h.model.callCount() != 2 {
			t.Fatalf("last = %q after %d calls", last.Text, h.model.callCount())
		}
	})
	t.Run("the run outlives the caller's request context", func(t *testing.T) {
		h := newHarness(t, scriptStep{block: true}, scriptStep{text: "done"})
		h.start()
		ctx, cancel := context.WithCancel(context.Background())
		ch, err := h.engine.RunGoal(ctx, domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "detached", Model: "fake/m"})
		cancel() // the daemon's handler returns as soon as it has the channel
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return h.model.callCount() == 1 })
		close(h.model.release)
		events := drain(t, ch)
		if last := events[len(events)-1]; last.Text != "run completed" {
			t.Fatalf("the caller's return cancelled the run: last = %q", last.Text)
		}
	})
	t.Run("concurrent runs carry unique event ids", func(t *testing.T) {
		h := newHarness(t)
		h.start()
		ids := sync.Map{}
		var wg sync.WaitGroup
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-conc", Goal: "x", Model: "fake/m", MaxSteps: 1})
				if err != nil {
					t.Error(err)
					return
				}
				for ev := range ch {
					if _, dup := ids.LoadOrStore(ev.ID, true); dup {
						t.Errorf("duplicate event id %s", ev.ID)
					}
				}
			}(i)
		}
		wg.Wait()
	})
}

// TestEinohandDurableEvents: every event is a store row before it reaches
// the channel; the rows are the store's own shapes — the goal row, the
// assistant row with the WIRE tool call, the tool row with the INNER name —
// and the execution finishes with its usage.
func TestEinohandDurableEvents(t *testing.T) {
	recall := &fakeTool{name: "memory_recall"}
	h := newHarness(t,
		scriptStep{calls: []schema.ToolCall{{ID: "tc1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta memory recall "the decision"`)}}, {ID: "tc2", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta skill show x")}}}},
		scriptStep{text: "found it"})
	h.tools = []domain.Tool{recall}
	busEvents := sync.Map{}
	sub := h.bus.Subscribe(context.Background(), "s-"+t.Name())
	go func() {
		for ev := range sub.Events() {
			rows, _ := h.st.Events(ev.SessionID, "", 1000)
			found := false
			for _, r := range rows {
				if r.ID == ev.ID {
					found = true
				}
			}
			busEvents.Store(ev.ID, found)
		}
	}()
	// The order is asserted WHERE it happens: the publishing seam checks that
	// the frame was already appended when it is asked to publish it.
	var orderMu sync.Mutex
	appended := map[string]bool{}
	h.start()
	innerAppend, innerPublish := h.engine.appendEvent, h.engine.publish
	h.engine.appendEvent = func(ev store.Event) error {
		err := innerAppend(ev)
		orderMu.Lock()
		appended[ev.ID] = true
		orderMu.Unlock()
		return err
	}
	toolFrames := 0
	h.engine.publish = func(ctx context.Context, evt domain.TimelineEvent) error {
		orderMu.Lock()
		durable := appended[evt.ID]
		orderMu.Unlock()
		if !durable {
			t.Errorf("event %s %s was published before it was appended", evt.Kind, evt.ID)
		}
		if evt.Kind == domain.EventToolCall {
			// the result row exists before its frame (spec: "Persisted first")
			toolFrames++
			rows, _ := h.st.Replay(evt.SessionID, 0, 500)
			toolRows := 0
			for _, r := range rows {
				if r.Role == "tool" {
					toolRows++
				}
			}
			if toolRows < toolFrames {
				t.Errorf("tool_call frame %d published with %d result rows in the store", toolFrames, toolRows)
			}
		}
		return innerPublish(ctx, evt)
	}
	ch, err := h.run(context.Background(), "recall the decision")
	if err != nil {
		t.Fatal(err)
	}
	var toolEvents []domain.TimelineEvent
	for ev := range ch {
		rows, _ := h.st.Events(ev.SessionID, "", 1000)
		durable := false
		for _, r := range rows {
			if r.ID == ev.ID {
				durable = true
			}
		}
		if !durable {
			t.Fatalf("event %s %s reached the channel before it was durable", ev.Kind, ev.ID)
		}
		if ev.Kind == domain.EventToolCall {
			toolEvents = append(toolEvents, ev)
		}
	}
	if len(toolEvents) != 2 || toolEvents[0].ToolCall.Tool != "memory_recall" || toolEvents[1].ToolCall.Tool != ToolName {
		t.Fatalf("tool events = %+v", toolEvents)
	}
	if !strings.Contains(toolEvents[1].ToolCall.Output, CodeNotAvailable) {
		t.Fatalf("a skill verb in change 19 must be not_available, got %q", toolEvents[1].ToolCall.Output)
	}
	if got := recall.calls(); len(got) != 1 || !strings.Contains(got[0], `"query":"the decision"`) {
		t.Fatalf("memory_recall args = %v", got)
	}
	time.Sleep(50 * time.Millisecond)
	busEvents.Range(func(id, found any) bool {
		if found != true {
			t.Fatalf("bus event %s was published before it was durable", id)
		}
		return true
	})
	rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
	var goal, intents, replies, tool int
	for _, r := range rows {
		switch {
		case r.Role == "user" && r.Content == "recall the decision":
			goal++
		case r.Role == "assistant" && r.ToolCalls != "":
			intents++
			var calls []schema.ToolCall
			if json.Unmarshal([]byte(r.ToolCalls), &calls) != nil || len(calls) != 2 || calls[0].Function.Name != ToolName {
				t.Fatalf("assistant intent row = %s", r.ToolCalls)
			}
		case r.Role == "assistant" && r.Content == "found it":
			replies++
		case r.Role == "tool":
			tool++
			if r.ToolCallID == "tc1" && r.ToolName != "memory_recall" {
				t.Fatalf("tool row names %q, want the inner name", r.ToolName)
			}
		}
	}
	if goal != 1 || intents != 1 || replies != 1 || tool != 2 {
		t.Fatalf("rows: goal %d, assistant intents %d, replies %d, tool %d", goal, intents, replies, tool)
	}
	execs, _ := h.st.SessionExecutions("s-" + t.Name())
	if len(execs) != 1 || execs[0].Status != "completed" {
		t.Fatalf("executions = %+v", execs)
	}
	t.Run("a failed durable write fails the run", lossFailsRun)
}

// a failed durable write is never silent: the run ends failed, the first
// loss named in the step before the terminal event.
func lossFailsRun(t *testing.T) {
	h := newHarness(t, scriptStep{text: "done"})
	h.start()
	inner := h.engine.appendEvent
	h.engine.appendEvent = func(ev store.Event) error {
		if ev.Kind == string(domain.EventAgentStep) {
			return errors.New("disk full")
		}
		return inner(ev)
	}
	ch, err := h.run(context.Background(), "lose a row")
	if err != nil {
		t.Fatal(err)
	}
	var events []domain.TimelineEvent
	for ev := range ch {
		events = append(events, ev)
	}
	last := events[len(events)-1]
	if last.Kind != domain.EventAgentStep || !strings.Contains(last.Text, "2 durable write(s) failed") || !strings.Contains(last.Text, "disk full") {
		t.Fatalf("last event = %s %q", last.Kind, last.Text)
	}
	if status, _, _ := h.st.ExecutionResult(last.ExecutionID); status != "failed" {
		t.Fatalf("status = %q, want failed", status)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(2 * time.Millisecond)
	}
}
