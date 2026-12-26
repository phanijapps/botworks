package eino

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

func reviewFixture(t *testing.T) (*Adapter, runInput, chan domain.TimelineEvent) {
	t.Helper()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("review-run", "research")
	if err != nil {
		t.Fatal(err)
	}
	prompt := "Find the fact. Cite the reported value"
	if _, err := a.st.ClaimResearchIntent("review-run", prompt); err != nil {
		t.Fatal(err)
	}
	goal, err := a.st.Append(store.Message{ID: "goal-review", SessionID: "review-run", ExecutionID: root, Role: "user", Content: prompt})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := a.st.BeginGoalAttempt("review-run", root, goal.ID, "prov", "root", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	args := `{"url":"https://example.invalid/"}`
	calls := `[{"id":"review-call","function":{"name":"karta_fetch_url","arguments":"{\"url\":\"https://example.invalid/\"}"}}]`
	if _, err = a.st.Append(store.Message{ID: "review-intent", SessionID: "review-run", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: calls}); err != nil {
		t.Fatal(err)
	}
	_, err = a.st.Append(store.Message{ID: "review-source", SessionID: "review-run", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "review-call", Content: "raw"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveRootNativeFetch(t.Context(), "review-source", "review-run", root, "root", attempt, args, "Source: https://example.invalid\n\nA source reports 42 units.", false, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	in := runInput{reviewOriginalIntentOwner: true, sessionID: "review-run", execID: root, attemptID: &attempt, goal: prompt, providerName: "prov", modelID: "root", prov: providers.Provider{Name: "prov", Type: "openai-compatible", BaseURL: "http://localhost:1"}, chargeReview: func() bool { return true }}
	events := make(chan domain.TimelineEvent, 50)
	in.initializeGoalControllers(a, events, []domain.IntentPlanStep{{ID: "step", Task: "Find source", AcceptanceCriteria: []string{"Cite the reported value"}}})
	if err := in.plan.create(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := in.plan.transition(t.Context(), "step", "running", "", "root"); err != nil {
		t.Fatal(err)
	}
	if err := in.plan.transition(t.Context(), "step", "completed", "", "root"); err != nil {
		t.Fatal(err)
	}
	if err := in.progress.assess(t.Context(), "step", "Cite the reported value", "evidence_attached", []string{"review-source"}); err != nil {
		t.Fatal(err)
	}
	return a, in, events
}

func TestIndependentReviewStopsOnlyAfterPositiveCommit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		covered  bool
		wantStop bool
	}{{"sufficient", true, true}, {"omitted requirement", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			a, in, events := reviewFixture(t)
			a.SetEvidenceReviewer(func(ctx context.Context, req EvidenceReviewRequest, start func(string) error, commit func(EvidenceReviewResult, error) error) error {
				if err := start("prov/other"); err != nil {
					return err
				}
				text := `{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":["review-source"]}]}`
				if !tc.covered {
					text = strings.Replace(text, `"goal_covered":true`, `"goal_covered":false`, 1)
				}
				return commit(EvidenceReviewResult{Model: "prov/other", Text: text, FinishReason: "stop", TokensIn: 40, TokensOut: 10}, nil)
			})
			result := goalSynthesisTool{in: in, adapter: a, events: events}.Exec(t.Context(), `{}`)
			if result.Err != nil || result.AfterApproval == nil {
				t.Fatalf("review unavailable: %+v", result)
			}
			_, err := result.AfterApproval()
			if (err == nil) != tc.wantStop {
				t.Fatalf("review result: %v", err)
			}
			invoked := false
			output := a.executeTool(t.Context(), events, in, progress.New(), "echo", `{}`, "late", func() domain.Result { invoked = true; return domain.Result{Output: "called"} })
			if invoked == tc.wantStop {
				t.Fatalf("stop=%t invoked=%t output=%s", tc.wantStop, invoked, output)
			}
			if tc.wantStop && !strings.Contains(output, "exploration") {
				t.Fatalf("missing refusal: %s", output)
			}
		})
	}
}

func TestIndependentReviewFailureReopensAdmission(t *testing.T) {
	a, in, events := reviewFixture(t)
	a.SetEvidenceReviewer(func(_ context.Context, _ EvidenceReviewRequest, start func(string) error, commit func(EvidenceReviewResult, error) error) error {
		if err := start("prov/other"); err != nil {
			return err
		}
		return commit(EvidenceReviewResult{Model: "prov/other"}, errors.New("offline"))
	})
	result := goalSynthesisTool{in: in, adapter: a, events: events}.Exec(t.Context(), `{}`)
	if _, err := result.AfterApproval(); err == nil {
		t.Fatal("failed review accepted")
	}
	done, err := in.admission.enter()
	if err != nil {
		t.Fatal("admission remained closed")
	}
	done()
}

func TestIndependentReviewRespectsModelBudget(t *testing.T) {
	a, in, events := reviewFixture(t)
	in.chargeReview = func() bool { return false }
	called := false
	a.SetEvidenceReviewer(func(_ context.Context, _ EvidenceReviewRequest, start func(string) error, _ func(EvidenceReviewResult, error) error) error {
		if err := start("prov/other"); err != nil {
			return err
		}
		called = true
		return nil
	})
	result := goalSynthesisTool{in: in, adapter: a, events: events}.Exec(t.Context(), `{}`)
	if _, err := result.AfterApproval(); err == nil || called {
		t.Fatal("review invoked after model budget was exhausted")
	}
	done, err := in.admission.enter()
	if err != nil {
		t.Fatal("admission remained closed")
	}
	done()
}

func TestDeclinedReviewCanBeRetried(t *testing.T) {
	a, in, events := reviewFixture(t)
	calls := 0
	a.SetEvidenceReviewer(func(_ context.Context, _ EvidenceReviewRequest, start func(string) error, commit func(EvidenceReviewResult, error) error) error {
		calls++
		if err := start("prov/other"); err != nil {
			return err
		}
		verdict := `{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":["review-source"]}]}`
		if calls == 1 {
			verdict = strings.Replace(verdict, `"goal_covered":true`, `"goal_covered":false`, 1)
		}
		return commit(EvidenceReviewResult{Model: "prov/other", Text: verdict, FinishReason: "stop"}, nil)
	})
	tool := goalSynthesisTool{in: in, adapter: a, events: events}
	call := func(id string) string {
		return a.executeTool(t.Context(), events, in, progress.New(), goalSynthesisReviewTool, `{}`, id, func() domain.Result { return tool.Exec(t.Context(), `{}`) })
	}
	if got := call("first"); !strings.HasPrefix(got, "error:") {
		t.Fatalf("declined review: %s", got)
	}
	if got := call("second"); !strings.Contains(got, "sufficient for synthesis") {
		t.Fatalf("retry failed: %s", got)
	}
}

func TestReviewProjectionFailureStillLetsRootSynthesize(t *testing.T) {
	for _, mode := range []string{"projection", "audit"} {
		t.Run(mode, func(t *testing.T) {
			a, in, events := reviewFixture(t)
			a.SetEvidenceReviewer(func(_ context.Context, _ EvidenceReviewRequest, start func(string) error, commit func(EvidenceReviewResult, error) error) error {
				if err := start("prov/other"); err != nil {
					return err
				}
				verdict := `{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":["review-source"]}]}`
				return commit(EvidenceReviewResult{Model: "prov/other", Text: verdict, FinishReason: "stop"}, nil)
			})
			trigger := `CREATE TRIGGER reject_review_projection BEFORE INSERT ON delegation_result_views BEGIN SELECT RAISE(FAIL, 'fixture'); END`
			if mode == "audit" {
				trigger = `CREATE TRIGGER reject_review_audit BEFORE INSERT ON messages WHEN NEW.role='tool' BEGIN SELECT RAISE(FAIL, 'fixture'); END`
			}
			if _, err := a.st.DB().Exec(trigger); err != nil {
				t.Fatal(err)
			}
			tool := goalSynthesisTool{in: in, adapter: a, events: events}
			output := a.executeTool(t.Context(), events, in, progress.New(), goalSynthesisReviewTool, `{}`, "review-call", func() domain.Result { return tool.Exec(t.Context(), `{}`) })
			if !strings.Contains(output, "assessment was recorded") || !in.admission.isStopped() {
				t.Fatalf("unsafe recovery: %q stopped=%t", output, in.admission.isStopped())
			}
		})
	}
}

func TestIndependentReviewReceivesExplicitModelLimit(t *testing.T) {
	a, in, events := reviewFixture(t)
	in.budget.ModelTimeoutMS = 137
	observed := 0
	a.SetEvidenceReviewer(func(_ context.Context, req EvidenceReviewRequest, _ func(string) error, _ func(EvidenceReviewResult, error) error) error {
		observed = req.ModelTimeoutMS
		return errors.New("review stopped by test")
	})
	result := goalSynthesisTool{in: in, adapter: a, events: events}.Exec(t.Context(), `{}`)
	if result.AfterApproval == nil {
		t.Fatal("review unavailable")
	}
	_, _ = result.AfterApproval()
	if observed != 137 {
		t.Fatalf("explicit model limit lost: %d", observed)
	}
}

func TestSlowIndependentReviewReportsWaitingWithoutCancellation(t *testing.T) {
	a, in, events := reviewFixture(t)
	in.budget.SlowObservationMS = 10
	started, release := make(chan struct{}), make(chan struct{})
	calls := 0
	a.SetEvidenceReviewer(func(ctx context.Context, req EvidenceReviewRequest, start func(string) error, commit func(EvidenceReviewResult, error) error) error {
		calls++
		if err := start("prov/other"); err != nil {
			return err
		}
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		return commit(EvidenceReviewResult{Model: "prov/other", Text: `{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":["review-source"]}]}`, FinishReason: "stop"}, nil)
	})
	result := goalSynthesisTool{in: in, adapter: a, events: events}.Exec(t.Context(), `{}`)
	done := make(chan error, 1)
	go func() { _, err := result.AfterApproval(); done <- err }() // ctx-ok: test releases the fake reviewer
	<-started
	waiting := false
	deadline := time.After(3 * time.Second)
	for !waiting {
		select {
		case event := <-events:
			waiting = strings.Contains(event.Text, "review is still waiting")
		case err := <-done:
			t.Fatalf("review ended while pending: %v", err)
		case <-deadline:
			close(release)
			t.Fatal("waiting event missing")
		}
	}
	close(release)
	if err := <-done; err != nil || calls != 1 {
		t.Fatalf("review failed or replayed: %v, calls=%d", err, calls)
	}
	rows, err := a.st.Events(in.sessionID, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if strings.Contains(row.Payload, "review is still waiting") {
			return
		}
	}
	t.Fatal("waiting event was not persisted")
}

func TestPendingSteerPreventsEarlyReviewVerdict(t *testing.T) {
	a, in, events := reviewFixture(t)
	a.registerSteerAdmission(in.sessionID, func() {}, in.admission, in.execID, in.agent())
	started, release := make(chan struct{}), make(chan struct{})
	a.SetEvidenceReviewer(func(ctx context.Context, req EvidenceReviewRequest, start func(string) error, commit func(EvidenceReviewResult, error) error) error {
		if err := start("prov/other"); err != nil {
			return err
		}
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		return commit(EvidenceReviewResult{Model: "prov/other", Text: `{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":["review-source"]}]}`, FinishReason: "stop"}, nil)
	})
	result := goalSynthesisTool{in: in, adapter: a, events: events}.Exec(t.Context(), `{}`)
	done := make(chan error, 1)
	go func() { _, err := result.AfterApproval(); done <- err }() // ctx-ok: test releases the reviewer
	<-started
	if _, err := a.Steer(t.Context(), in.sessionID, "Also investigate the missing requirement"); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("early stop ignored a queued steer")
	}
	if in.admission.isStopped() {
		t.Fatal("exploration stayed stopped after steering")
	}
	if a.steers.Len(steerQueueKey(in.sessionID, in.admission)) != 1 {
		t.Fatal("accepted steer was lost")
	}
	rows, err := a.st.Events(in.sessionID, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if strings.Contains(row.Payload, `"status":"sufficient"`) {
			t.Fatal("sufficient verdict persisted after steer")
		}
	}
}

func TestContinuationCannotRequestEarlyReviewWithoutFullIntent(t *testing.T) {
	a, in, _ := reviewFixture(t)
	in.reviewOriginalIntentOwner = false
	if _, err := in.evidenceReviewPacket(t.Context(), a); err == nil {
		t.Fatal("continuation assessed without its original purpose")
	}
}
