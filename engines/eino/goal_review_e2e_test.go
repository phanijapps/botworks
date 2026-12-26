package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
)

type reviewFlowGenerator struct {
	step int
	url  string
}

func (g *reviewFlowGenerator) Generate(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	g.step++
	name, args := "", "{}"
	switch g.step {
	case 1:
		name, args = "karta_plan_step", `{"step_id":"source","action":"start"}`
	case 2:
		name, args = "karta_fetch_url", fmt.Sprintf(`{"url":%q}`, g.url)
	case 3:
		name, args = "karta_plan_step", `{"step_id":"source","action":"complete"}`
	case 4:
		name = "karta_evidence_list"
	case 5:
		var refs []struct {
			ID string `json:"id"`
		}
		for _, message := range messages {
			if message.Role == schema.Tool && message.ToolName == "karta_evidence_list" {
				_ = json.Unmarshal([]byte(message.Content), &refs)
			}
		}
		if len(refs) == 0 {
			return nil, fmt.Errorf("no evidence reference in model context")
		}
		name, args = "karta_assess_requirement", fmt.Sprintf(`{"step_id":"source","criterion":"Cite the reported value","status":"supported","evidence":[{"id":%q,"excerpt":"source reports 42 units"}]}`, refs[0].ID)
	case 6:
		name = goalSynthesisReviewTool
	case 7:
		name, args = "karta_fetch_url", fmt.Sprintf(`{"url":%q}`, g.url+"/again")
	default:
		return &schema.Message{Role: schema.Assistant, Content: "The source reports 42 units, with uncertainty."}, nil
	}
	return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: fmt.Sprintf("review-call-%d", g.step), Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args}}}}, nil
}

func TestReviewFlowStopsExplorationWithoutReplayingSources(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) { testReviewFlowStopsExplorationWithoutReplayingSources(t, loop) })
	}
}

func testReviewFlowStopsExplorationWithoutReplayingSources(t *testing.T, loop string) {
	var fetches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		_, _ = w.Write([]byte("The source reports 42 units."))
	}))
	defer srv.Close()
	g := &reviewFlowGenerator{url: srv.URL}
	a := newADKDelegating(t, g, nil)
	if _, err := a.st.EnsureSession("review-flow", "research"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.ClaimResearchIntent("review-flow", "Find the fact. Cite the reported value"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetLoop(loop); err != nil {
		t.Fatal(err)
	}
	a.SetEvidenceReviewer(func(_ context.Context, req EvidenceReviewRequest, start func(string) error, commit func(EvidenceReviewResult, error) error) error {
		if err := start("prov/reviewer"); err != nil {
			return err
		}
		if len(req.Packet.Sources) != 1 {
			return fmt.Errorf("unexpected source count")
		}
		ref := req.Packet.Sources[0].ID
		verdict := fmt.Sprintf(`{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":[%q]}]}`, ref)
		return commit(EvidenceReviewResult{Model: "prov/reviewer", Text: verdict, FinishReason: "stop", TokensIn: 20, TokensOut: 5}, nil)
	})
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "review-flow", Goal: "Find the fact. Cite the reported value", ResearchIntentOwner: true, Model: "prov/root", MaxSteps: 12, PlanSteps: []domain.IntentPlanStep{{ID: "source", Task: "Find source", AcceptanceCriteria: []string{"Cite the reported value"}}}, Budget: domain.GoalExecutionBudget{MaxModelCalls: 12, RetrievalTimeoutMS: 2000, RetrievalAttemptsPerHost: 3}}))
	if fetches.Load() != 1 {
		for _, event := range events {
			if event.ToolCall != nil {
				t.Logf("tool %s: %s", event.ToolCall.Tool, event.ToolCall.Output)
			}
			if event.EvidenceReview != nil {
				t.Logf("review: %+v", event.EvidenceReview)
			}
		}
		t.Fatalf("exploration continued after review: %d fetches", fetches.Load())
	}
	var sufficient, refused bool
	for _, event := range events {
		if event.EvidenceReview != nil && event.EvidenceReview.Status == "sufficient" {
			sufficient = true
		}
		if event.ToolCall != nil && strings.Contains(event.ToolCall.Output, "exploration") {
			refused = true
		}
	}
	if !sufficient || !refused {
		t.Fatalf("missing review or refusal: sufficient=%t refused=%t", sufficient, refused)
	}
}

// Every verdict outcome is exercised through a real run in both loops. Only a
// sufficient verdict stops exploration, and even that is reported as an
// unverified assessment; conflicting, incomplete and unavailable-source
// verdicts leave exploration running and record no sufficient verdict.
func TestReviewFlowVerdictOutcomesEndToEnd(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, tc := range []struct {
			name, verdict string
			badRef        bool
			wantStatus    string
			wantFetches   int32
		}{
			{"unverified success", `{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":[%q]}]}`, false, "sufficient", 1},
			{"conflicting", `{"goal_covered":true,"no_conflicts":false,"criteria":[{"id":"c1","supported":true,"evidence_refs":[%q]}]}`, false, "insufficient", 2},
			{"incomplete", `{"goal_covered":false,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":[%q]}]}`, false, "insufficient", 2},
			{"unavailable source", `{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":[%q]}]}`, true, "insufficient", 2},
		} {
			t.Run(loop+"/"+tc.name, func(t *testing.T) {
				var fetches atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					fetches.Add(1)
					_, _ = w.Write([]byte("The source reports 42 units."))
				}))
				defer srv.Close()
				a := newADKDelegating(t, &reviewFlowGenerator{url: srv.URL}, nil)
				if _, err := a.st.EnsureSession("review-outcome", "research"); err != nil {
					t.Fatal(err)
				}
				if _, err := a.st.ClaimResearchIntent("review-outcome", "Find the fact. Cite the reported value"); err != nil {
					t.Fatal(err)
				}
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				a.SetEvidenceReviewer(func(_ context.Context, req EvidenceReviewRequest, start func(string) error, commit func(EvidenceReviewResult, error) error) error {
					if err := start("prov/reviewer"); err != nil {
						return err
					}
					ref := ""
					if len(req.Packet.Sources) == 1 {
						ref = req.Packet.Sources[0].ID
					}
					if tc.badRef {
						ref = "not-in-packet"
					}
					return commit(EvidenceReviewResult{Model: "prov/reviewer", Text: fmt.Sprintf(tc.verdict, ref), FinishReason: "stop", TokensIn: 20, TokensOut: 5}, nil)
				})
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "review-outcome", Goal: "Find the fact. Cite the reported value", ResearchIntentOwner: true, Model: "prov/root", MaxSteps: 12, PlanSteps: []domain.IntentPlanStep{{ID: "source", Task: "Find source", AcceptanceCriteria: []string{"Cite the reported value"}}}, Budget: domain.GoalExecutionBudget{MaxModelCalls: 12, RetrievalTimeoutMS: 2000, RetrievalAttemptsPerHost: 3}}))
				var last string
				for _, event := range events {
					if event.EvidenceReview != nil && event.EvidenceReview.Status != "started" {
						last = event.EvidenceReview.Status
					}
				}
				if last != tc.wantStatus {
					t.Fatalf("verdict status %q; want %q", last, tc.wantStatus)
				}
				if fetches.Load() != tc.wantFetches {
					t.Fatalf("fetches = %d; want %d (a sufficient verdict is the only one that stops exploration)", fetches.Load(), tc.wantFetches)
				}
				unverified := false
				for _, event := range events {
					for _, text := range []string{event.Text, toolOutput(event)} {
						if strings.Contains(text, "unverified") {
							unverified = true
						}
						if strings.Contains(text, " verified") && !strings.Contains(text, "unverified") {
							t.Fatalf("model judgment must never be reported as verified: %q", text)
						}
					}
				}
				if tc.wantStatus == "sufficient" && !unverified {
					t.Fatal("a sufficient verdict must be reported as unverified")
				}
			})
		}
	}
}

func toolOutput(event domain.TimelineEvent) string {
	if event.ToolCall != nil {
		return event.ToolCall.Output
	}
	return ""
}

func TestReviewFlowDoesNotReuseNoStoreSource(t *testing.T) {
	var fetches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("The source reports 42 units."))
	}))
	defer srv.Close()
	g := &reviewFlowGenerator{url: srv.URL}
	a := newADKDelegating(t, g, nil)
	if _, err := a.st.EnsureSession("review-no-store", "research"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.ClaimResearchIntent("review-no-store", "Find the fact. Cite the reported value"); err != nil {
		t.Fatal(err)
	}
	var reviews atomic.Int32
	a.SetEvidenceReviewer(func(_ context.Context, _ EvidenceReviewRequest, _ func(string) error, _ func(EvidenceReviewResult, error) error) error {
		reviews.Add(1)
		return nil
	})
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "review-no-store", Goal: "Find the fact. Cite the reported value", ResearchIntentOwner: true, Model: "prov/root", MaxSteps: 12, PlanSteps: []domain.IntentPlanStep{{ID: "source", Task: "Find source", AcceptanceCriteria: []string{"Cite the reported value"}}}, Budget: domain.GoalExecutionBudget{MaxModelCalls: 12, RetrievalTimeoutMS: 2000, RetrievalAttemptsPerHost: 3}}))
	if reviews.Load() != 0 || fetches.Load() == 0 {
		t.Fatal("no-store source reached independent reviewer")
	}
	var rejected bool
	for _, event := range events {
		if event.ToolCall != nil && event.ToolCall.Tool == goalSynthesisReviewTool && strings.Contains(event.ToolCall.Output, "incomplete") {
			rejected = true
		}
		if event.EvidenceReview != nil && event.EvidenceReview.Status == "sufficient" {
			t.Fatal("no-store review reported sufficient")
		}
	}
	if !rejected {
		t.Fatal("no-store review was not rejected for incomplete evidence")
	}
}
