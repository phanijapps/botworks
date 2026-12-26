package synthesis

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"zbot/shard/engine/config"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

type fakeCompleter struct {
	mu        sync.Mutex
	calls     int
	input     string
	toolCount int
	err       error
	answer    string
}

func testDispatchModel(_ context.Context, _, _ string, _ []store.SynthesisEvidence, p providers.Provider, _ string, _ bool, call func(providers.Provider, string) error, commit func() error) error {
	if err := call(p, ""); err != nil {
		return err
	}
	return commit()
}

func (f *fakeCompleter) ChatCompletion(_ context.Context, _ providers.Provider, _, _ string, msgs []providers.ChatMessage, tools []providers.ChatToolDef) (providers.ChatResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.toolCount += len(tools)
	for _, message := range msgs {
		f.input += message.Content
	}
	if f.err != nil {
		return providers.ChatResponse{}, f.err
	}
	return providers.ChatResponse{Message: providers.ChatMessage{Content: f.answer}, FinishReason: "stop"}, nil
}

func synthesisFixture(t *testing.T) (*Service, *store.Store, *fakeCompleter, string) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "synthesis.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	root, _ := db.EnsureSession("s", "research")
	goal, _ := db.Append(store.Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "original goal"})
	id, _ := db.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, providers.Fingerprint(providers.Provider{Name: "p", Type: "openai-compatible", BaseURL: "http://localhost:1/v1"}), false)
	payload, err := json.Marshal(domain.TimelineEvent{GoalProgress: &domain.GoalProgress{AttemptID: id, ExecutionID: root, Revision: 1, Findings: []domain.ProvisionalFinding{}, Unresolved: []domain.UnresolvedRequirement{{StepID: "source", Criterion: "Check missing official source", Status: "unavailable"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AppendEvent(store.Event{ID: "goal-progress", SessionID: "s", ExecutionID: root, Kind: "goal_progress", Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		id, raw, view, tool string
		readable            bool
	}{
		{"good", "raw", "approved source", "search", true}, {"denied", "PRIVATE_SENTINEL", "blocked", "search", false}, {"unverifiable", "raw", "MCP_PRIVATE_SENTINEL", "mcp_search", true},
	} {
		if _, err := db.Append(store.Message{ID: item.id, SessionID: "s", ExecutionID: root, Role: "tool", ToolName: item.tool, Content: item.raw}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveDelegationView(item.id, item.view, item.readable); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.FinishGoalAttempt(id, "failed"); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishExecution(root, "failed", "source failure", 0, 0); err != nil {
		t.Fatal(err)
	}
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: "http://localhost:1/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ps.Close)
	fake := &fakeCompleter{answer: "Answer with uncertainty."}
	return &Service{Store: db, Providers: ps, Completer: fake, AuthorizeReuse: func(_ string, _ string, e []store.SynthesisEvidence) error {
		for _, item := range e {
			if item.Tool == "mcp_search" {
				return errors.New("unknown provenance")
			}
		}
		return nil
	}, DispatchModel: testDispatchModel, CommitEvidence: func(_ context.Context, m store.Message, event store.Event, in, out int64, _ []store.SynthesisEvidence) error {
		return db.CommitSynthesis(m, event, in, out)
	}}, db, fake, id
}

func TestSynthesisRecoveryUsesApprovedPacketAndNoTools(t *testing.T) {
	s, db, fake, source := synthesisFixture(t)
	counterfeit, err := db.CreateChildExecution("s", "exec-root-s", "synthesis-retry")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Append(store.Message{ID: "private-child", SessionID: "s", ExecutionID: counterfeit, Role: "assistant", Content: "private child sentinel"}); err != nil {
		t.Fatal(err)
	}
	id, events, err := s.Start(t.Context(), "s", source, "")
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	_, _, status, err := db.ExecutionUsage(id)
	if err != nil || status != "partial" {
		t.Fatalf("attempt status: %s %v", status, err)
	}
	_, _, original, _ := db.ExecutionUsage("exec-root-s")
	if original != "failed" {
		t.Fatalf("source status rewritten: %s", original)
	}
	if !strings.Contains(fake.input, `"original_goal_known":false`) {
		t.Fatal("unknown original purpose was not labeled")
	}
	if fake.calls != 1 || fake.toolCount != 0 || !strings.Contains(fake.input, "approved source") || strings.Contains(fake.input, "Check missing official source") || strings.Contains(fake.input, "PRIVATE_SENTINEL") {
		t.Fatalf("unsafe packet or tools: calls=%d tools=%d input=%q", fake.calls, fake.toolCount, fake.input)
	}
	rows, err := db.Replay("s", 0, 30)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rows[len(rows)-1].Content, "Synthesis from saved evidence (unverified)") || !strings.Contains(rows[len(rows)-1].Content, "incomplete") {
		t.Fatal("retry answer missing or unlabeled")
	}
	window, err := db.RootWindowFull("s", "exec-root-s", 30)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range window.Rows {
		if strings.Contains(row.Content, "private child sentinel") {
			t.Fatal("private child leaked through an agent name")
		}
		found = found || strings.Contains(row.Content, "Synthesis from saved evidence (unverified)")
	}
	if !found {
		t.Fatal("subsequent root context lost synthesis answer")
	}
}

func TestSynthesisFailureCanBeRetriedAfterRestart(t *testing.T) {
	s, db, fake, source := synthesisFixture(t)
	fake.err = errors.New("offline")
	id, events, err := s.Start(t.Context(), "s", source, "")
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	_, _, status, _ := db.ExecutionUsage(id)
	if status != "failed" {
		t.Fatalf("status %s", status)
	}
	fake.err = nil
	restarted := &Service{Store: db, Providers: s.Providers, Completer: fake, AuthorizeReuse: s.AuthorizeReuse, DispatchModel: s.DispatchModel, CommitEvidence: s.CommitEvidence}
	id, events, err = restarted.Start(t.Context(), "s", source, "")
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	_, _, status, _ = db.ExecutionUsage(id)
	if status != "partial" || fake.toolCount != 0 {
		t.Fatalf("restart %s tools %d", status, fake.toolCount)
	}
}

func TestSynthesisHonorsChangedReusePolicy(t *testing.T) {
	s, _, fake, source := synthesisFixture(t)
	s.AuthorizeReuse = func(string, string, []store.SynthesisEvidence) error { return errors.New("new policy denies source") }
	if _, _, err := s.Start(t.Context(), "s", source, ""); err == nil {
		t.Fatal("changed policy accepted")
	}
	if fake.calls != 0 {
		t.Fatal("denied evidence reached provider")
	}
}

func TestSynthesisRechecksPolicyAtDispatch(t *testing.T) {
	s, db, fake, source := synthesisFixture(t)
	s.DispatchModel = func(_ context.Context, _, _ string, _ []store.SynthesisEvidence, _ providers.Provider, _ string, _ bool, _ func(providers.Provider, string) error, _ func() error) error {
		return errors.New("policy changed before dispatch")
	}
	id, events, err := s.Start(t.Context(), "s", source, "")
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	_, _, status, err := db.ExecutionUsage(id)
	if err != nil || status != "failed" || fake.calls != 0 {
		t.Fatalf("dispatch after policy change: %s %d %v", status, fake.calls, err)
	}
}

func TestSynthesisRejectsUnknownEvidenceAndLocalPolicyViolation(t *testing.T) {
	s, _, fake, source := synthesisFixture(t)
	if _, _, err := s.Start(t.Context(), "other", source, ""); !errors.Is(err, store.ErrSynthesisUnavailable) {
		t.Fatalf("foreign source: %v", err)
	}
	s.LocalPolicy = func(string) (bool, error) { return true, nil }
	s.ResolvedLocal = func(providers.Provider, string) bool { return false }
	if _, _, err := s.Start(t.Context(), "s", source, ""); err == nil {
		t.Fatal("cloud synthesis accepted for local-only session")
	}
	if fake.calls != 0 {
		t.Fatal("rejected attempt called model")
	}
}

func TestSynthesisRejectsChangedProviderEndpoint(t *testing.T) {
	s, _, fake, source := synthesisFixture(t)
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	changed, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: "https://remote.example/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(changed.Close)
	s.Providers = changed
	if _, _, err := s.Start(t.Context(), "s", source, ""); err == nil {
		t.Fatal("changed endpoint accepted")
	}
	if fake.calls != 0 {
		t.Fatal("changed endpoint received evidence")
	}
}

func TestAuthorizedEvidenceExcludesUnverifiableProjections(t *testing.T) {
	s := &Service{
		AuthorizeReuse: func(_ string, _ string, evidence []store.SynthesisEvidence) error {
			if evidence[0].Tool != "karta_fetch_url" {
				return errors.New("unknown provenance")
			}
			return nil
		},
		DispatchModel: testDispatchModel,
	}
	input := []store.SynthesisEvidence{{ID: "ok", Tool: "karta_fetch_url", Text: "public"}, {ID: "private", Tool: "delegate_worker", Text: "PRIVATE_SENTINEL"}}
	allowed, err := s.authorizedEvidence("s", "root", input)
	if err != nil || len(allowed) != 1 || allowed[0].ID != "ok" {
		t.Fatalf("unsafe selection: %+v %v", allowed, err)
	}
	if _, err := s.authorizedEvidence("s", "root", input[1:]); err == nil {
		t.Fatal("unverifiable-only packet accepted")
	}
}

func TestSynthesisLabelsOmittedDeniedEvidenceIncomplete(t *testing.T) {
	s, db, fake, source := synthesisFixture(t)
	// Leave one approved projection and one denied result, with no other gap
	// to supply the incomplete marker.
	if _, err := db.DB().Exec(`DELETE FROM delegation_result_views WHERE message_id = 'unverifiable'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().Exec(`DELETE FROM messages WHERE id = 'unverifiable'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().Exec(`DELETE FROM timeline_events WHERE id = 'goal-progress'`); err != nil {
		t.Fatal(err)
	}
	_, events, err := s.Start(t.Context(), "s", source, "")
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	rows, err := db.Replay("s", 0, 30)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rows[len(rows)-1].Content, "incomplete") || strings.Contains(fake.input, "PRIVATE_SENTINEL") {
		t.Fatalf("omission not safely disclosed: answer %q, input %q", rows[len(rows)-1].Content, fake.input)
	}
}

type waitingCompleter struct{ started chan context.Context }

func (f *waitingCompleter) ChatCompletion(ctx context.Context, _ providers.Provider, _, _ string, _ []providers.ChatMessage, _ []providers.ChatToolDef) (providers.ChatResponse, error) {
	f.started <- ctx
	<-ctx.Done()
	return providers.ChatResponse{}, ctx.Err()
}

func TestSynthesisRecoveryWaitsUntilCancelled(t *testing.T) {
	s, db, _, source := synthesisFixture(t)
	fake := &waitingCompleter{started: make(chan context.Context, 1)}
	s.Completer = fake
	id, events, err := s.Start(t.Context(), "s", source, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := <-fake.started
	if _, ok := ctx.Deadline(); ok {
		t.Fatal("synthesis inherited an implicit deadline")
	}
	if !s.Cancel("s") {
		t.Fatal("running synthesis was not cancellable")
	}
	for range events {
	}
	_, _, status, err := db.ExecutionUsage(id)
	if err != nil || status != "cancelled" {
		t.Fatalf("cancelled synthesis status %q: %v", status, err)
	}
	if len(s.ActiveSessions()) != 0 {
		t.Fatal("cancelled synthesis remained active")
	}
}

func TestSynthesisShutdownCancelsAndDrains(t *testing.T) {
	s, db, _, source := synthesisFixture(t)
	fake := &waitingCompleter{started: make(chan context.Context, 1)}
	s.Completer = fake
	id, events, err := s.Start(t.Context(), "s", source, "")
	if err != nil {
		t.Fatal(err)
	}
	<-fake.started
	if err := s.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	_, _, status, err := db.ExecutionUsage(id)
	if err != nil || status != "cancelled" {
		t.Fatalf("shutdown status %q: %v", status, err)
	}
	if len(s.ActiveSessions()) != 0 {
		t.Fatal("shutdown did not drain active synthesis")
	}
	if _, _, err := s.Start(t.Context(), "s", source, ""); err == nil {
		t.Fatal("shutdown service admitted a new attempt")
	}
}

func TestSlowSynthesisReportsWaitingWithoutCancelling(t *testing.T) {
	s, db, _, source := synthesisFixture(t)
	s.SlowObservationMS = 10
	fake := &waitingCompleter{started: make(chan context.Context, 1)}
	s.Completer = fake
	_, events, err := s.Start(t.Context(), "s", source, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := <-fake.started
	deadline := time.After(3 * time.Second)
	for {
		select {
		case event := <-events:
			if strings.Contains(event.Text, "still waiting") {
				if !strings.Contains(event.Text, "p/m") {
					t.Fatal("waiting event lacks the selected model")
				}
				if ctx.Err() != nil {
					t.Fatal("observation cancelled the model")
				}
				if !s.Cancel("s") {
					t.Fatal("synthesis ended before cancellation")
				}
				for range events {
				}
				rows, err := db.Events("s", "", 100)
				if err != nil {
					t.Fatal(err)
				}
				for _, row := range rows {
					if strings.Contains(row.Payload, "still waiting") {
						return
					}
				}
				t.Fatal("waiting event missing on replay")
			}
		case <-deadline:
			s.Cancel("s")
			t.Fatal("waiting event was not delivered")
		}
	}
}

func TestSynthesisPreservesOriginalAndFollowupInstructionsAndEvidence(t *testing.T) {
	s, db, fake, _ := synthesisFixture(t)
	if _, err := db.ClaimResearchIntent("s", "original goal"); err != nil {
		t.Fatal(err)
	}
	root := "exec-root-s"
	constraint := "Earlier user constraint: never omit this requirement."
	if _, err := db.Append(store.Message{ID: "earlier-user", SessionID: "s", ExecutionID: root, Role: "user", Content: constraint}); err != nil {
		t.Fatal(err)
	}
	goalText := "Current follow-up: " + strings.Repeat("exact goal constraint ", 500)
	goal, err := db.Append(store.Message{ID: "followup-goal", SessionID: "s", ExecutionID: root, Role: "user", Content: goalText})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Providers.Lookup("p")
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := db.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, providers.Fingerprint(p), false)
	if err != nil {
		t.Fatal(err)
	}
	evidence := strings.Repeat("Exact source evidence [Smith § IV]. ", 400)
	if _, err := db.Append(store.Message{ID: "long-source", SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "search", Content: evidence}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDelegationView("long-source", evidence, true); err != nil {
		t.Fatal(err)
	}
	steer := "During the run: exclude private details and keep the safety caveat."
	if _, err := db.Append(store.Message{ID: "steer", SessionID: "s", ExecutionID: root, Role: "user", Content: steer}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishGoalAttempt(attempt, "failed"); err != nil {
		t.Fatal(err)
	}
	_, events, err := s.Start(t.Context(), "s", attempt, "")
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	if strings.Count(fake.input, goalText) != 1 {
		t.Fatal("current goal duplicated in model packet")
	}
	for _, want := range []string{"original goal", constraint, goalText, steer, evidence} {
		if !strings.Contains(fake.input, want) {
			t.Fatalf("synthesis input lost exact material of length %d", len(want))
		}
	}
}

func TestSynthesisContextOverflowStopsBeforeProvider(t *testing.T) {
	s, _, fake, source := synthesisFixture(t)
	s.InputBudget = func(string, string) (int, error) { return 1, nil }
	_, _, err := s.Start(t.Context(), "s", source, "")
	if err == nil || !strings.Contains(err.Error(), "larger context or narrower task") {
		t.Fatalf("missing actionable context limit: %v", err)
	}
	if fake.calls != 0 {
		t.Fatal("provider called after context overflow")
	}
}

func TestSynthesisEncodingChecksOnlyReauthorizedEvidence(t *testing.T) {
	s, _, _, _ := synthesisFixture(t)
	s.AuthorizeReuse = func(_ string, _ string, evidence []store.SynthesisEvidence) error {
		if evidence[0].Tool == "mcp_old" {
			return errors.New("cannot reauthorize")
		}
		return nil
	}
	items := []store.SynthesisEvidence{{ID: "allowed", Tool: "search", Text: "approved"}, {ID: "old", Tool: "mcp_old", Text: "bad\xffdata"}}
	allowed, err := s.authorizedEvidence("s", "root", items)
	if err != nil || len(allowed) != 1 || allowed[0].ID != "allowed" {
		t.Fatalf("excluded legacy source blocked recovery: %+v %v", allowed, err)
	}
	items[0].Text = "bad\xffdata"
	if _, err := s.authorizedEvidence("s", "root", items); !errors.Is(err, store.ErrSynthesisEncoding) {
		t.Fatalf("authorized invalid bytes were not rejected: %v", err)
	}
}

func TestSynthesisRejectsAuthorizedInvalidEvidenceBeforeProvider(t *testing.T) {
	s, db, fake, source := synthesisFixture(t)
	if _, err := db.DB().Exec(`UPDATE delegation_result_views SET view=? WHERE message_id='good'`, "invalid\xffsource"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Start(t.Context(), "s", source, ""); !errors.Is(err, store.ErrSynthesisEncoding) {
		t.Fatalf("missing encoding refusal: %v", err)
	}
	if fake.calls != 0 {
		t.Fatal("provider received non-UTF-8 evidence")
	}
}
