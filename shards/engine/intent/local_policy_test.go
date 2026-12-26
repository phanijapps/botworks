package intent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestLocalOnlyRejectsCloudAndSkipsCloudAnalysis(t *testing.T) {
	fc := &fakeCompleter{responses: []string{wrapperContract}}
	w := newWrapper(fc, wrapSnap(), nil)
	w.Cfg.LocalOnly = func(string) (bool, error) { return true, nil }
	w.Cfg.ModelIsLocal = func(ref string) bool { return ref == "p/local" }
	w.Cfg.BindModel = func(_ context.Context, ref string) (string, string, error) {
		if ref == "p/cloud" {
			return "", "cloud", nil
		}
		return "", "local", nil
	}
	w.Cfg.AnalysisModel = "p/cloud"
	if _, err := w.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s1", Goal: "research something important", Model: "p/cloud"}); err == nil {
		t.Fatal("cloud root accepted for local-only ward")
	}
	events, err := w.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s1", Goal: "research something important", Model: "p/local"})
	if err != nil {
		t.Fatal(err)
	}
	var bypass bool
	for event := range events {
		if event.IntentAnalysis != nil && event.IntentAnalysis.Status == domain.IntentStatusBypassed && strings.Contains(event.IntentAnalysis.Reason, "local-only") {
			bypass = true
		}
	}
	if !bypass {
		t.Fatal("cloud analyst was not explicitly bypassed")
	}
	if !w.Engine.(*fakeEngine).lastReq.LocalOnly {
		t.Fatal("policy did not reach engine")
	}
}

// An explicit local run selection is never raised to the ward or orchestrator
// model, and intent analysis still runs: the analyst is a separate, policy-aware
// model call, so the run model's locality does not gate it.
func TestExplicitLocalSelectionIsNotRaisedButStillAnalyzed(t *testing.T) {
	fc := &fakeCompleter{responses: []string{wrapperContract}}
	w := newWrapper(fc, wrapSnap(), nil)
	w.Cfg.ModelIsLocal = func(ref string) bool { return ref == "p/local" }
	w.Cfg.BindModel = func(_ context.Context, ref string) (string, string, error) {
		if ref == "p/cloud" {
			return "", "cloud", nil
		}
		return "", "local", nil
	}
	w.Cfg.OrchestratorModel = func(string) string { return "p/cloud" }
	w.Cfg.AnalysisModel = "p/cloud"
	events, err := w.RunGoal(context.Background(), domain.GoalRequest{SessionID: "local-explicit", Goal: "research this goal", Model: "p/local"})
	if err != nil {
		t.Fatal(err)
	}
	var analysis *domain.IntentAnalysisPayload
	for event := range events {
		if event.Kind == domain.EventAnalysisCompleted && event.IntentAnalysis != nil {
			analysis = event.IntentAnalysis
		}
	}
	engine := w.Engine.(*fakeEngine)
	if analysis == nil || analysis.Status != domain.IntentStatusAnalyzed {
		t.Fatalf("an explicit local run model must still be analyzed: %+v", analysis)
	}
	if engine.lastReq.Model != "p/local" || engine.lastReq.ModelSource != "user" {
		t.Fatalf("local selection raised: request=%+v", engine.lastReq)
	}
}

// A run model of unknown locality, whether selected explicitly or pinned on
// the agent, still gets intent analysis from the configured analyst.
func TestUnknownOrAgentPinnedLocalModelStillGetsAnalysis(t *testing.T) {
	for _, agentPin := range []bool{false, true} {
		t.Run(fmt.Sprintf("agent_pin=%t", agentPin), func(t *testing.T) {
			snap := wrapSnap()
			if agentPin {
				snap.Agents["local-agent"] = registry.AgentSpec{Name: "local-agent", Model: "p/unknown"}
			}
			w := newWrapper(&fakeCompleter{responses: []string{wrapperContract}}, snap, nil)
			w.Cfg.BindModel = func(context.Context, string) (string, string, error) { return "", "unknown", nil }
			w.Cfg.AnalysisModel = "p/cloud"
			req := domain.GoalRequest{SessionID: "unknown-locality", Goal: "research something", Model: "p/unknown"}
			if agentPin {
				req.Model = ""
				req.Agent = "local-agent"
			}
			events, err := w.RunGoal(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			var analysis *domain.IntentAnalysisPayload
			for event := range events {
				if event.Kind == domain.EventAnalysisCompleted && event.IntentAnalysis != nil {
					analysis = event.IntentAnalysis
				}
			}
			if analysis == nil || analysis.Status != domain.IntentStatusAnalyzed {
				t.Fatalf("unknown root locality must still be analyzed: %+v", analysis)
			}
		})
	}
}

func TestAgentPinIsFrozenAcrossAnalysis(t *testing.T) {
	snap := wrapSnap()
	snap.Agents["worker"] = registry.AgentSpec{Name: "worker", Model: "p/cloud"}
	fc := &fakeCompleter{responses: []string{wrapperContract}}
	w := newWrapper(fc, snap, nil)
	w.Cfg.BindModel = func(context.Context, string) (string, string, error) { return "bound-fingerprint", "cloud", nil }
	w.Analyzer = &Analyzer{Completer: &recordingCompleter{inner: fc, onCall: func(_, _ string) {
		changed := wrapSnap()
		changed.Agents["worker"] = registry.AgentSpec{Name: "worker", Model: "p/local"}
		w.Snapshot = snapFn(changed)
	}}}
	events, err := w.RunGoal(context.Background(), domain.GoalRequest{SessionID: "pin-change", Goal: "research an important question", Agent: "worker"})
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	req := w.Engine.(*fakeEngine).lastReq
	if req.Model != "p/cloud" || req.ModelSource != "agent_pin" || req.ProviderFingerprint != "bound-fingerprint" {
		t.Fatalf("selection was not frozen: %+v", req)
	}
}

func TestAbsentAgentPinStaysAbsentAcrossAnalysis(t *testing.T) {
	snap := wrapSnap()
	snap.Agents["worker"] = registry.AgentSpec{Name: "worker"}
	fc := &fakeCompleter{responses: []string{wrapperContract}}
	w := newWrapper(fc, snap, nil)
	w.Analyzer = &Analyzer{Completer: &recordingCompleter{inner: fc, onCall: func(_, _ string) {
		changed := wrapSnap()
		changed.Agents["worker"] = registry.AgentSpec{Name: "worker", Model: "p/local"}
		w.Snapshot = snapFn(changed)
	}}}
	events, err := w.RunGoal(context.Background(), domain.GoalRequest{SessionID: "empty-pin-change", Goal: "research an important question", Agent: "worker"})
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	req := w.Engine.(*fakeEngine).lastReq
	if req.Model != "" || !req.FreezeAgentModel {
		t.Fatalf("new pin leaked into request: %+v", req)
	}
}

func TestLocalOnlyUnpinnedSuggestionsKeepLocalPreference(t *testing.T) {
	w := newWrapper(&fakeCompleter{}, wrapSnap(), nil)
	w.Cfg.ModelIsLocal = func(ref string) bool { return ref == "p/local" }
	w.Cfg.ValidateModelProposal = func(_ context.Context, selected string, proposal domain.IntentModelProposal) error {
		if selected != proposal.Model {
			return fmt.Errorf("local policy was not passed to validator")
		}
		return nil
	}
	proposals, drops := w.authorizeModels(t.Context(), domain.GoalRequest{LocalOnly: true}, []domain.IntentModelProposal{{Agent: "root", Model: "p/local"}}, nil)
	if len(proposals) != 1 || len(drops) != 0 {
		t.Fatalf("local-only proposal dropped: %+v %v", proposals, drops)
	}
}
