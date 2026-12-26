package einohand

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func TestAttachmentSteerDeliveryBoundary(t *testing.T) {
	for _, fixture := range []struct {
		name, want string
		maxCalls   int
	}{
		{name: "refused before the provider call", want: "undelivered", maxCalls: 1},
		{name: "provider failure after dispatch", want: "unknown"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			h := newHarness(t,
				scriptStep{block: true, calls: []schema.ToolCall{{ID: "turn", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta help")}}}},
				scriptStep{err: errors.New("provider connection lost")},
			)
			h.start()
			ctx := t.Context()
			const session = "attachment-steer"
			if _, err := h.st.EnsureSession(session, "research"); err != nil {
				t.Fatal(err)
			}
			file, err := h.st.StageAttachment(ctx, session, 0, "notes.txt", 4, 8, strings.NewReader("data"))
			if err != nil {
				t.Fatal(err)
			}
			ch, err := h.engine.RunGoal(ctx, domain.GoalRequest{SessionID: session, Goal: "Wait", Model: "fake/m",
				Budget: domain.GoalExecutionBudget{MaxModelCalls: fixture.maxCalls}})
			if err != nil {
				t.Fatal(err)
			}
			waitFor(t, func() bool { return h.model.callCount() == 1 })
			send := store.AttachmentSend{ID: "files", Files: []string{file.ID}, MaxFile: 4, MaxMessage: 8}
			if _, err := h.engine.Steer(store.WithAttachmentSend(ctx, send), session, ""); err != nil {
				t.Fatal(err)
			}
			close(h.model.release)
			drain(t, ch)
			_, status, saved, files, err := h.st.AttachmentSubmission(ctx, session, send.ID)
			if err != nil || status != fixture.want || !saved || len(files) != 1 {
				t.Fatalf("steering receipt = %s, saved %t, files %+v, err %v", status, saved, files, err)
			}
		})
	}
}

// TestEinohandSteering: against the REAL store — queued (receipt), drained
// at the turn boundary (dispatched, then confirmed), undelivered on cancel,
// ErrNoLiveRun once the run has ended.
func TestEinohandSteering(t *testing.T) {
	t.Run("queued, dispatched, confirmed — with receipt rows", func(t *testing.T) {
		// the first reply carries a tool call, so a second turn follows — the
		// turn boundary where a queued steer is delivered
		h := newHarness(t, scriptStep{block: true, calls: []schema.ToolCall{{ID: "s1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta help")}}}}, scriptStep{text: "steered"})
		h.start()
		bus := make(chan domain.TimelineEvent, 64)
		sub := h.bus.Subscribe(context.Background(), "s-"+t.Name())
		go func() {
			for ev := range sub.Events() {
				bus <- ev
			}
		}()
		ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "wait", Model: "fake/m"})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return h.model.callCount() == 1 })
		n, err := h.engine.Steer(context.Background(), "s-"+t.Name(), "actually, stop and summarise")
		if err != nil || n != 1 {
			t.Fatalf("Steer = (%d, %v), want (1, nil)", n, err)
		}
		close(h.model.release)
		drain(t, ch)
		var statuses []string
		deadline := time.After(3 * time.Second)
	read:
		for {
			select {
			case ev := <-bus:
				if ev.Steering != nil {
					statuses = append(statuses, ev.Steering.Status)
				}
			case <-deadline:
				break read
			}
		}
		if strings.Join(statuses, ",") != "queued,dispatched,confirmed" {
			t.Fatalf("steering outcomes on the channel = %v", statuses)
		}
		rows, _ := h.st.Events("s-"+t.Name(), "", 200)
		var queued, dispatched, confirmed int
		for _, r := range rows {
			var p domain.TimelineEvent
			_ = json.Unmarshal([]byte(r.Payload), &p)
			if p.Steering == nil {
				continue
			}
			switch p.Steering.Status {
			case "queued":
				queued++
				if p.Steering.SubmissionID != r.ID {
					t.Errorf("queued receipt: submission %s != event %s", p.Steering.SubmissionID, r.ID)
				}
			case "dispatched":
				dispatched++
			case "confirmed":
				confirmed++
			}
		}
		if queued != 1 || dispatched != 1 || confirmed != 1 {
			t.Fatalf("store steering rows: queued %d, dispatched %d, confirmed %d", queued, dispatched, confirmed)
		}
		// the steer reached the model as a user message before the second call
		h.model.mu.Lock()
		var saw, metered bool
		for _, req := range h.model.requests {
			for _, m := range req {
				if m.Role == "user" && strings.Contains(m.Content, "actually, stop and summarise") {
					saw = true
				}
			}
			// 32, D2: with the steering line last, the meter rides on it
			if last := req[len(req)-1]; last.Role == "user" && strings.Contains(last.Content, "actually, stop and summarise") {
				metered = strings.Contains(last.Content, "[step 1 of 32 ·")
			}
		}
		h.model.mu.Unlock()
		if !saw {
			t.Fatal("the steering text never reached a request")
		}
		if !metered {
			t.Fatal("the meter is not on the steering line when it is the last message")
		}
	})
	t.Run("undelivered when the run is cancelled first", func(t *testing.T) {
		h := newHarness(t, scriptStep{block: true})
		h.start()
		ch, _ := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "wait", Model: "fake/m"})
		waitFor(t, func() bool { return h.model.callCount() == 1 })
		if _, err := h.engine.Steer(context.Background(), "s-"+t.Name(), "too late"); err != nil {
			t.Fatal(err)
		}
		sub := h.bus.Subscribe(context.Background(), "s-"+t.Name())
		bus := make(chan domain.TimelineEvent, 64)
		go func() {
			for ev := range sub.Events() {
				bus <- ev
			}
		}()
		_ = h.engine.Cancel(context.Background(), "s-"+t.Name())
		drain(t, ch)
		var undelivered bool
		deadline := time.After(3 * time.Second)
	read:
		for {
			select {
			case ev := <-bus:
				if ev.Steering != nil && ev.Steering.Status == "undelivered" {
					undelivered = true
					break read
				}
			case <-deadline:
				break read
			}
		}
		if !undelivered {
			t.Fatal("a queued steer cancelled before its turn must end undelivered on the bus")
		}
		rows, _ := h.st.Events("s-"+t.Name(), "", 200)
		var stored bool
		for _, r := range rows {
			var p domain.TimelineEvent
			_ = json.Unmarshal([]byte(r.Payload), &p)
			if p.Steering != nil && p.Steering.Status == "undelivered" {
				stored = true
			}
		}
		if !stored {
			t.Fatal("the undelivered outcome must be a store row")
		}
	})
	t.Run("a model timeout does not lose the confirmed outcome", func(t *testing.T) {
		// the outcome writes must not ride the model call's context: stop()
		// after confirmed, never before
		h := newHarness(t, scriptStep{block: true, calls: []schema.ToolCall{{ID: "s1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta help")}}}}, scriptStep{text: "steered"})
		h.start()
		ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "wait", Model: "fake/m", Budget: domain.GoalExecutionBudget{ModelTimeoutMS: 5000}})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return h.model.callCount() == 1 })
		if _, err := h.engine.Steer(context.Background(), "s-"+t.Name(), "go on"); err != nil {
			t.Fatal(err)
		}
		close(h.model.release)
		events := drain(t, ch)
		if last := events[len(events)-1]; last.Text != "run completed" {
			t.Fatalf("last = %q", last.Text)
		}
		if steeringRows(t, h, "s-"+t.Name(), "confirmed") != 1 {
			t.Fatalf("confirmed rows = %d, want 1", steeringRows(t, h, "s-"+t.Name(), "confirmed"))
		}
	})
	t.Run("the exit budget starts at the exit, not at run start", func(t *testing.T) {
		// a run longer than the exit budget still writes its last rows: the
		// undelivered outcome and the terminal frame
		old := exitBudget
		exitBudget = 20 * time.Millisecond
		defer func() { exitBudget = old }()
		h := newHarness(t, scriptStep{block: true}, scriptStep{text: "done"})
		h.start()
		ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "wait", Model: "fake/m"})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return h.model.callCount() == 1 })
		if _, err := h.engine.Steer(context.Background(), "s-"+t.Name(), "never delivered"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond) // far past the budget, measured from run start
		close(h.model.release)
		events := drain(t, ch)
		last := events[len(events)-1]
		if last.Kind != domain.EventSession || last.Text != "run completed" {
			t.Fatalf("terminal frame lost: last = %s %q", last.Kind, last.Text)
		}
		if steeringRows(t, h, "s-"+t.Name(), "undelivered") != 1 {
			t.Fatalf("undelivered rows = %d, want 1 (the exit context had expired)", steeringRows(t, h, "s-"+t.Name(), "undelivered"))
		}
		if status, _, _ := h.st.ExecutionResult(last.ExecutionID); status != "completed" {
			t.Fatalf("status = %q", status)
		}
	})
	t.Run("a steer that arrives as the run exits is refused, never lost", func(t *testing.T) {
		// from inside the exit (the session-end hook), Steer meets a closed
		// queue: ErrNoLiveRun, and no queued row without an outcome
		var engine *Engine
		var result error
		late := &fakeHooks{onEvent: func(ev domain.HookEvent) {
			if ev.Event == domain.HookSessionEnd {
				_, result = engine.Steer(context.Background(), "s-"+t.Name(), "too late")
			}
		}}
		h := newHarness(t, scriptStep{text: "done"})
		h.hooks = late
		engine = h.start()
		ch, _ := h.run(context.Background(), "quick")
		drain(t, ch)
		if !errors.Is(result, domain.ErrNoLiveRun) {
			t.Fatalf("Steer during exit = %v, want ErrNoLiveRun", result)
		}
		if steeringRows(t, h, "s-"+t.Name(), "queued") != 0 {
			t.Fatal("a steer was accepted by a run that had already closed")
		}
	})
	t.Run("the queue's reservation closes the window by construction", func(t *testing.T) {
		q := newSteerQueue()
		if err := q.reserve(func() error { q.pushLocked(steerEntry{id: "a", text: "x"}); return nil }); err != nil {
			t.Fatal(err)
		}
		left := q.closeAndDrain()
		if len(left) != 1 || left[0].id != "a" {
			t.Fatalf("closeAndDrain = %+v", left)
		}
		if err := q.reserve(func() error { t.Fatal("must not run"); return nil }); !errors.Is(err, domain.ErrNoLiveRun) {
			t.Fatalf("reserve after close = %v", err)
		}
	})
	t.Run("no live run: ErrNoLiveRun before and after", func(t *testing.T) {
		h := newHarness(t, scriptStep{text: "done"})
		e := h.start()
		if _, err := e.Steer(context.Background(), "nobody", "x"); err == nil {
			t.Fatal("Steer on an idle session must fail")
		}
		// The exact ordering, observed synchronously on the driver's own
		// goroutine: when the completion frame is APPENDED, the run is
		// already unregistered (so Steer cannot land on a dead run).
		var registeredAtCompletion bool
		inner := e.appendEvent
		e.appendEvent = func(ev store.Event) error {
			if ev.Kind == string(domain.EventSession) && strings.Contains(ev.Payload, "run completed") {
				registeredAtCompletion = e.IsLive("s-" + t.Name())
			}
			return inner(ev)
		}
		ch, _ := h.run(context.Background(), "quick")
		drain(t, ch)
		if registeredAtCompletion {
			t.Fatal("the run was still registered when its completion frame was appended")
		}
		if e.IsLive("s-" + t.Name()) {
			t.Fatal("IsLive must be false the moment the channel is closed")
		}
		if _, err := e.Steer(context.Background(), "s-"+t.Name(), "x"); err == nil {
			t.Fatal("Steer after the run ended must fail")
		}
	})
	t.Run("validation", func(t *testing.T) {
		e := newHarness(t).start()
		if _, err := e.Steer(context.Background(), "", "x"); err == nil {
			t.Fatal("empty session")
		}
		if _, err := e.Steer(context.Background(), "s", "  "); err == nil {
			t.Fatal("blank text")
		}
	})
}

// steeringRows counts the store's steering rows with a status.
func steeringRows(t *testing.T, h *harness, sessionID, status string) int {
	t.Helper()
	rows, _ := h.st.Events(sessionID, "", 200)
	n := 0
	for _, r := range rows {
		var p domain.TimelineEvent
		_ = json.Unmarshal([]byte(r.Payload), &p)
		if p.Steering != nil && p.Steering.Status == status {
			n++
		}
	}
	return n
}

func TestWithdrawQueuedSteering(t *testing.T) {
	h := newHarness(t, scriptStep{block: true, calls: []schema.ToolCall{{ID: "s1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta help")}}}}, scriptStep{text: "completed"})
	h.start()
	session := "withdraw-steering"
	ch, err := h.engine.RunGoal(t.Context(), domain.GoalRequest{SessionID: session, Goal: "wait", Model: "fake/m"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return h.model.callCount() == 1 })
	if _, err := h.engine.Steer(t.Context(), session, "withdraw this exact instruction"); err != nil {
		t.Fatal(err)
	}
	rows, err := h.st.Events(session, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	for _, row := range rows {
		var event domain.TimelineEvent
		if json.Unmarshal([]byte(row.Payload), &event) == nil && event.Steering != nil && event.Steering.Status == "queued" {
			id = event.Steering.SubmissionID
		}
	}
	if id == "" {
		t.Fatal("missing queued receipt")
	}
	if ok, err := h.engine.WithdrawSteering(t.Context(), session, id); err != nil || !ok {
		t.Fatalf("withdraw = %v %v", ok, err)
	}
	if ok, err := h.engine.WithdrawSteering(t.Context(), session, id); err != nil || ok {
		t.Fatalf("repeat = %v %v", ok, err)
	}
	close(h.model.release)
	drain(t, ch)
	rows, err = h.st.Events(session, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	var withdrawn bool
	for _, row := range rows {
		var event domain.TimelineEvent
		if json.Unmarshal([]byte(row.Payload), &event) != nil || event.Steering == nil || event.Steering.SubmissionID != id {
			continue
		}
		if event.Steering.Status == "withdrawn" {
			withdrawn = true
		} else if event.Steering.Status != "queued" {
			t.Fatalf("withdrawn instruction got another outcome %s", event.Steering.Status)
		}
	}
	if !withdrawn {
		t.Fatal("missing durable withdrawal")
	}
	h.model.mu.Lock()
	defer h.model.mu.Unlock()
	for _, req := range h.model.requests {
		for _, message := range req {
			if strings.Contains(message.Content, "withdraw this exact instruction") {
				t.Fatal("withdrawn text reached provider")
			}
		}
	}
}

func TestGuardedSteerRejectsDifferentAttempt(t *testing.T) {
	h := newHarness(t, scriptStep{block: true, calls: []schema.ToolCall{{ID: "s1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta help")}}}}, scriptStep{text: "done"})
	h.start()
	session := "guarded-steer"
	ch, err := h.engine.RunGoal(t.Context(), domain.GoalRequest{SessionID: session, Goal: "wait", Model: "fake/m"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return h.model.callCount() == 1 })
	id := h.engine.CancellableRunID(session)
	if id == "" {
		t.Fatal("missing run attempt")
	}
	if _, err := h.engine.SteerRun(t.Context(), session, "old update", "old-attempt"); !errors.Is(err, domain.ErrNoLiveRun) {
		t.Fatalf("stale update: %v", err)
	}
	if depth, err := h.engine.SteerRun(t.Context(), session, "current update", id); err != nil || depth != 1 {
		t.Fatalf("current update: %d %v", depth, err)
	}
	close(h.model.release)
	drain(t, ch)
}
