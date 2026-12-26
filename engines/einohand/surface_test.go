package einohand

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/surface"
	"zbot/zh/domain"
)

func TestSurfaceOutcomeAfterStaging(t *testing.T) {
	for _, tc := range []struct {
		name           string
		cancel         bool
		breakDelivery  bool
		replyAfterStop bool
	}{
		{name: "stop while awaiting final answer", cancel: true},
		{name: "provider response arrives after stop", cancel: true, replyAfterStop: true},
		{name: "committed card survives missed broadcast", breakDelivery: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const sessionID = "surface-attempt"
			command := `karta ui publish --json '{"blocks":[{"component":"Summary","title":"Fixture","text":"Staged result"}]}'`
			release := make(chan struct{})
			answer := scriptStep{text: "Written answer", block: tc.cancel}
			if tc.replyAfterStop {
				answer.block = false
				answer.react = func([]*schema.Message) *schema.Message {
					<-release
					return nil
				}
			}
			h := newHarness(t, scriptStep{calls: []schema.ToolCall{{ID: "call-fixture",
				Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(command)}}}}, answer)
			h.agent = &registry.AgentSpec{Name: "writer", Type: registry.AgentWard, Ward: "fixture", GenerativeUI: true}
			if err := h.st.CreateResearchSession(sessionID, "Fixture", h.agent.Name, h.agent.Ward); err != nil {
				t.Fatal(err)
			}
			if tc.cancel {
				h.hooks = &fakeHooks{onEvent: func(event domain.HookEvent) {
					if event.Event == domain.HookPostToolUse && event.ToolName == surfaceToolName {
						if _, err := h.engine.Steer(t.Context(), sessionID, "Keep the answer short."); err != nil {
							t.Error(err)
						}
					}
				}}
			}
			e := h.start()
			if tc.breakDelivery {
				publish := e.publish
				e.publish = func(ctx context.Context, event domain.TimelineEvent) error {
					if event.Kind == domain.EventSurfacePublished {
						return errors.New("broadcast unavailable")
					}
					return publish(ctx, event)
				}
			}
			events, err := e.RunGoal(t.Context(), domain.GoalRequest{SessionID: sessionID, Agent: h.agent.Name, Model: "fake/m", Goal: "Fixture"})
			if err != nil {
				t.Fatal(err)
			}
			if tc.cancel {
				waitFor(t, func() bool { return h.model.callCount() == 2 })
				id := e.CancellableRunID(sessionID)
				cancelled := id != "" && e.CancelRun(sessionID, id)
				close(release)
				if !cancelled {
					t.Fatal("staged attempt could not be cancelled")
				}
			}
			drain(t, events)
			if tc.cancel && (steeringRows(t, h, sessionID, "dispatched") != 1 ||
				steeringRows(t, h, sessionID, "undelivered") != 1) {
				t.Fatal("cancellation left steering without a terminal receipt")
			}
			rows, err := h.st.Replay(sessionID, 0, 20)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, row := range rows {
				if row.Surface != "" {
					count++
				}
			}
			if tc.cancel && count != 0 || !tc.cancel && count != 1 {
				t.Fatalf("unexpected committed cards: %d", count)
			}
			timeline, err := h.st.Events(sessionID, "", 100)
			if err != nil {
				t.Fatal(err)
			}
			published := 0
			for _, event := range timeline {
				if event.Kind == string(domain.EventSurfacePublished) {
					published++
				}
			}
			if published != count {
				t.Fatalf("%d cards and %d publication events", count, published)
			}
		})
	}
}

func TestSurfaceFinalizesWithoutToolsAtStepBound(t *testing.T) {
	const sessionID = "surface-finalize"
	buildCall := func(id, component, value string) schema.ToolCall {
		command := `karta ui publish --json '{"blocks":[{"component":"` + component + `","title":"Fixture","text":"` + value + `"}]}'`
		return schema.ToolCall{ID: id, Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(command)}}
	}
	h := newHarness(t,
		scriptStep{calls: []schema.ToolCall{buildCall("invalid", "Unsupported", "Bad result")}},
		scriptStep{calls: []schema.ToolCall{buildCall("first", "Summary", "Accepted result"), buildCall("second", "Summary", "Duplicate result")}},
		scriptStep{reasoning: "The card stands; close with text.", text: "Standalone answer"},
	)
	h.agent = &registry.AgentSpec{Name: "writer", Type: registry.AgentWard, Ward: "fixture", GenerativeUI: true}
	if err := h.st.CreateResearchSession(sessionID, "Fixture", h.agent.Name, h.agent.Ward); err != nil {
		t.Fatal(err)
	}
	events, err := h.start().RunGoal(t.Context(), domain.GoalRequest{SessionID: sessionID, Agent: h.agent.Name, Model: "fake/m", Goal: "Fixture", MaxSteps: 2})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, events)
	tools := h.model.toolsOf()
	if len(tools) != 3 || len(tools[0]) != 1 || len(tools[1]) != 1 || len(tools[2]) != 0 {
		t.Fatalf("expected two tool-capable requests and one tool-free answer, got %v", tools)
	}
	rows, err := h.st.Replay(sessionID, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	answer := rows[len(rows)-1]
	if answer.Content != "Standalone answer" || !strings.Contains(answer.Surface, "Accepted result") || strings.Contains(answer.Surface, "Duplicate result") {
		t.Fatalf("unexpected card on final reply: %+v", answer)
	}
	// The staged answer keeps its thinking too (the row the card is attached to).
	if answer.Reasoning != "The card stands; close with text." {
		t.Fatalf("the staged answer keeps the step's reasoning: %q", answer.Reasoning)
	}
}

func TestSurfaceHelpShowsOneValidMultiImageCommand(t *testing.T) {
	help := helpForVerb([]domain.Tool{&stagedSurface{}}, nil, "ui publish")
	if help.code != "" || !strings.Contains(help.output, surfaceImageExample) {
		t.Fatalf("image publication example is missing: %s", help.output)
	}
	command, err := Parse(surfaceImageExample)
	if err != nil {
		t.Fatal(err)
	}
	var draft surface.Draft
	if err := surface.Decode(string(command.JSON), &draft); err != nil {
		t.Fatal(err)
	}
	if len(draft.Blocks) != 2 || draft.Blocks[0].Image == nil || draft.Blocks[1].Image == nil {
		t.Fatal("help must show two separate image blocks")
	}
	if _, err := surface.Compile("preview", draft.Blocks); err != nil {
		t.Fatalf("help describes an invalid result: %v", err)
	}
}

func TestSurfaceScriptRequiresCurrentApprovedStep(t *testing.T) {
	const draft = `'{"blocks":[{"component":"Summary","title":"Fixture","text":"private-script-marker"}]}'`
	for _, tc := range []struct {
		name, prefix, expected string
		deny, published        bool
	}{
		{name: "approved", prefix: "cd . && ", expected: "Result card staged", published: true},
		{name: "outer hook veto", prefix: "cd . && ", expected: "suppressed by a post-tool hook", deny: true},
		{name: "stale shell identity", prefix: "cd . && KARTA_STEP=stale ", expected: "No result card was staged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const sessionID = "surface-script"
			command := tc.prefix + "karta ui publish --json " + draft
			h := newHarness(t, scriptStep{calls: []schema.ToolCall{{ID: "script-card", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(command)}}}}, scriptStep{text: "Written answer"})
			h.agent = &registry.AgentSpec{Name: "writer", Type: registry.AgentWard, Ward: "fixture", GenerativeUI: true}
			base := t.TempDir()
			h.runDir = func(id string) string { return filepath.Join(base, id) }
			h.tools = []domain.Tool{&scriptShell{}}
			if tc.deny {
				h.hooks = &fakeHooks{postDecisions: map[string]domain.HookDecision{ShellInner: {Action: domain.HookBlock}}}
			}
			if err := h.st.CreateResearchSession(sessionID, "Fixture", h.agent.Name, h.agent.Ward); err != nil {
				t.Fatal(err)
			}
			events, err := h.start().RunGoal(t.Context(), domain.GoalRequest{SessionID: sessionID, Agent: h.agent.Name, Model: "fake/m", Goal: "Fixture"})
			if err != nil {
				t.Fatal(err)
			}
			drain(t, events)
			rows, err := h.st.Replay(sessionID, 0, 20)
			if err != nil {
				t.Fatal(err)
			}
			published, expected, refused := 0, false, false
			for _, row := range rows {
				if row.Surface != "" {
					published++
				}
				if row.ToolName == ShellInner && strings.Contains(row.Content, tc.expected) {
					expected = true
				}
				if row.ToolName == surfaceToolName && strings.Contains(row.Content, "include a literal") {
					refused = true
				}
				if strings.Contains(row.Content, "private-script-marker") || strings.Contains(row.ToolCalls, "private-script-marker") {
					t.Fatal("raw script draft leaked into transcript")
				}
			}
			if tc.name == "stale shell identity" && !refused {
				t.Fatal("stale script did not receive a typed refusal")
			}
			if (published == 1) != tc.published || !expected {
				t.Fatalf("published %d, expected receipt %v", published, expected)
			}
			for _, request := range h.model.requestsOf() {
				for _, message := range request {
					if strings.Contains(message.Content, "private-script-marker") {
						t.Fatal("raw draft leaked into model request")
					}
					for _, call := range message.ToolCalls {
						if strings.Contains(call.Function.Arguments, "private-script-marker") {
							t.Fatal("raw draft leaked into tool call history")
						}
					}
				}
			}
		})
	}
}

func TestSurfaceScriptMarkerSkipsQuotedExamples(t *testing.T) {
	for command, want := range map[string]bool{
		`cd . && karta ui publish --json '{"blocks":[]}'`:      true,
		`cd .; timeout 20 karta ui publish --json @draft.json`: true,
		`grep 'karta ui publish --json' file`:                  false,
		`printf "karta ui publish --json"`:                     false,
		`karta ui publish --json '{}'`:                         false,
	} {
		if got := isSurfaceScript(command); got != want {
			t.Errorf("%q: got %v, want %v", command, got, want)
		}
	}
}

func TestQuickChatPowerShellSurfaceRedaction(t *testing.T) {
	q := &QuickChatSurface{}
	args := `{"command":"karta ui publish --json '{\"private\":\"draft\"}'","description":"stage"}`
	for _, name := range []string{"bash", "powershell"} {
		got, redacted := q.RedactCall(name, args)
		if !redacted || strings.Contains(got, "private") {
			t.Fatalf("%s: draft persisted: %s", name, got)
		}
	}
}
