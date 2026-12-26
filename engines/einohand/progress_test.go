package einohand

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"zbot/zh/domain"
	"zbot/zh/progress"
)

type partialShell struct{ fakeTool }

func (t *partialShell) Exec(context.Context, string) domain.Result {
	return domain.Result{Failed: true, Output: "limited", EvidenceIncomplete: true}
}

func TestProgressIncompleteEvidence(t *testing.T) {
	var steps []scriptStep
	for i := range 6 {
		steps = append(steps, toolStep(fmt.Sprint(i), "fixture"))
	}
	h := newHarness(t, append(steps, scriptStep{text: "done"})...)
	h.tools = []domain.Tool{&partialShell{fakeTool: fakeTool{name: ShellInner}}}
	base := t.TempDir()
	h.runDir = func(session string) string { return filepath.Join(base, session) }
	ch, err := h.run(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, ch)
	for _, ev := range events {
		if strings.Contains(ev.Text, "progress: ") {
			t.Fatal("incomplete evidence caused recovery", ev.Text)
		}
	}
	if h.model.callCount() != 7 {
		t.Fatal("unexpected early stop")
	}
}

func TestProgressSteeringAndCancellation(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		t.Run(fmt.Sprint("cancel-", cancel), func(t *testing.T) {
			var steps []scriptStep
			for i := range 5 {
				step := toolStep(fmt.Sprint(i), "wrong")
				step.calls[0].Function.Arguments = "{"
				steps = append(steps, step)
			}
			block := 4
			if cancel {
				block = 2
			}
			steps[block].block = true
			h := newHarness(t, append(steps, scriptStep{text: "recovered"})...)
			ch, err := h.run(t.Context(), "test")
			if err != nil {
				t.Fatal(err)
			}
			waitFor(t, func() bool { return h.model.callCount() == block+1 })
			session := "s-" + t.Name()
			if cancel {
				if err := h.engine.Cancel(t.Context(), session); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := h.engine.Steer(t.Context(), session, "change approach"); err != nil {
					t.Fatal(err)
				}
				close(h.model.release)
			}
			ev := drain(t, ch)
			want := "completed"
			if cancel {
				want = "cancelled"
			}
			status, _, err := h.st.ExecutionResult("exec-root-" + session)
			if err != nil || status != want {
				t.Fatal(status, err)
			}
			for _, e := range ev {
				if strings.Contains(e.Text, progress.Stalled) {
					t.Fatal("stall won over user intervention")
				}
			}
			if !cancel && len(requestsMentioning(h.model, "change approach")) != 1 {
				t.Fatal("unconfirmed steering")
			}
		})
	}
}

func TestProgressIndependentDelegation(t *testing.T) {
	steps := func() []scriptStep {
		var out []scriptStep
		for i := range 3 {
			step := toolStep(fmt.Sprint(i), "wrong")
			step.calls[0].Function.Arguments = "{"
			out = append(out, step)
		}
		return out
	}
	parent := append(steps(), toolStep("child", "karta delegate run --agent reviewer -- goal"), waitStep("wait", 10), scriptStep{text: "done"})
	child := append(steps(), scriptStep{text: "child done"})
	h := delegationHarness(t, 10, Delegation{MaxDepth: 1, MaxChildren: 2}, parent, child, reviewerAgent())
	ch, err := h.run(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, ch)
	for _, e := range events {
		if e.Kind == domain.EventAgentStep && strings.Contains(e.Text, progress.Stalled) {
			t.Fatal("cross-execution stall")
		}
	}
	if h.child.callCount() != 4 || h.model.callCount() != 6 {
		t.Fatal("missing child or parent rounds", h.child.callCount(), h.model.callCount())
	}
}
