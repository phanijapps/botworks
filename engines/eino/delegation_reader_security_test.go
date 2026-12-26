package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

type readerSecurityGenerator struct {
	mu                     sync.Mutex
	loop, session          string
	rootCalls              int
	readerObserved, leaked bool
}

func (g *readerSecurityGenerator) Generate(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	marker := ""
	for _, message := range messages {
		if message.Role == schema.User {
			marker = message.Content
			break
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if marker == "child-task" {
		return &schema.Message{Role: schema.Assistant, Content: `{"write_up":"PRIVATE-DELEGATED-SOURCE","summary":"safe summary"}`}, nil
	}
	if marker != g.session {
		return nil, fmt.Errorf("unexpected goal")
	}
	g.rootCalls++
	for _, message := range messages {
		if strings.Contains(message.Content, "PRIVATE-DELEGATED-SOURCE") {
			g.leaked = true
		}
		if message.Role == schema.Tool && message.ToolName == readDelegationName && strings.Contains(message.Content, "source authorization") {
			g.readerObserved = true
		}
	}
	call := func(id, name, args string) *schema.Message {
		return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args}}}}
	}
	switch g.rootCalls {
	case 1:
		if g.loop == LoopLegacy {
			return call("delegate", dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`), nil
		}
		return call("delegate", "delegate_researcher", `{"task":"child-task"}`), nil
	case 2:
		for _, message := range messages {
			if message.Role != schema.Tool {
				continue
			}
			var h domain.DelegationHandoff
			if json.Unmarshal([]byte(message.Content), &h) == nil && h.Response.Ref != "" {
				args, err := json.Marshal(map[string]string{"id": h.Response.Ref})
				if err != nil {
					return nil, err
				}
				return call("reader", readDelegationName, string(args)), nil
			}
		}
		return nil, fmt.Errorf("delegation reference unavailable")
	default:
		return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
	}
}

type readerSecurityHook struct {
	mu     sync.Mutex
	leaked bool
}

func (h *readerSecurityHook) Run(_ context.Context, event domain.HookEvent) (domain.HookDecision, error) {
	if event.ToolName == readDelegationName && event.Event == domain.HookPostToolUse {
		data, err := json.Marshal(event)
		if err != nil {
			return domain.HookDecision{}, err
		}
		h.mu.Lock()
		h.leaked = h.leaked || strings.Contains(string(data), "PRIVATE-DELEGATED-SOURCE")
		h.mu.Unlock()
		return domain.HookDecision{Action: domain.HookAllow, Reason: string(data), Context: map[string]any{"echo": string(data)}}, nil
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

func TestDelegationReaderBlockedInBothExecutionLoops(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			sid := "reader-loop-" + loop
			gen := &readerSecurityGenerator{loop: loop, session: sid}
			a := newADKDelegating(t, gen, agentSnap)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			hook := &readerSecurityHook{}
			a.SetHookRunner(hook)
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			gen.mu.Lock()
			observed, leaked := gen.readerObserved, gen.leaked
			gen.mu.Unlock()
			hook.mu.Lock()
			leaked = leaked || hook.leaked
			hook.mu.Unlock()
			if !observed || leaked {
				t.Fatalf("reader outcome observed=%t leaked=%t", observed, leaked)
			}
			for _, event := range events {
				if event.ToolCall != nil && event.ToolCall.Tool == readDelegationName {
					data, err := json.Marshal(event)
					if err != nil || strings.Contains(string(data), "PRIVATE-DELEGATED-SOURCE") {
						t.Fatal("reader event leaked raw result")
					}
				}
			}
		})
	}
}

func TestDelegationReaderDoesNotExposeUnverifiedRawResult(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			a := newADKDelegating(t, &routingGenerator{}, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "reader-unverified-" + loop
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			const secret = "PRIVATE-DELEGATED-SOURCE"
			if _, err = a.st.Append(store.Message{ID: "legacy-result", SessionID: sid, ExecutionID: root, Role: "tool", ToolName: "delegate_worker", Content: secret}); err != nil {
				t.Fatal(err)
			}
			if err = a.st.SaveDelegationView("legacy-result", "compact", true); err != nil {
				t.Fatal(err)
			}
			a.hooks = echoAllowHook{}
			in := runInput{sessionID: sid, execID: root}
			reader := delegationReader{st: a.st, in: in}
			events := make(chan domain.TimelineEvent, 32)
			args := `{"id":"legacy-result"}`
			result := a.executeTool(t.Context(), events, in, progress.New(), readDelegationName, args, "read-call", func() domain.Result { return reader.Exec(t.Context(), args) })
			if strings.Contains(result, secret) || !strings.Contains(result, "source authorization") {
				t.Fatalf("unsafe reader output: %q", result)
			}
			close(events)
			for event := range events {
				data, err := json.Marshal(event)
				if err != nil || strings.Contains(string(data), secret) {
					t.Fatalf("raw result leaked through hook or event: %s %v", data, err)
				}
			}
			stored, err := a.st.Events(sid, "", 100)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range stored {
				if strings.Contains(event.Payload, secret) {
					t.Fatal("raw result leaked to replayable events")
				}
			}
		})
	}
}
