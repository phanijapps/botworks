package einohand

import (
	"context"
	"strings"
	"sync"
	"testing"

	"zbot/engine/einohand/lib/seams/contracttest"
	"zbot/zh/domain"
)

// TestEinohandContractSuite runs the engine-contract suite every engine
// must pass (the first engine runs it in engines/eino/adapter_test.go).
func TestEinohandContractSuite(t *testing.T) {
	contracttest.Suite(t, contracttest.Fixture{
		New: func(t *testing.T) contracttest.Instance {
			h := newHarness(t)
			h.perRun = &scriptQueue{}
			h.perRun.set(scriptStep{text: "done"})
			e := h.start()
			return contracttest.Instance{
				Engine: e,
				StartQuick: func(ctx context.Context, sessionID string) (<-chan domain.TimelineEvent, error) {
					h.perRun.set(scriptStep{text: "done"})
					return e.RunGoal(ctx, domain.GoalRequest{SessionID: sessionID, Goal: "quick", Model: "fake/m"})
				},
				StartBlocked: func(ctx context.Context, sessionID string) (<-chan domain.TimelineEvent, func(), error) {
					release := make(chan struct{})
					h.perRun.set(scriptStep{block: true, release: release}, scriptStep{text: "released"})
					ch, err := e.RunGoal(ctx, domain.GoalRequest{SessionID: sessionID, Goal: "blocked", Model: "fake/m"})
					return ch, sync.OnceFunc(func() { close(release) }), err
				},
				StartFailing: func(ctx context.Context, sessionID string) (<-chan domain.TimelineEvent, error) {
					h.perRun.set(scriptStep{err: context.DeadlineExceeded})
					return e.RunGoal(ctx, domain.GoalRequest{SessionID: sessionID, Goal: "fail", Model: "fake/m"})
				},
			}
		},
		ResumeImplemented: false,
		FailureEventPredicate: func(ev domain.TimelineEvent) bool {
			return ev.Kind == domain.EventAgentStep && strings.HasPrefix(ev.Text, "engine: model ")
		},
		CompletionEventPredicate: func(ev domain.TimelineEvent) bool {
			return ev.Kind == domain.EventSession && ev.Text == "run completed"
		},
	})
}
