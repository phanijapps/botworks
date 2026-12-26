package einohand

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/sysprompt"
	"zbot/zh/domain"
)

func TestRootPrepWardOrderLocalPolicyAndPromptFiltering(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "prep.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var enteredWard string
	var titled string
	var recallLimit int
	var recallWard string
	var seenPrompt string
	mcpReads := 0
	noSkills := false

	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{
		"markets": {
			Name: "markets",
			Type: registry.AgentWard, WardDefault: true,
			Ward:              "equities",
			MaxSteps:          12,
			MemoryRecallLimit: 5,
			Skills:            &noSkills,
			MCPs:              []string{"alpha"},
			SystemPrompt:      "Markets specialist.",
		},
	}}
	fm := &fakeModel{script: []scriptStep{{text: "done"}}}
	eng := New(Deps{
		Providers: fakeProviders{},
		Store:     st,
		Snapshot:  func() registry.Snapshot { return snap },
		NewModel: func(context.Context, providers.Provider, string, string) (model.ToolCallingChatModel, error) {
			return fm, nil
		},
		RunPrep: &RootPrep{
			WardLocalOnly: func(w string) (bool, error) { return w == "equities", nil },
			ModelIsLocal:  func(m string) bool { return m == "local/m" },
			EnsureWard: func(_ context.Context, _, ward string) error {
				enteredWard = ward
				return nil
			},
			TitleSession: func(_, title string) { titled = title },
			Recall: func(_ context.Context, ward, _ string, limit int) (sysprompt.PreparedRecall, error) {
				recallLimit = limit
				recallWard = ward // the run's ward decides the memory realms it may read (R1); this spec has none
				return sysprompt.PreparedRecall{Facts: []sysprompt.RecallFact{{Line: "shared memory hit"}}}, nil
			},
			MCPServers: func() []sysprompt.MCPServer {
				mcpReads++
				return []sysprompt.MCPServer{{Name: "alpha"}, {Name: "beta"}}
			},
			RenderKind: func(_ string, inputs sysprompt.Inputs, _ bool) (string, error) {
				r, _ := inputs["recall"]()
				m, _ := inputs["mcp"]()
				b, _ := inputs["budget"]()
				seenPrompt = strings.Join([]string{r, m, b}, "\n")
				return seenPrompt, nil
			},
		},
	})

	// Cloud model against local-only ward must fail BEFORE EnsureWard mutates state.
	if _, err := eng.RunGoal(t.Context(), domain.GoalRequest{
		SessionID: "s-cloud",
		Goal:      "$markets analyze Q3",
		Model:     "cloud/gpt",
	}); err == nil || enteredWard != "" {
		t.Fatalf("cloud model must fail before EnsureWard: err=%v enteredWard=%q", err, enteredWard)
	}

	// Local model succeeds, enters ward, honors recall limit, filters MCP section, and auto-titles.
	ch, err := eng.RunGoal(t.Context(), domain.GoalRequest{
		SessionID: "s-local",
		Goal:      "$markets Analyze Q3 Earnings!",
		Model:     "local/m",
	})
	if err != nil {
		t.Fatalf("RunGoal($markets): %v", err)
	}
	events := drain(t, ch)
	var sawRecall bool
	for _, event := range events {
		if event.Kind == domain.EventMemoryRecallContext && event.MemoryRecall != nil {
			sawRecall = event.MemoryRecall.Status == "added" && event.MemoryRecall.GoalMessageID != "" &&
				event.MemoryRecall.MemoryCount == 1 && event.MemoryRecall.KnowledgeCount == 0 &&
				event.Text == "Automatic Alaya recall"
		}
	}
	if !sawRecall {
		t.Fatal("missing count-only automatic recall event")
	}
	if enteredWard != "equities" {
		t.Fatalf("expected ward equities, got %q", enteredWard)
	}
	if recallLimit != 5 {
		t.Fatalf("expected recall limit 5, got %d", recallLimit)
	}
	if recallWard != "equities" {
		t.Fatalf("the run's ward reaches recall — this spec is in equities, got %q", recallWard)
	}
	if titled != "analyze q3 earnings" {
		t.Fatalf("expected auto-title 'analyze q3 earnings', got %q", titled)
	}
	if !strings.Contains(seenPrompt, "shared memory hit") || !strings.Contains(seenPrompt, "alpha") || strings.Contains(seenPrompt, "beta") || !strings.Contains(seenPrompt, "Step budget: 12") {
		t.Fatalf("prompt filtering mismatch:\n%s", seenPrompt)
	}
	if mcpReads != 1 {
		t.Fatalf("expected MCPServers called once (lazily), got %d", mcpReads)
	}
}

type wardPromptFixture struct {
	domain.WardRuntimeFiles
}

func (wardPromptFixture) ReadRunInstructions(ward, agent string) (string, string, error) {
	if ward != "notes" || (agent != "" && agent != "archivist") {
		return "", "", fmt.Errorf("unexpected prompt lookup: %s/%s", ward, agent)
	}
	return "Approved instructions from disk.", "", nil
}

func (wardPromptFixture) ReadWardMemory(ward string) (string, error) {
	if ward != "notes" {
		return "", fmt.Errorf("unexpected memory lookup: %s", ward)
	}
	return "Retain original links.", nil
}

func TestWardPromptAndGuidanceWithAlayaDisabled(t *testing.T) {
	h := newHarness(t, scriptStep{text: "done"})
	enabled := false
	h.agent = &registry.AgentSpec{Name: "archivist", Type: registry.AgentWard, Ward: "notes",
		WardPrompt: true, SystemPrompt: "Stale inline prompt.", AlayaEnabled: &enabled}
	engine := h.start()
	engine.deps.RunPrep = &RootPrep{
		EnsureWard: func(context.Context, string, string) error { return nil },
		WardFiles:  wardPromptFixture{},
		Recall: func(context.Context, string, string, int) (sysprompt.PreparedRecall, error) {
			t.Error("automatic Alaya recall was called")
			return sysprompt.PreparedRecall{}, nil
		},
		RenderKind: func(string, sysprompt.Inputs, bool) (string, error) { return "Runtime instructions.", nil },
	}
	var recorded bool
	engine.deps.WardRunCompleted = func(sessionID, outcome string, _ time.Time) error {
		status, _, err := h.st.ExecutionResult("exec-root-" + sessionID)
		recorded = err == nil && status == "completed" && outcome == status
		return err
	}
	ch, err := h.run(t.Context(), "Sort my notes")
	if err != nil {
		t.Fatal(err)
	}
	drain(t, ch)
	if !recorded {
		t.Fatal("ward completion was not projected after durable execution completion")
	}
	prompt := h.model.requests[0][0].Content
	for _, part := range []string{"Approved instructions from disk.", "Retain original links.", "Runtime instructions."} {
		if !strings.Contains(prompt, part) {
			t.Errorf("missing %q in system prompt %q", part, prompt)
		}
	}
	if strings.Contains(prompt, "Stale inline prompt.") {
		t.Fatalf("inline instructions superseded ward prompt.md: %q", prompt)
	}
}

type fixedWardProvider struct{ cfg providers.Provider }

func (p fixedWardProvider) ResolvedLookup(context.Context, string) (providers.Provider, string, error) {
	return p.cfg, "test-token", nil
}

func TestLocalWardProviderCannotChangeBetweenBindingAndDispatch(t *testing.T) {
	local := providers.Provider{Name: "fake", Type: "openai-compatible", BaseURL: "http://127.0.0.1:8080", Locality: "local"}
	remote := local
	remote.BaseURL, remote.Locality = "https://remote.invalid", "cloud"
	h := newHarness(t)
	engine := h.start()
	engine.deps.Providers = fixedWardProvider{cfg: remote}
	engine.deps.NewModel = func(context.Context, providers.Provider, string, string) (model.ToolCallingChatModel, error) {
		t.Error("a changed provider received a local-only binding")
		return nil, fmt.Errorf("unexpected model binding")
	}
	engine.deps.RunPrep = &RootPrep{
		LocalOnly: func(string) (bool, error) { return true, nil },
		BindModel: func(context.Context, string) (string, string, error) {
			return providers.RoutingFingerprint(local), "local", nil
		},
		RenderKind: func(string, sysprompt.Inputs, bool) (string, error) { return "private instructions", nil },
	}
	if _, err := h.run(t.Context(), "private task"); err == nil || !strings.Contains(err.Error(), "provider changed before dispatch") {
		t.Fatalf("expected startup to reject the endpoint change, got %v", err)
	}
	parent := driveInput{provider: local, req: resolvedRequest{provider: "fake", modelID: "test", localOnly: true, wardRules: "private ward instructions"}}
	err := engine.startChild(t.Context(), runScope{}, nil, parent, registry.AgentSpec{Name: "reviewer"}, "private task")
	if err == nil || !strings.Contains(err.Error(), "provider changed before delegation") {
		t.Fatalf("expected delegation to reject the endpoint change, got %v", err)
	}
}

func TestAuthoredPromptInNamedAndScheduledRuns(t *testing.T) {
	for _, tc := range []struct {
		name, idPrefix, soul, expectedSoul string
	}{
		{"named custom", "s-", "# Speak plainly.", "# Speak plainly."},
		{"scheduled inherited", "sched-", "", "Inherited persona."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session := tc.idPrefix + "archive"
			h := newHarness(t, scriptStep{text: "done"})
			h.agent = &registry.AgentSpec{
				Name: "archivist", Type: registry.AgentWard, Ward: "notes", Soul: tc.soul,
				OperatingInstructions: &registry.OperatingInstructions{
					Goal: "Keep sources.", Workflow: "List open questions.", Guardrails: "Ask before changing files.",
					Identity: "Act as an archivist.", Procedure: "Preserve links.", ToolsAndMemory: "Read ward memory first.",
				},
			}
			if err := h.st.CreateResearchSession(session, "Archive", "", "notes"); err != nil {
				t.Fatal(err)
			}
			engine := h.start()
			engine.deps.RunPrep = &RootPrep{
				EnsureWard: func(context.Context, string, string) error { return nil },
				WardFiles:  wardPromptFixture{},
				RenderKind: func(_ string, inputs sysprompt.Inputs, _ bool) (string, error) {
					mode, err := inputs[sysprompt.AgentSoulMode]()
					if err != nil || mode == "only" {
						return "Inherited persona.", err
					}
					return "Runtime instructions.", nil
				},
			}
			ch, err := engine.RunGoal(t.Context(), domain.GoalRequest{
				SessionID: session, Goal: "Sort these notes.", Agent: h.agent.Name, Model: "fake/m",
			})
			if err != nil {
				t.Fatal(err)
			}
			drain(t, ch)
			prompt := h.model.requests[0][0].Content
			authored := *h.agent
			if tc.soul == "" {
				authored.InheritedSoul = tc.expectedSoul
			}
			if strings.Count(prompt, authored.AuthoredPrompt()) != 1 {
				t.Fatalf("model request does not contain the exact authored block: %q", prompt)
			}
			for _, expected := range []string{tc.expectedSoul, "Keep sources.", "Act as an archivist.", "Preserve links.", "Read ward memory first.", "List open questions.",
				"Ask before changing files.", "Approved instructions from disk.", "Retain original links.", "Runtime instructions."} {
				if strings.Count(prompt, expected) != 1 {
					t.Errorf("want %q exactly once in %q", expected, prompt)
				}
			}
			if tc.soul != "" && strings.Contains(prompt, "Inherited persona.") {
				t.Errorf("custom Soul did not replace the inherited persona: %q", prompt)
			}
		})
	}
}

func TestAgentRecallPolicy(t *testing.T) {
	off := false
	for _, tc := range []struct {
		name, status string
		enabled      *bool
		fail         bool
		calls        int
	}{
		{"registered", "added", nil, false, 1},
		{"disabled", "disabled", &off, false, 0},
		{"unavailable", "failed", nil, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := registry.AgentSpec{Name: "new-observer", Type: registry.AgentWard, Ward: "observatory", MemoryRecall: tc.enabled, MemoryRecallLimit: 3}
			calls := 0
			prep := &RootPrep{Recall: func(_ context.Context, ward, goal string, limit int) (sysprompt.PreparedRecall, error) {
				calls++
				if ward != spec.Ward || goal != "Harbor" || limit != 3 {
					t.Fatalf("unexpected scope or limit %q %q %d", ward, goal, limit)
				}
				if tc.fail {
					return sysprompt.PreparedRecall{Facts: []sysprompt.RecallFact{{Line: "partial data"}}}, fmt.Errorf("lookup failed")
				}
				return sysprompt.PreparedRecall{Facts: []sysprompt.RecallFact{{Line: "saved fact"}, {Line: "graph fact", Graph: true}}}, nil
			}}
			var status domain.MemoryRecallContext
			inputs := (&Engine{}).rootPromptInputs(t.Context(), prep, "session", "Harbor", 4, true, spec, &status)
			for range 2 {
				body, err := inputs["recall"]()
				if err != nil || (tc.status == "added" && (!strings.Contains(body, "saved fact") || !strings.Contains(body, "graph fact"))) || (tc.status != "added" && body != "") {
					t.Fatalf("unexpected recall %q %v", body, err)
				}
			}
			if calls != tc.calls || status.Status != tc.status {
				t.Fatalf("lookup count %d status %s", calls, status.Status)
			}
		})
	}
}
