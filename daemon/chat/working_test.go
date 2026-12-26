package chat

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

func TestWorkingQuickChatGuard(t *testing.T) {
	for _, tc := range []struct {
		name   string
		limit  int
		policy compaction.ContextPolicy
		refuse bool
	}{
		{"known", 20000, compaction.One{}, true},
		{"guard-only", 20000, compaction.InputGuard{}, true},
		{"unknown", 0, compaction.One{}, false},
		{"explicit-none", 20000, compaction.NoopPolicy{}, false},
		{"soft-only", 128000, compaction.One{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fc := &fakeCompleter{}
			svc, _ := newService(t, fc)
			svc.SetInputBudget(func(string, string) int { return tc.limit })
			svc.SetContextPolicy(ClearingPolicy(func(string, string) compaction.ContextPolicy { return tc.policy }))
			question := strings.Repeat("x", 70000)
			out := svc.SendIn(t.Context(), DefaultSessionID, question, "fixture", "model")
			if (out.Err != nil) != tc.refuse || (fc.calls == 0) != tc.refuse {
				t.Fatal(out.Err, fc.calls)
			}
			if !tc.refuse && fc.lastMessages[0].Content != question {
				t.Fatal("current request altered")
			}
		})
	}
}

func TestEvidenceSingleAuthorization(t *testing.T) {
	svc, _ := newService(t, &fakeCompleter{})
	svc.SetInputBudget(func(string, string) int { return 128000 })
	svc.SetContextPolicy(ClearingPolicy(nil))
	for _, first := range []string{"", "data/shell/live.log"} {
		checks := 0
		verify := func() string {
			checks++
			if checks == 1 {
				return first
			}
			if first == "" {
				return "data/shell/live.log"
			}
			return ""
		}
		body := strings.Repeat("x", 12000) + "\n[output summarized; full output saved to data/shell/live.log]"
		msgs := []providers.ChatMessage{{Role: "tool", Capability: "shell", Content: body, Recovery: verify}, {Role: "assistant", Content: "read"}}
		request, _, err := svc.prepareRound(t.Context(), DefaultSessionID, "root", "p", "m", msgs, 0, true)
		if err != nil || checks != 1 || (strings.Contains(request[0].Content, "live.log") != (first != "")) {
			t.Fatal(checks, err)
		}
	}
}

func TestEvidenceUnauthorizedEvenWithoutClearing(t *testing.T) {
	svc, _ := newService(t, &fakeCompleter{})
	msgs := []providers.ChatMessage{{Role: "tool", Capability: "shell", Content: "[output summarized; full output saved to /private/saved.log]"}}
	request, _, err := svc.prepareRound(t.Context(), DefaultSessionID, "root", "p", "m", msgs, 0, false)
	if err != nil || strings.Contains(request[0].Content, "/private") || !strings.Contains(msgs[0].Content, "/private") {
		t.Fatal("unsafe location or overwritten record")
	}
}

func TestWorkingQuickChatProtection(t *testing.T) {
	svc, db := newService(t, &fakeCompleter{})
	root, err := db.EnsureSession(DefaultSessionID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	svc.SetInputBudget(func(string, string) int { return 128000 })
	svc.SetContextPolicy(ClearingPolicy(nil))
	body := strings.Repeat("x", 12000)
	msgs := []providers.ChatMessage{{Role: "system", Content: "instructions"}, {Role: "user", Content: "constraint"}}
	for _, name := range []string{"skill_load", "skill_read", "attachment_open", "shell", "shell", "shell", "shell", "shell", "shell"} {
		msgs = append(msgs, providers.ChatMessage{Role: "tool", Name: "bash", Capability: name, Content: body}, providers.ChatMessage{Role: "assistant", Content: "read"})
	}
	msgs = append(msgs, providers.ChatMessage{Role: "tool", Content: body})
	defs := []providers.ChatToolDef{{Type: "function"}}
	before := compaction.EstimateTokens(chatRequestBytes(msgs, toolDefBytes(defs)))
	got, bytes, err := svc.prepareRound(t.Context(), DefaultSessionID, root, "p", "m", msgs, toolDefBytes(defs), true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got[:8], msgs[:8]) || got[len(got)-1].Content != body || bytes >= chatRequestBytes(msgs, toolDefBytes(defs)) || countCleared(msgs) != 0 {
		t.Fatal("protected or prior body changed")
	}
	events, err := db.Events(DefaultSessionID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Kind != string(domain.EventCompactionTriggered) {
		t.Fatal(events)
	}
	var payload struct {
		Compaction domain.CompactionStats `json:"compaction"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Compaction.TokensBefore != before || payload.Compaction.TokensAfter != compaction.EstimateTokens(bytes) {
		t.Fatal(payload)
	}
}
