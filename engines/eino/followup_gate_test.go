package eino

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/compaction"
	"zbot/zh/domain"
)

// TestFollowUpTurnHydratesApprovedHistoryWithinBudget is the 3.2 release
// gate: after a turn that compacted, the NEXT user turn in the same session
// re-seeds from durable rows. It must (a) never reload a hook-blocked result
// raw, (b) stay within the input budget on its first call, and (c) repeat
// no research. A failure here would be release-blocking whether or not a
// durable cut marker exists.
func TestFollowUpTurnHydratesApprovedHistoryWithinBudget(t *testing.T) {
	t.Parallel()
	const sid = "followup-gate"
	a := newADKDelegating(t, &lastUserGen{scripts: map[string][]fakeGenStep{
		"first question": {
			{toolCall: "search", args: `{"q":"allowed"}`},
			{toolCall: "search", args: `{"q":"blocked"}`},
			{content: "first answer 401"},
		},
		"second question": {{content: "second answer"}},
	}}, nil)

	// A PostToolUse hook that blocks any result containing BLOCKME, so the
	// blocked row has a denied (unreadable) projection.
	a.hooks = blockingHook{needle: "BLOCKME"}

	runs := map[string]int{}
	search := fnTool{name: "search", fn: func(args string) string {
		runs[args]++
		if strings.Contains(args, "blocked") {
			return "BLOCKME secret 439"
		}
		return "allowed figure 401 " + strings.Repeat("detail ", 60)
	}}
	a.toolProv = &liveProvider{ts: []domain.Tool{search}}
	a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 6000 })})
	sum := &faithfulCappedSummarizer{}
	a.SetCompactorFactory(func(_, _ string) domain.Compactor {
		return &compaction.Service{Summarizer: sum, KeepRecent: 4}
	})

	// Turn one.
	first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first question", Model: "prov/m1"}))
	if !completed(first) {
		t.Fatalf("turn one did not complete: %+v", first[len(first)-1])
	}
	rows := toolRows(t, a, sid)
	var blockedID string
	for _, r := range rows {
		if strings.Contains(r.Content, "BLOCKME") {
			blockedID = r.ID
		}
	}
	if blockedID == "" {
		t.Fatal("fixture: blocked row not recorded in the audit")
	}
	// This fake hook has no inspectable registry manifest. Remove it for the
	// follow-up: an active hook with unknown policy now correctly fails closed.
	a.hooks = nil

	// Turn two: same session, a follow-up question. Re-seed happens here.
	second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "second question", Model: "prov/m1"}))
	if !completed(second) {
		t.Fatalf("turn two did not complete (budget or hydration failure): %+v", second[len(second)-1])
	}
	// Turn two must actually have been a model turn that answered, not a
	// fall-through: the scripted generator keys on the FIRST user message
	// of the re-seeded history ("first question"), so give turn two its own
	// script branch by keying on the goal text appearing anywhere.
	if !answered(second, "second answer") {
		t.Fatalf("turn two did not produce its answer: %+v", second)
	}
	for _, e := range second {
		if strings.Contains(e.Text, "model input budget exceeded") {
			t.Fatalf("follow-up turn exceeded budget on re-seed: %q", e.Text)
		}
	}
	// No research repeated: each tool ran exactly once across both turns.
	for k, n := range runs {
		if n != 1 {
			t.Fatalf("tool %q ran %d times across turns; research was repeated", k, n)
		}
	}
	// The blocked bytes are not readable by ID after the follow-up either.
	if _, err := a.st.ReadApprovedMessage(t.Context(), sid, "", true, blockedID, 0); err == nil {
		t.Fatal("blocked result became readable after the follow-up turn")
	}
}

// blockingHook is a HookRunner that blocks PostToolUse when the output
// carries a needle. Everything else allows.
type blockingHook struct{ needle string }

func (blockingHook) Run(_ context.Context, ev domain.HookEvent) (domain.HookDecision, error) {
	if ev.Event == domain.HookPostToolUse {
		if out, _ := ev.Payload["output"].(string); strings.Contains(out, "BLOCKME") {
			return domain.HookDecision{Action: domain.HookBlock, Reason: "blocked by test policy"}, nil
		}
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

func completed(events []domain.TimelineEvent) bool {
	for _, e := range events {
		if e.Kind == domain.EventSession && strings.Contains(e.Text, "run completed") {
			return true
		}
	}
	return false
}

func answered(events []domain.TimelineEvent, text string) bool {
	for _, e := range events {
		if e.Kind == domain.EventAgentStep && strings.Contains(e.Text, text) {
			return true
		}
	}
	return false
}

// lastUserGen routes on the LAST user message (the follow-up question), not
// the first, because a follow-up turn re-seeds earlier history ahead of it.
type lastUserGen struct {
	scripts map[string][]fakeGenStep
	mu      sync.Mutex
	seen    map[string]int
}

func (g *lastUserGen) Generate(_ context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	marker := ""
	for _, m := range msgs {
		if m.Role == schema.User {
			marker = m.Content
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seen == nil {
		g.seen = map[string]int{}
	}
	n := g.seen[marker]
	g.seen[marker]++
	var script []fakeGenStep
	for prefix, sc := range g.scripts {
		if strings.HasPrefix(marker, prefix) {
			script = sc
			break
		}
	}
	if n >= len(script) {
		return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
	}
	step := script[n]
	if step.toolCall != "" {
		return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: fmt.Sprintf("call-%s-%d", marker, n), Function: schema.FunctionCall{Name: step.toolCall, Arguments: step.args}}}}, nil
	}
	return &schema.Message{Role: schema.Assistant, Content: step.content}, nil
}
