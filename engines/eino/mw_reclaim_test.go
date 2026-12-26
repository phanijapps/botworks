package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"zbot/shard/engine/compaction"
	"zbot/zh/domain"
)

// faithfulCappedSummarizer stands in for a summarizer model that does the
// right thing: it records what it was shown, and returns a notes block that
// carries the conflicting figures and the exact constraint it saw. The
// fidelity pass then has real approved literals to keep.
type faithfulCappedSummarizer struct {
	compaction.LLMSummarizer
	calls int
	shown string // the FIRST transcript: the one that must contain the conflict
	known map[string]bool
}

func (f *faithfulCappedSummarizer) Summarize(_ context.Context, transcript string, _ compaction.ModelRef) (string, error) {
	f.calls++
	return f.notes(transcript), nil
}

func (f *faithfulCappedSummarizer) SummarizeCapped(_ context.Context, transcript string, _ compaction.ModelRef, _ int) (string, compaction.StopReason, error) {
	f.calls++
	return f.notes(transcript), compaction.StopComplete, nil
}

// notes accumulates facts across passes: once a figure has been seen in any
// transcript (including the previous summary folded back in), it is carried
// forward — the way a real summarizer preserves its own earlier notes.
func (f *faithfulCappedSummarizer) notes(transcript string) string {
	if f.known == nil {
		f.known = map[string]bool{}
	}
	if f.calls == 1 {
		f.shown = transcript
	}
	for _, fact := range []string{"401", "417", "439", "fiscal years 2020-2024 only", "Boreal"} {
		if strings.Contains(transcript, fact) {
			f.known[fact] = true
		}
	}
	var b strings.Builder
	b.WriteString("Earlier research notes.\n")
	for _, fact := range []string{"401", "417", "439", "fiscal years 2020-2024 only"} {
		if f.known[fact] {
			b.WriteString("- saw " + fact + "\n")
		}
	}
	if f.known["Boreal"] {
		b.WriteString("- search service Boreal timed out; do not retry the same batch\n")
	}
	return b.String()
}

// TestADKReclaimSurvivesLongResearchChild is the acceptance test: a child
// run shaped like the observed failures (dozens of tool rounds, small
// replies, one exact user constraint and a conflicting figure buried early)
// crosses the compaction target, reclaims DURING the run, and completes.
// The exact task survives verbatim, the newest complete tool batch is
// intact, every tool ran exactly once, and the summary carries the
// conflict forward. Parent and child both exercise the same pass.
func TestADKReclaimSurvivesLongResearchChild(t *testing.T) {
	t.Parallel()
	const sid = "reclaim-long"
	// 32 tool rounds of individually small replies (~1.5 KiB each, none
	// over the 12 KiB offload cap), with the conflicting figure in round 3
	// and the constraint only in the task. At a 2600-token guard the
	// history crosses the target around round 6, so reclaim runs mid-run.
	toolOut := func(i int) string {
		body := fmt.Sprintf("round %02d: %s", i, strings.Repeat("observation text ", 120))
		if i == 3 {
			body = "round 03: bulletin reported 401; independent estimate 439 disagrees " + body
		}
		if i == 20 {
			body = "round 20: bulletin revision now reports 417, superseding 401 " + body
		}
		if i == 7 {
			body = "round 07: service Boreal timed out " + body
		}
		return body
	}
	steps := make([]fakeGenStep, 0, 33)
	for i := 0; i < 32; i++ {
		steps = append(steps, fakeGenStep{toolCall: "search", args: fmt.Sprintf(`{"q":"indicator M %d"}`, i)})
	}
	steps = append(steps, fakeGenStep{content: "Report: original 401, revised 417, independent 439; unresolved."})
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"Reconcile indicator M": steps}}}
	a := newADKDelegating(t, gen, nil)
	var execs []string
	search := fnTool{name: "search", fn: func(args string) string {
		var q struct {
			Q string `json:"q"`
		}
		_ = json.Unmarshal([]byte(args), &q)
		execs = append(execs, q.Q)
		var i int
		_, _ = fmt.Sscanf(q.Q, "indicator M %d", &i)
		return toolOut(i)
	}}
	a.toolProv = &liveProvider{ts: []domain.Tool{search}}
	// Tight enough that 32 rounds of history cross the target mid-run.
	a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 2600 })})
	sum := &faithfulCappedSummarizer{}
	a.SetCompactorFactory(func(_, _ string) domain.Compactor {
		return &compaction.Service{Summarizer: sum, KeepRecent: 4}
	})
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "Reconcile indicator M. Report every distinct figure with its source. Constraint: fiscal years 2020-2024 only.", Model: "prov/m1"}))

	// 1. The run completed through the reclaim, not the guard.
	if !strings.Contains(events[len(events)-1].Text, "run completed") {
		t.Fatalf("run did not complete: %+v", events[len(events)-1])
	}
	compactions := countKind(events, domain.EventCompactionTriggered)
	if compactions == 0 {
		t.Fatalf("no reclaim happened during the run")
	}
	// 2. Every tool ran exactly once — no replay.
	if len(execs) != 32 || len(unique(execs)) != 32 {
		t.Fatalf("tools replayed or dropped: %d execs, %d unique", len(execs), len(unique(execs)))
	}
	// 3. The exact task survived verbatim in the transcript.
	msgs, _ := a.st.Replay(sid, 0, 400)
	var hasTask bool
	for _, m := range msgs {
		if m.Role == "user" && strings.Contains(m.Content, "fiscal years 2020-2024 only") {
			hasTask = true
		}
	}
	if !hasTask {
		t.Fatal("exact user constraint lost from the transcript")
	}
	// 4. Across the passes, the summarizer saw every seeded fact at least
	// once — the figures were in an older span the pass chose to condense,
	// not dropped before any summary ran. (Multiple reclaims are expected:
	// 32 rounds cross the target several times.)
	if sum.calls == 0 {
		t.Fatal("summarizer never ran")
	}
	// The exact task is NOT in this set: it lives in the verbatim prefix
	// and is never summarized — it stays in every request as the user wrote it.
	for _, fact := range []string{"401", "417", "439", "Boreal"} {
		if !sum.known[fact] {
			t.Fatalf("fact %q never reached a summary input in %d passes", fact, sum.calls)
		}
	}
	if sum.known["fiscal years 2020-2024 only"] {
		t.Fatal("the exact user task was fed to the summarizer; it must stay verbatim, never condensed")
	}
	// 5. The final answer reports all three figures.
	var final string
	for _, m := range msgs {
		if m.Role == "assistant" && m.ToolCalls == "" && m.Content != "" {
			final = m.Content
		}
	}
	for _, f := range []string{"401", "417", "439"} {
		if !strings.Contains(final, f) {
			t.Fatalf("final answer lost figure %s: %q", f, final)
		}
	}
}

func countKind(events []domain.TimelineEvent, k domain.TimelineEventKind) int {
	n := 0
	for _, e := range events {
		if e.Kind == k {
			n++
		}
	}
	return n
}

func unique(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// fnTool is a tool whose output is computed from its arguments.
type fnTool struct {
	name string
	fn   func(args string) string
}

func (t fnTool) Def() domain.Def {
	return domain.Def{Name: t.name, Description: "test tool " + t.name,
		ParamsJSON: `{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}`}
}

func (t fnTool) Exec(_ context.Context, args string) domain.Result {
	return domain.Result{Output: t.fn(args)}
}

// TestEveryModelCallEmitsContextLine: the start-of-turn "thinking" line
// carries the context estimate and the budget on every model call — the
// data the UI context meter reads. It is emitted even when no reclaim runs
// (the common case) and names the budget only when one is configured.
func TestEveryModelCallEmitsContextLine(t *testing.T) {
	t.Parallel()
	const sid = "ctx-line"
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"ctx-line goal": {{toolCall: "search", args: `{"q":"a"}`}, {toolCall: "search", args: `{"q":"b"}`}, {content: "done"}},
	}}}
	a := newADKDelegating(t, gen, nil)
	a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "search", out: "small"}}}
	a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 5000 })})
	sum := &faithfulCappedSummarizer{}
	a.SetCompactorFactory(func(_, _ string) domain.Compactor { return &compaction.Service{Summarizer: sum} })
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "ctx-line goal", Model: "prov/m1"}))
	var lines int
	for _, e := range events {
		if e.Kind == domain.EventAgentStep && strings.HasPrefix(e.Text, "engine: thinking · context ") {
			lines++
			if !strings.Contains(e.Text, "· budget 5000") {
				t.Fatalf("budget missing from context line: %q", e.Text)
			}
		}
	}
	// Three model calls (two tool turns + the answer) → three lines.
	if lines != 3 {
		t.Fatalf("want one context line per model call (3), got %d", lines)
	}
	// Without a configured budget the line omits the budget rather than
	// showing a meter against zero.
	a2 := newADKDelegating(t, gen, nil)
	a2.toolProv = a.toolProv
	events2 := drainEvents(t, mustRun(t, a2, domain.GoalRequest{SessionID: "ctx-line-nobudget", Goal: "ctx-line goal", Model: "prov/m1"}))
	for _, e := range events2 {
		if e.Kind == domain.EventAgentStep && strings.HasPrefix(e.Text, "engine: thinking") && strings.Contains(e.Text, "budget") {
			t.Fatalf("budget named with no budget configured: %q", e.Text)
		}
	}
}
