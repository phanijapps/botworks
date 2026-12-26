package boot

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelrouting"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// TestChatContextPolicyIsWired (39): the chat plane carries the engine's
// policy — a Quick Chat request over half its model's limit clears its
// oldest tool results; a model with no resolvable ceiling clears nothing.
func TestChatContextPolicyIsWired(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	lookup := func(name string) (providers.Provider, error) {
		return providers.Provider{Name: name, BaseURL: "http://fake.invalid/v1"}, nil
	}
	resolve := func(context.Context, providers.Provider) (string, error) { return "", nil }
	fc := &chatRecordingCompleter{}
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	live := make(chan domain.TimelineEvent, 16)
	sub := bus.Subscribe(context.Background(), chat.DefaultSessionID)
	go func() {
		for evt := range sub.Events() {
			live <- evt
		}
	}()
	svc := chat.New(st, lookup, resolve, fc, emptyProvider{}, bus, nil)
	svc.SetPromptComposer(func(context.Context, string) (chat.ComposedPrompt, error) {
		return chat.ComposedPrompt{System: "<role>Karta.</role>"}, nil
	})
	kit := &engineKit{budget: func(provider, model string) (int, error) {
		if model == "invalid" {
			return 0, modelrouting.ErrInvalidInputBudget
		}
		if model == "known" {
			return 10000, nil
		}
		return 0, fmt.Errorf("unresolvable")
	}}
	wireChatContextPolicy(svc, kit, compaction.PoliciesFromConfig(config.CompactionConfig{}, compaction.KnownPolicies(), nil).For)
	sid := chat.DefaultSessionID
	if _, err := st.EnsureSession(sid, "chat"); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 3000)
	for i := 1; i <= 6; i++ {
		call := fmt.Sprintf(`[{"id":"c%d","type":"function","function":{"name":"bash","arguments":"{}"}}]`, i)
		for _, m := range []store.Message{
			{ID: fmt.Sprintf("a%d", i), SessionID: sid, ExecutionID: "exec-root-" + sid, Role: "assistant", Content: "", ToolCalls: call},
			{ID: fmt.Sprintf("t%d", i), SessionID: sid, ExecutionID: "exec-root-" + sid, Role: "tool", ToolCallID: fmt.Sprintf("c%d", i), ToolName: "bash", Content: big},
		} {
			if _, err := st.Append(m); err != nil {
				t.Fatal(err)
			}
		}
	}
	if out := svc.SendIn(context.Background(), sid, "hi", "p", "known"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if cleared := countCleared(fc.last); cleared == 0 {
		t.Fatalf("the wired policy cleared nothing: %d tool rows", countTools(fc.last))
	}
	// the live frame carries the text and the stats (not a blank frame)
	deadline := time.After(2 * time.Second)
	for seen := false; !seen; {
		var evt domain.TimelineEvent
		select {
		case evt = <-live:
		case <-deadline:
			t.Fatal("no live clearing frame")
		}
		if evt.Kind != domain.EventCompactionTriggered {
			continue // the send's own frames come first
		}
		seen = true
		if !strings.Contains(evt.Text, "cleared") || evt.Compaction == nil || evt.Compaction.Strategy != "clear" || evt.Compaction.MessagesBefore == 0 {
			t.Fatalf("the live clearing frame: %+v", evt)
		}
	}
	fc.last = nil
	if out := svc.SendIn(t.Context(), sid, "hi", "p", "invalid"); out.Err == nil || fc.last != nil {
		t.Fatal("invalid reserve reached provider")
	}
	if out := svc.SendIn(context.Background(), sid, "hi", "p", "unknown"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if cleared := countCleared(fc.last); cleared != 0 || countTools(fc.last) != 6 {
		t.Fatalf("an unresolvable ceiling cleared %d of %d", cleared, countTools(fc.last))
	}
}

type chatRecordingCompleter struct{ last []providers.ChatMessage }

func (c *chatRecordingCompleter) ChatCompletion(_ context.Context, _ providers.Provider, _, _ string, msgs []providers.ChatMessage, _ []providers.ChatToolDef) (providers.ChatResponse, error) {
	c.last = msgs
	return providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: "ok"}}, nil
}

func countCleared(msgs []providers.ChatMessage) int {
	n := 0
	for _, m := range msgs {
		if m.Role == "tool" && strings.HasPrefix(m.Content, "[cleared: ") {
			n++
		}
	}
	return n
}

func countTools(msgs []providers.ChatMessage) int {
	n := 0
	for _, m := range msgs {
		if m.Role == "tool" {
			n++
		}
	}
	return n
}
