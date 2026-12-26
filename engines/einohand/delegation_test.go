package einohand

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/sysprompt"
	"zbot/zh/domain"
)

// Delegation (40a): `karta delegate run --agent NAME -- TASK` starts a
// specialist — a separate execution in the parent's session, with its own
// context — and `wait`, `status` and `cancel` act on it. The child's
// answer folds back through `wait`; cancelling the parent cancels and
// joins its children before the parent closes.

var childIDPattern = regexp.MustCompile(`(exec-child-\S+)`)

func reviewerAgent() registry.AgentSpec {
	return registry.AgentSpec{Name: "reviewer", SystemPrompt: "You are a reviewer.", Description: "Reviews plans for flaws", MaxDepth: 0}
}

func muteAgent() registry.AgentSpec {
	return registry.AgentSpec{Name: "mute", SystemPrompt: "You say nothing."} // no description: not offered for delegation
}

// react answers a request from itself (a step whose call needs what the
// previous tool returned).
func react(fn func(msgs []*schema.Message) *schema.Message) scriptStep {
	return scriptStep{react: fn}
}

func bashCall(id, command string) *schema.Message {
	return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: id, Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(command)}}}}
}

func lastToolResult(msgs []*schema.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i] != nil && msgs[i].Role == schema.Tool {
			return msgs[i].Content
		}
	}
	return ""
}

func childID(msgs []*schema.Message) string {
	m := childIDPattern.FindStringSubmatch(lastToolResult(msgs))
	if m == nil {
		return "exec-child-missing"
	}
	return m[1]
}

// waitStep is the `karta delegate wait` for the child the previous step
// started.
func waitStep(id string, timeout int) scriptStep {
	return react(func(msgs []*schema.Message) *schema.Message {
		return bashCall(id, "karta delegate wait "+childID(msgs)+" --timeout "+strconv.Itoa(timeout))
	})
}

// delegationHarness is a root under a roster that may delegate: the
// parent's model is the harness's, a child's is `child` (chosen by the run
// scope's agent).
func delegationHarness(t *testing.T, maxSteps int, cfg Delegation, parent, child []scriptStep, agents ...registry.AgentSpec) *harness {
	t.Helper()
	sh := &scriptShell{}
	h := newHarness(t, parent...)
	h.tools = []domain.Tool{sh}
	h.hooks = &fakeHooks{}
	h.child = &fakeModel{script: child, release: make(chan struct{})}
	base := t.TempDir()
	h.runDir = func(sid string) string { return base + "/runs/" + sid }
	roster := registry.Snapshot{Agents: map[string]registry.AgentSpec{}}
	for _, a := range agents {
		roster.Agents[a.Name] = a
	}
	h.engine = New(Deps{Providers: fakeProviders{}, Store: h.st, MaxSteps: maxSteps, Tools: fakeProvider{tools: h.tools}, RunDir: h.runDir, Hooks: h.hooks,
		Snapshot:   func() registry.Snapshot { return roster },
		Delegation: cfg,
		NewModel: func(ctx context.Context, _ providers.Provider, _, _ string) (model.ToolCallingChatModel, error) {
			if sc, ok := domain.RunScopeFrom(ctx); ok && sc.Agent != "" {
				if _, named := roster.Agents[sc.Agent]; named {
					return h.child, nil
				}
			}
			return h.model, nil
		}})
	return h
}

func byKind(events []domain.TimelineEvent, kind domain.TimelineEventKind) []domain.TimelineEvent {
	var out []domain.TimelineEvent
	for _, ev := range events {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

func indexOf(events []domain.TimelineEvent, id string) int {
	for i, ev := range events {
		if ev.ID == id {
			return i
		}
	}
	return -1
}

func requestsMentioning(f *fakeModel, needle string) []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []int
	for i, req := range f.requests {
		for _, m := range req {
			if m != nil && strings.Contains(m.Content, needle) {
				out = append(out, i)
				break
			}
		}
	}
	return out
}

// TestDelegateRunFoldsTheChildsAnswerBack: the child runs as its own
// execution in the parent's session, its frames attributed to it and
// nested under the delegation, and `wait` returns its answer.
func TestDelegateRunFoldsTheChildsAnswerBack(t *testing.T) {
	parent := []scriptStep{
		toolStep("c1", "karta delegate run --agent reviewer -- review the plan"),
		waitStep("c2", 10),
		react(func(msgs []*schema.Message) *schema.Message {
			return &schema.Message{Role: schema.Assistant, Content: "root: " + lastToolResult(msgs)}
		}),
	}
	child := []scriptStep{toolStep("k1", "echo child-internal-tool-output"), scriptStep{text: "the review: three flaws"}}
	h := delegationHarness(t, 6, Delegation{MaxDepth: 1, MaxChildren: 3}, parent, child, reviewerAgent())
	ch, err := h.run(context.Background(), "the root goal")
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, ch)
	if last := events[len(events)-1]; last.Kind != domain.EventSession || last.Text != "run completed" {
		t.Fatalf("terminal = %s %q", last.Kind, last.Text)
	}
	started := byKind(events, domain.EventDelegationStarted)
	if len(started) != 1 {
		t.Fatalf("delegation_started events: %d", len(started))
	}
	s := started[0].Delegation
	if s == nil || !strings.HasPrefix(s.ExecutionID, "exec-child-reviewer-") || s.ChildAgent != "reviewer" || s.Task != "review the plan" || s.CallID != "c1" {
		t.Fatalf("delegation_started: %+v", s)
	}
	done := byKind(events, domain.EventDelegationCompleted)
	if len(done) != 1 || done[0].Delegation == nil || done[0].Delegation.ExecutionID != s.ExecutionID || done[0].Delegation.Status != "completed" || done[0].Delegation.TokensIn == 0 {
		t.Fatalf("delegation_completed: %+v", done)
	}
	// the child's frames: attributed to the child's execution and agent, nested under the delegation, between started and completed
	var childFrames int
	for i, ev := range events {
		if ev.ExecutionID != s.ExecutionID {
			continue
		}
		childFrames++
		if ev.Agent != "reviewer" || ev.ParentID != started[0].ID || i > indexOf(events, done[0].ID) {
			t.Fatalf("child frame out of place: %d %+v", i, ev)
		}
		if ev.Kind == domain.EventSession {
			t.Fatalf("a child closed or opened the session mid-run: %+v", ev) // its end is the delegation_completed frame (review round 1, P1-1)
		}
	}
	if childFrames < 3 { // the task, the shell step's call, its answer
		t.Fatalf("child frames: %d", childFrames)
	}
	sid := "s-" + t.Name()
	kids, err := h.st.ChildExecutions(sid, "exec-root-"+sid)
	if err != nil || len(kids) != 1 || kids[0].Agent != "reviewer" || kids[0].Status != "completed" || kids[0].Task != "review the plan" {
		t.Fatalf("children: %+v %v", kids, err)
	}
	rows, _ := h.st.Replay(sid, 0, 200)
	var waitRow, rootAnswer string
	for _, r := range rows {
		if r.Role == "tool" && r.ToolCallID == "c2" {
			waitRow = r.Content
		}
		if r.ExecutionID == "exec-root-"+sid && r.Role == "assistant" && r.ToolCalls == "" {
			rootAnswer = r.Content
		}
	}
	if !strings.Contains(waitRow, "the review: three flaws") || !strings.Contains(rootAnswer, "the review: three flaws") {
		t.Fatalf("wait = %q; root answer = %q", waitRow, rootAnswer)
	}
	// the child's answer is its own last tool-free row; the parent's own rows carry no child row
	if a, _ := h.st.ChildAnswer(sid, s.ExecutionID); a != "the review: three flaws" {
		t.Fatalf("child answer = %q", a)
	}
	// the root was told it may delegate (the standing note: the lesson of 35c)
	if n := requestsMentioning(h.model, "`karta help delegate` lists the agents"); len(n) == 0 {
		t.Fatal("no root request carried the delegation note")
	}
	// hooks see the delegation under its inner name
	for _, he := range h.hooks.events() {
		if he.Event == domain.HookPreToolUse && he.ToolName == "delegate_run" {
			return
		}
	}
	t.Fatal("no pre-tool hook ran for delegate_run")
}

// TestTheChildSeesOnlyItsBriefAndTheRootOnlyTheAnswer: the child's context
// is its agent body and its task — never the root's goal or rows; the
// root's requests carry the child's answer (through `wait`) and none of
// the child's own rows — in this run and in the session's next one.
func TestTheChildSeesOnlyItsBriefAndTheRootOnlyTheAnswer(t *testing.T) {
	parent := []scriptStep{
		toolStep("c1", "karta delegate run --agent reviewer -- review the plan"),
		waitStep("c2", 10),
		toolStep("c3", "echo parent-internal-output"),
		scriptStep{text: "first answer"},
		scriptStep{text: "second answer"}, // the follow-up goal in the same session
	}
	child := []scriptStep{toolStep("k1", "echo child-internal-tool-output"), scriptStep{text: "child-final-answer"}}
	h := delegationHarness(t, 8, Delegation{MaxDepth: 1, MaxChildren: 3}, parent, child, reviewerAgent())
	if events := drain(t, mustRun(t, h, "the root goal")); events[len(events)-1].Text != "run completed" {
		t.Fatalf("terminal = %q", events[len(events)-1].Text)
	}
	drain(t, mustRun(t, h, "and again"))
	if len(h.child.requests) != 2 {
		t.Fatalf("child requests: %d", len(h.child.requests))
	}
	for i, req := range h.child.requests {
		blob := requestText(req)
		if !strings.Contains(blob, "You are a reviewer.") || !strings.Contains(blob, "review the plan") {
			t.Fatalf("child request %d lacks its brief:\n%s", i, blob)
		}
		if strings.Contains(blob, "the root goal") || strings.Contains(blob, "parent-internal-output") {
			t.Fatalf("child request %d carries the root's words:\n%s", i, blob)
		}
	}
	// the root's requests: never the child's own rows; the answer only once `wait` returned it
	if n := requestsMentioning(h.model, "child-internal-tool-output"); len(n) != 0 {
		t.Fatalf("root requests carrying the child's tool output: %v", n)
	}
	mentions := requestsMentioning(h.model, "child-final-answer")
	// requests: 0 goal, 1 after run, 2 after wait (the answer), 3 after echo, 4 the second goal's first request
	if len(mentions) == 0 || mentions[0] < 2 {
		t.Fatalf("root requests carrying the child's answer: %v", mentions)
	}
	for _, i := range mentions {
		if i == 1 {
			t.Fatal("the root saw the child's answer before `wait` returned it")
		}
	}
}

func requestText(msgs []*schema.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		if m != nil {
			b.WriteString(m.Content)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func mustRun(t *testing.T, h *harness, goal string) <-chan domain.TimelineEvent {
	t.Helper()
	ch, err := h.run(context.Background(), goal)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

// TestCancellingTheParentCancelsTheChild: `Cancel` on the root's session
// ends its children first — their completion precedes the root's terminal
// frame — and none is left running. (A run outlives its caller's context:
// `Engine.Cancel` is the seam.)
func TestCancellingTheParentCancelsTheChild(t *testing.T) {
	block := scriptStep{block: true}
	h := delegationHarness(t, 6, Delegation{MaxDepth: 1, MaxChildren: 3},
		[]scriptStep{toolStep("c1", "karta delegate run --agent reviewer -- a long review"), block}, []scriptStep{block}, reviewerAgent())
	sid := "s-" + t.Name()
	ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: sid, Goal: "the root goal", Model: "fake/m"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if kids, _ := h.st.ChildExecutions(sid, "exec-root-"+sid); len(kids) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the child was never admitted")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := h.engine.Cancel(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	events := drain(t, ch)
	if last := events[len(events)-1]; last.Kind != domain.EventSession || last.Text != "run cancelled" {
		t.Fatalf("terminal = %s %q", last.Kind, last.Text)
	}
	done := byKind(events, domain.EventDelegationCompleted)
	if len(done) != 1 || done[0].Delegation.Status != "cancelled" || indexOf(events, done[0].ID) > len(events)-2 {
		t.Fatalf("the child's completion did not precede the root's terminal: %+v", done)
	}
	kids, _ := h.st.ChildExecutions(sid, "exec-root-"+sid)
	if len(kids) != 1 || kids[0].Status != "cancelled" {
		t.Fatalf("children: %+v", kids)
	}
}

// TestDelegateWaitTimesOutWithoutCancelling: a wait that times out leaves
// the child running; the children cap refuses a further launch as busy;
// the root's own end cancels and joins what is left.
func TestDelegateWaitTimesOutWithoutCancelling(t *testing.T) {
	parent := []scriptStep{
		toolStep("c1", "karta delegate run --agent reviewer -- a long review"),
		waitStep("c2", 1),
		react(func(msgs []*schema.Message) *schema.Message {
			return bashCall("c3", "karta delegate status "+childID(msgs))
		}),
		toolStep("c4", "karta delegate status exec-child-nope"), // another run's child, or none: not this run's to read
		toolStep("c5", "karta delegate run --agent reviewer -- a second review"),
		scriptStep{text: "done waiting"},
	}
	h := delegationHarness(t, 8, Delegation{MaxDepth: 1, MaxChildren: 1}, parent, []scriptStep{{block: true}}, reviewerAgent())
	events := drain(t, mustRun(t, h, "the root goal"))
	if last := events[len(events)-1]; last.Text != "run completed" {
		t.Fatalf("terminal = %q", last.Text)
	}
	sid := "s-" + t.Name()
	rows, _ := h.st.Replay(sid, 0, 200)
	outs := map[string]string{}
	for _, r := range rows {
		if r.Role == "tool" {
			outs[r.ToolCallID] = r.Content
		}
	}
	if !strings.Contains(outs["c2"], "still running") || !strings.Contains(outs["c3"], "running") {
		t.Fatalf("wait = %q; status = %q", outs["c2"], outs["c3"])
	}
	if !strings.Contains(outs["c4"], "[invalid_input]") || !strings.Contains(outs["c4"], "no child") {
		t.Fatalf("a child that is not this run's: %q", outs["c4"])
	}
	if !strings.Contains(outs["c5"], "busy") {
		t.Fatalf("a second child over the cap: %q", outs["c5"])
	}
	done := byKind(events, domain.EventDelegationCompleted)
	if len(done) != 1 || done[0].Delegation.Status != "cancelled" {
		t.Fatalf("the child left running at the root's end: %+v", done)
	}
}

// TestDelegateRefusalsAreTyped: what the model can get wrong comes back as
// a refusal it can read, naming what to do — and nothing starts.
func TestDelegateRefusalsAreTyped(t *testing.T) {
	parent := []scriptStep{
		toolStep("c1", "karta delegate run --agent nobody -- x"),
		toolStep("c2", "karta delegate run --agent mute -- x"),
		toolStep("c3", "karta delegate wait exec-child-nope"),
		toolStep("c4", "karta delegate status exec-child-nope"),
		toolStep("c5", "karta delegate cancel exec-child-nope"),
		toolStep("c6", "karta delegate run --agent reviewer"),
		scriptStep{text: "refused, as expected"},
	}
	h := delegationHarness(t, 8, Delegation{MaxDepth: 1, MaxChildren: 3}, parent, nil, reviewerAgent(), muteAgent())
	drain(t, mustRun(t, h, "the root goal"))
	sid := "s-" + t.Name()
	rows, _ := h.st.Replay(sid, 0, 200)
	outs := map[string]string{}
	for _, r := range rows {
		if r.Role == "tool" {
			outs[r.ToolCallID] = r.Content
		}
	}
	for id, want := range map[string][]string{
		"c1": {"[not_offered]", "nobody", "reviewer"},
		"c2": {"[not_offered]", "mute", "no description"},
		"c3": {"[invalid_input]", "exec-child-nope", "delegate run"},
		"c4": {"[invalid_input]", "exec-child-nope"},
		"c5": {"[invalid_input]", "exec-child-nope"},
		"c6": {"[invalid_input]"},
	} {
		for _, w := range want {
			if !strings.Contains(outs[id], w) {
				t.Fatalf("%s = %q (want %q)", id, outs[id], w)
			}
		}
	}
	if kids, _ := h.st.ChildExecutions(sid, "exec-root-"+sid); len(kids) != 0 {
		t.Fatalf("a refusal started a child: %+v", kids)
	}
}

// TestADepthCapOfZeroOffersNoDelegation: the operator's hold is honest —
// `karta help` lists no delegate verb and the word is refused — and a
// child, whatever the cap, is never offered delegation itself.
func TestADepthCapOfZeroOffersNoDelegation(t *testing.T) {
	h := delegationHarness(t, 4, Delegation{MaxDepth: 0, MaxChildren: 3},
		[]scriptStep{toolStep("c1", "karta help"), toolStep("c2", "karta delegate run --agent reviewer -- x"), scriptStep{text: "alone"}}, nil, reviewerAgent())
	events := drain(t, mustRun(t, h, "the root goal"))
	if last := events[len(events)-1]; last.Text != "run completed" {
		t.Fatalf("terminal = %q", last.Text)
	}
	sid := "s-" + t.Name()
	rows, _ := h.st.Replay(sid, 0, 200)
	var help, refused string
	for _, r := range rows {
		switch r.ToolCallID {
		case "c1":
			help = r.Content
		case "c2":
			refused = r.Content
		}
	}
	if strings.Contains(help, "karta delegate") || !strings.Contains(refused, "[not_available]") {
		t.Fatalf("help lists delegation under a zero cap, or the verb is not refused:\n%s\n%s", help, refused)
	}
	// a child never delegates, whatever the cap: its own `karta help` has no delegate line and the verb is refused
	h2 := delegationHarness(t, 6, Delegation{MaxDepth: 2, MaxChildren: 3},
		[]scriptStep{toolStep("c1", "karta delegate run --agent reviewer -- look"), waitStep("c2", 10), scriptStep{text: "ok"}},
		[]scriptStep{toolStep("k1", "karta help"), toolStep("k2", "karta delegate run --agent reviewer -- nested"), scriptStep{text: "looked"}}, reviewerAgent())
	drain(t, mustRun(t, h2, "the root goal"))
	if len(h2.child.requests) < 2 {
		t.Fatalf("child requests: %d", len(h2.child.requests))
	}
	last := h2.child.requests[len(h2.child.requests)-1]
	toolResults := map[string]bool{}
	for _, m := range last {
		if m != nil && m.Role == schema.Tool {
			toolResults[m.Content] = true
		}
	}
	for out := range toolResults {
		if strings.Contains(out, "karta delegate ") && !strings.Contains(out, "[not_available]") {
			t.Fatalf("the child was offered delegation:\n%s", out)
		}
	}
	if n := requestsMentioning(h2.child, "You are a reviewer."); n == nil {
		t.Fatal("no child ran")
	}
}

// TestAStragglerChildDoesNotTakeTheParentDown (review round 1, P0-1): a
// child whose model call ignores its context outlives the parent's join;
// the parent closes cleanly, and the child's completion is still recorded
// — never a send on the closed channel.
func TestAStragglerChildDoesNotTakeTheParentDown(t *testing.T) {
	oldJoin, oldExit := childJoinBudget, exitBudget
	childJoinBudget, exitBudget = 300*time.Millisecond, 150*time.Millisecond // the join outlasts the exit's budget: the exit's own must start only afterwards (review round 2, P1-1)
	t.Cleanup(func() { childJoinBudget, exitBudget = oldJoin, oldExit })
	release := make(chan struct{})
	var releaseOnce sync.Once
	var h *harness
	h = delegationHarness(t, 6, Delegation{MaxDepth: 1, MaxChildren: 3},
		[]scriptStep{toolStep("c1", "karta delegate run --agent reviewer -- a long review"), react(func([]*schema.Message) *schema.Message {
			for h.child.callCount() == 0 { // the child is inside its (stubborn) model call before the parent ends
				time.Sleep(5 * time.Millisecond)
			}
			return &schema.Message{Role: schema.Assistant, Content: "not waiting"}
		})},
		[]scriptStep{{block: true, stubborn: true, release: release}}, reviewerAgent())
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) }) // never a leaked child goroutine — released before the harness's cleanups
	events := drain(t, mustRun(t, h, "the root goal"))
	if last := events[len(events)-1]; last.Kind != domain.EventSession || last.Text != "run completed" {
		t.Fatalf("terminal = %s %q", last.Kind, last.Text)
	}
	sid := "s-" + t.Name()
	kids, _ := h.st.ChildExecutions(sid, "exec-root-"+sid)
	if len(kids) != 1 || kids[0].Status != "running" {
		t.Fatalf("the straggler: %+v", kids)
	}
	releaseOnce.Do(func() { close(release) }) // the stubborn call returns long after the parent's stream closed
	deadline := time.Now().Add(5 * time.Second)
	for {
		kids, _ = h.st.ChildExecutions(sid, "exec-root-"+sid)
		done, _ := h.st.LatestEventOfKind(sid, string(domain.EventDelegationCompleted))
		if kids[0].Status != "running" && done != nil {
			break // the row closed AND the completion is on the Timeline
		}
		if time.Now().After(deadline) {
			t.Fatalf("the straggler never closed: %+v (completion recorded: %v)", kids[0], done != nil)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// the exit's own budget began AFTER the join: the session-end hook ran with a live context
	if err := h.hooks.lastCtxErr(domain.HookSessionEnd); err != nil {
		t.Fatalf("the session-end hook ran with an expired context: %v", err)
	}
}

// TestForwardEndsWithItsContext (review round 2, P0-1): a frame forwarded
// on the driver's own goroutine never blocks past its context's end — a
// stream nobody drains must not hold the driver — and stops for good once
// the stream closed.
func TestForwardEndsWithItsContext(t *testing.T) {
	ch := make(chan domain.TimelineEvent, 1)
	ch <- domain.TimelineEvent{} // full
	d := &delegator{rc: runScope{events: ch}, streamClosing: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		d.forward(ctx, domain.TimelineEvent{})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("forward blocked past its context's end on a full stream")
	}
	d.closeStream()
	closed := make(chan struct{})
	go func() {
		d.forward(context.Background(), domain.TimelineEvent{})
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("forward blocked on a closed stream with a live context")
	}
}

// TestTheChildrenCapHoldsUnderParallelLaunches (review round 1, P0-2):
// two launches at once through the run's bridge — a script's two `karta`
// calls — cannot both pass a cap of one.
func TestTheChildrenCapHoldsUnderParallelLaunches(t *testing.T) {
	admissionHook = func() { time.Sleep(400 * time.Millisecond) } // a launch sits between its record and its count for this long
	t.Cleanup(func() { admissionHook = nil })
	h := delegationHarness(t, 6, Delegation{MaxDepth: 1, MaxChildren: 1},
		// the second launch keeps trying while the first sits between its record and its count
		// whichever launch loses the race for the slot is the refused one: its exit code is what the script reports
		[]scriptStep{toolStep("c1", "( karta delegate run --agent reviewer -- first & p=$!; last=0; for i in $(seq 10); do karta delegate run --agent reviewer -- second && { last=0; break; }; last=$?; sleep 0.1; done; wait \"$p\"; f=$?; [ \"$last\" -eq 0 ] && last=$f; echo \"last=$last\" ); echo launched"), scriptStep{text: "done"}},
		[]scriptStep{{block: true}}, reviewerAgent())
	events := drain(t, mustRun(t, h, "the root goal"))
	if last := events[len(events)-1]; last.Text != "run completed" {
		t.Fatalf("terminal = %q", last.Text)
	}
	sid := "s-" + t.Name()
	kids, _ := h.st.ChildExecutions(sid, "exec-root-"+sid)
	if len(kids) != 1 {
		t.Fatalf("children under a cap of one: %+v", kids)
	}
	if n := len(byKind(events, domain.EventDelegationStarted)); n != 1 {
		t.Fatalf("delegation_started events: %d", n)
	}
	// the refused launch is a TYPED refusal for a script too: bridge exit 3, never 1
	rows, _ := h.st.Replay(sid, 0, 200)
	var shellOut string
	for _, r := range rows {
		if r.Role == "tool" && r.ToolCallID == "c1" {
			shellOut = r.Content
		}
	}
	if !strings.Contains(shellOut, "last=3") {
		t.Fatalf("the capped launch's exit code for a script: %q", shellOut)
	}
}

// TestDelegationPassesTheRootAgentAllowlist (review round 2, round-1 P1-3):
// a root agent whose `tools` names no delegate verb is offered none and
// told nothing — the verbs are capabilities like any other.
func TestDelegationPassesTheRootAgentAllowlist(t *testing.T) {
	root := registry.AgentSpec{Name: "coordinator", Type: registry.AgentWard, Ward: "work", SystemPrompt: "You coordinate.", Description: "Coordinates", Tools: []string{"read"}}
	h := delegationHarness(t, 6, Delegation{MaxDepth: 1, MaxChildren: 3},
		[]scriptStep{toolStep("c1", "karta help"), toolStep("c2", "karta help delegate"), toolStep("c3", "karta delegate run --agent reviewer -- x"), scriptStep{text: "done"}},
		nil, reviewerAgent(), root)
	h.agent = &root // the root runs AS this agent
	drain(t, mustRun(t, h, "the root goal"))
	sid := "s-" + t.Name()
	rows, _ := h.st.Replay(sid, 0, 200)
	outs := map[string]string{}
	for _, r := range rows {
		if r.Role == "tool" {
			outs[r.ToolCallID] = r.Content
		}
	}
	if strings.Contains(outs["c1"], "karta delegate") || strings.Contains(outs["c2"], "Agents this run may delegate to") {
		t.Fatalf("a root agent without the verbs is shown them:\n%s\n%s", outs["c1"], outs["c2"])
	}
	if !strings.Contains(outs["c2"], "no karta delegate verbs are offered") || !strings.Contains(outs["c3"], "[not_offered]") {
		t.Fatalf("the verbs must be refused as not offered: %q; %q", outs["c2"], outs["c3"])
	}
	if n := requestsMentioning(h.model, "`karta help delegate` lists the agents"); len(n) != 0 {
		t.Fatal("a root agent without the verbs was told it may delegate")
	}
}

// TestEachDelegateVerbHasItsHelp (review round 2, round-1 P1-4): the help
// footer promises `karta help VERB` for a verb's arguments — the delegate
// verbs keep the promise.
func TestEachDelegateVerbHasItsHelp(t *testing.T) {
	h := delegationHarness(t, 16, Delegation{MaxDepth: 1, MaxChildren: 3},
		[]scriptStep{
			toolStep("c1", "karta help delegate run"), toolStep("c2", "karta delegate wait --help"), toolStep("c3", "karta help delegate status"),
			toolStep("c4", "karta help delegate"), toolStep("c5", "karta help delegate read"), toolStep("c6", "karta delegate read --help"),
			toolStep("c7", "karta delegate read exec-child-x --offset -1"), toolStep("c8", "karta delegate read exec-child-x --offset many"),
			toolStep("c9", "karta delegate read exec-child-x --json {}"), toolStep("c10", "karta delegate read exec-child-x --"),
			toolStep("c11", "karta delegate status exec-child-x -- "), scriptStep{text: "done"},
		}, nil, reviewerAgent())
	drain(t, mustRun(t, h, "the root goal"))
	sid := "s-" + t.Name()
	rows, _ := h.st.Replay(sid, 0, 200)
	outs := map[string]string{}
	for _, r := range rows {
		if r.Role == "tool" {
			outs[r.ToolCallID] = r.Content
		}
	}
	for id, want := range map[string]string{"c1": "karta delegate run --agent NAME -- TASK", "c2": "karta delegate wait ID [--timeout SECONDS]", "c3": "karta delegate status ID"} {
		if !strings.HasPrefix(outs[id], want) {
			t.Fatalf("%s = %q (want help starting %q)", id, outs[id], want)
		}
	}
	if !strings.Contains(outs["c4"], "reviewer — Reviews plans for flaws") {
		t.Fatalf("the family help lists the agents: %q", outs["c4"])
	}
	for _, id := range []string{"c5", "c6"} {
		if !strings.HasPrefix(outs[id], "karta delegate read ID [--offset BYTES]") {
			t.Fatalf("%s = %q (want read's help)", id, outs[id])
		}
	}
	for id, want := range map[string]string{"c7": "--offset takes a byte count", "c8": "--offset takes a byte count", "c9": "takes the child's id", "c10": "takes the child's id", "c11": "takes the child's id"} {
		if !strings.HasPrefix(outs[id], "[invalid_input]") || !strings.Contains(outs[id], want) {
			t.Fatalf("%s = %q (want a refusal: %s)", id, outs[id], want)
		}
	}
}

// TestAChildFiresNoSessionHookAndCancelWaitsItsTime (review round 2,
// round-1 P1-1/P1-5): the session hooks fire once for the session, never
// for a child; a `cancel` whose child cannot stop in time says so.
func TestAChildFiresNoSessionHookAndCancelWaitsItsTime(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	oldJoin, oldExit := childJoinBudget, exitBudget
	childJoinBudget, exitBudget = 200*time.Millisecond, 200*time.Millisecond // the stuck child must not hold the parent's exit past the drain's patience
	t.Cleanup(func() { childJoinBudget, exitBudget = oldJoin, oldExit })
	var h *harness
	h = delegationHarness(t, 6, Delegation{MaxDepth: 1, MaxChildren: 3},
		[]scriptStep{toolStep("c1", "karta delegate run --agent reviewer -- a long review"), react(func(msgs []*schema.Message) *schema.Message {
			for h.child.callCount() == 0 {
				time.Sleep(5 * time.Millisecond)
			}
			return bashCall("c2", "karta delegate cancel "+childID(msgs))
		}), scriptStep{text: "done"},
			// a later run of the session reads the cancelled child: no answer, and it says so
			react(func(msgs []*schema.Message) *schema.Message {
				return bashCall("c9", "karta delegate read "+childIDPattern.FindString(requestText(msgs)))
			}), scriptStep{text: "read again"}},
		[]scriptStep{{block: true, stubborn: true, release: release}}, reviewerAgent())
	t.Cleanup(func() { once.Do(func() { close(release) }) }) // released before the harness's cleanups
	drain(t, mustRun(t, h, "the root goal"))
	sid := "s-" + t.Name()
	rows, _ := h.st.Replay(sid, 0, 200)
	var cancelRow string
	for _, r := range rows {
		if r.Role == "tool" && r.ToolCallID == "c2" {
			cancelRow = r.Content
		}
	}
	if !strings.Contains(cancelRow, "cancelling") {
		t.Fatalf("a cancel the child did not answer in time: %q", cancelRow)
	}
	// the child settles before the counts: its own exit path runs (and fires no session hook), and no goroutine outlives the harness
	once.Do(func() { close(release) })
	deadline := time.Now().Add(5 * time.Second)
	for {
		kids, _ := h.st.ChildExecutions(sid, "exec-root-"+sid)
		done, _ := h.st.LatestEventOfKind(sid, string(domain.EventDelegationCompleted))
		if len(kids) == 1 && kids[0].Status != "running" && done != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the cancelled child never settled: %+v", kids)
		}
		time.Sleep(10 * time.Millisecond)
	}
	starts, ends := 0, 0
	for _, he := range h.hooks.events() {
		if he.Event == domain.HookSessionStart {
			starts++
		}
		if he.Event == domain.HookSessionEnd {
			ends++
		}
	}
	if starts != 1 || ends != 1 { // the root's own, once each: the child, though it ran its whole exit, fired none
		t.Fatalf("session hooks: %d starts, %d ends — the child fired the session's", starts, ends)
	}
	drain(t, mustRun(t, h, "and read it"))
	rows, _ = h.st.Replay(sid, 0, 300)
	seenRead := false
	for _, r := range rows {
		if r.Role == "tool" && r.ToolCallID == "c9" {
			seenRead = true
			if !strings.Contains(r.Content, "cancelled") || !strings.Contains(r.Content, "no answer to read") {
				t.Fatalf("a cancelled child read: %q", r.Content)
			}
		}
	}
	if !seenRead {
		t.Fatal("the later run never read the cancelled child")
	}
}

// TestDelegateReadPagesTheAnswer (40b): a long answer comes back in
// pages — `wait` returns its head and says where to read on, `read`
// pages it without splitting a character — and a later run of the same
// session reads it again, while `wait` stays bound to the run that
// started the child.
func TestDelegateReadPagesTheAnswer(t *testing.T) {
	const page = 4096
	answer := "x" + strings.Repeat("é", 9000) // 18,001 bytes: every page edge falls inside a two-byte rune
	child := []scriptStep{scriptStep{text: answer}}
	read := func(id, call string, offset int) scriptStep {
		cmd := "karta delegate read " + id
		if offset > 0 {
			cmd += " --offset " + strconv.Itoa(offset)
		}
		return react(func(msgs []*schema.Message) *schema.Message {
			return bashCall(call, strings.ReplaceAll(cmd, "CHILD", childID(msgs)))
		})
	}
	parent := []scriptStep{
		toolStep("c1", "karta delegate run --agent reviewer -- a long review"),
		waitStep("c2", 10),
		read("CHILD", "c3", 0), read("CHILD", "c4", page), read("CHILD", "c5", 999999), read("exec-child-nope", "c6", 0),
		scriptStep{text: "first answer"},
		// the next goal in the same session: the child is history now
		react(func(msgs []*schema.Message) *schema.Message {
			id := childIDPattern.FindString(requestText(msgs))
			return bashCall("c7", "karta delegate wait "+id)
		}),
		react(func(msgs []*schema.Message) *schema.Message {
			id := childIDPattern.FindString(requestText(msgs))
			return bashCall("c8", "karta delegate read "+id+" --offset "+strconv.Itoa(3*page))
		}),
		scriptStep{text: "second answer"},
	}
	h := delegationHarness(t, 10, Delegation{MaxDepth: 1, MaxChildren: 3}, parent, child, reviewerAgent())
	drain(t, mustRun(t, h, "the root goal"))
	drain(t, mustRun(t, h, "and again"))
	sid := "s-" + t.Name()
	rows, _ := h.st.Replay(sid, 0, 300)
	outs := map[string]string{}
	for _, r := range rows {
		if r.Role == "tool" {
			outs[r.ToolCallID] = r.Content
		}
	}
	id := childIDPattern.FindString(outs["c1"])
	// wait: the head of the answer and where to read on (a page edge never splits a character)
	head := runeStart(answer, maxChildAnswer)
	if !strings.Contains(outs["c2"], fmt.Sprintf("the first %d of %d bytes", head, len(answer))) || !strings.Contains(outs["c2"], "karta delegate read "+id+" --offset "+strconv.Itoa(head)) {
		t.Fatalf("wait = %.300q", outs["c2"])
	}
	p1 := runeStart(answer, page)    // the first page backs up off the rune it would split
	p2 := runeStart(answer, p1+page) // so does the second, from where the first ended
	p4 := runeStart(answer, 3*page)  // an offset the model picks lands inside a rune too
	p4e := runeStart(answer, p4+page)
	for call, want := range map[string]string{
		"c3": fmt.Sprintf("bytes 0–%d of %d", p1, len(answer)),
		"c4": fmt.Sprintf("bytes %d–%d of %d", p1, p2, len(answer)),
		"c5": "the end",
		"c8": fmt.Sprintf("bytes %d–%d of %d", p4, p4e, len(answer)),
	} {
		if !strings.Contains(outs[call], want) {
			t.Fatalf("%s = %.300q (want %q)", call, outs[call], want)
		}
	}
	for call, size := range map[string]int{"c3": p1, "c4": p2 - p1, "c8": p4e - p4} { // a page is whole runes of the answer, under its one header line
		body := outs[call][strings.Index(outs[call], "\n")+1:]
		if !utf8.ValidString(body) || strings.Trim(body, "xé") != "" || len(body) != size {
			t.Fatalf("%s: %d bytes (want %d) that are not the answer's runes", call, len(body), size)
		}
	}
	if !strings.Contains(outs["c6"], "[invalid_input]") || !strings.Contains(outs["c6"], "no child") {
		t.Fatalf("an unknown child: %q", outs["c6"])
	}
	if !strings.Contains(outs["c7"], "[invalid_input]") || !strings.Contains(outs["c7"], "no child") {
		t.Fatalf("a later run waited on another run's child: %q", outs["c7"])
	}
}

// TestAPageNeverLoopsOnInvalidBytes (review round 1, P2): a run of bytes
// no character starts on cannot make a page that points back at itself.
func TestAPageNeverLoopsOnInvalidBytes(t *testing.T) {
	oldSize := readPageSize
	readPageSize = 4 // shorter than the run of bytes no character starts on
	t.Cleanup(func() { readPageSize = oldSize })
	answer := strings.Repeat("\x80", 10) + "x"
	for offset, want := range map[int]string{0: "bytes 0–4 of 11] (next: karta delegate read exec-child-x --offset 4)", 4: "bytes 4–8 of 11] (next: karta delegate read exec-child-x --offset 8)", 8: "bytes 8–11 of 11] (the end of the answer)"} {
		if res := pagedAnswer("exec-child-x", answer, offset); !strings.Contains(res.Output, want) {
			t.Fatalf("the page at %d: %q (want %q)", offset, res.Output, want)
		}
	}
	if res := pagedAnswer("exec-child-x", "", 0); !strings.Contains(res.Output, "wrote no final answer") {
		t.Fatalf("an empty answer: %q", res.Output)
	}
	if res := pagedAnswer("exec-child-x", "abc", 3); !strings.Contains(res.Output, "bytes 3–3 of 3] (the end") {
		t.Fatalf("at the end: %q", res.Output)
	}
}

func TestWardAgentsReuseCompanionInTheirOwnSessions(t *testing.T) {
	for _, ward := range []string{"release", "platform"} {
		t.Run(ward, func(t *testing.T) {
			owner := registry.AgentSpec{Name: "owner", Type: registry.AgentWard, Ward: ward, WardDefault: true}
			reviewer := reviewerAgent()
			reviewer.Ward = "legacy-review"
			h := delegationHarness(t, 6, Delegation{MaxDepth: 1, MaxChildren: 1}, []scriptStep{
				toolStep("declined", "karta delegate run --agent owner -- return"),
				toolStep("review", "karta delegate run --agent reviewer -- review the plan"),
				waitStep("wait", 10),
				react(func(msgs []*schema.Message) *schema.Message {
					return &schema.Message{Role: schema.Assistant, Content: "review returned: " + lastToolResult(msgs)}
				}),
			}, []scriptStep{{text: "one issue found"}}, owner, reviewer)
			id, _, err := h.st.EnsureWardenSession(ward)
			if err != nil {
				t.Fatal(err)
			}
			ch, err := h.engine.RunGoal(t.Context(), domain.GoalRequest{SessionID: id, Model: "fake/m", Goal: "review this ward"})
			if err != nil {
				t.Fatal(err)
			}
			events := drain(t, ch)
			start := byKind(events, domain.EventDelegationStarted)
			end := byKind(events, domain.EventDelegationCompleted)
			if len(start) != 1 || len(end) != 1 || start[0].SessionID != id || start[0].Agent != owner.Name || start[0].Delegation.ChildAgent != reviewer.Name || end[0].Delegation.Status != "completed" {
				t.Fatalf("unexpected delegation: start=%+v end=%+v", start, end)
			}
			rows, err := h.st.Replay(id, 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.Agent == owner.Name && strings.Contains(row.Content, "review returned:") && strings.Contains(row.Content, "one issue found") {
					return
				}
			}
			t.Fatal("companion result did not reach the ward agent")
		})
	}
}

func TestWardRulesReachCompanionAlongsideItsRole(t *testing.T) {
	parent := []scriptStep{
		toolStep("c1", "karta delegate run --agent reviewer -- check the notes"),
		waitStep("c2", 5),
		{text: "done"},
	}
	reviewer := reviewerAgent()
	reviewer.OperatingInstructions = &registry.OperatingInstructions{
		Goal: "Find missing citations.", Workflow: "Check the sources.", Guardrails: "Do not edit notes.",
	}
	h := delegationHarness(t, 6, Delegation{MaxDepth: 1, MaxChildren: 2},
		parent, []scriptStep{{text: "review complete"}}, reviewer)
	if err := h.st.CreateResearchSession("s-"+t.Name(), "Notes", "", "notes"); err != nil {
		t.Fatal(err)
	}
	h.engine.deps.RunPrep = &RootPrep{
		WardFiles: wardPromptFixture{},
		RenderKind: func(_ string, inputs sysprompt.Inputs, _ bool) (string, error) {
			if mode := inputs[sysprompt.AgentSoulMode]; mode != nil {
				value, err := mode()
				if err != nil || value == "only" {
					return "Inherited reviewer persona.", err
				}
			}
			return "Runtime instructions.", nil
		},
	}
	drain(t, mustRun(t, h, "Inspect the ward"))
	reviewer.InheritedSoul = "Inherited reviewer persona."
	if len(requestsMentioning(h.child, reviewer.AuthoredPrompt())) == 0 {
		t.Fatal("delegated request did not preserve the exact authored block")
	}
	for _, text := range []string{"Approved instructions from disk.", "You are a reviewer.", "Inherited reviewer persona.", "Find missing citations.", "check the notes"} {
		if len(requestsMentioning(h.child, text)) == 0 {
			t.Errorf("companion request missing %q", text)
		}
	}
	if len(requestsMentioning(h.child, "Retain original links.")) != 0 {
		t.Error("the companion received the parent's shared memory along with its rules")
	}
}
