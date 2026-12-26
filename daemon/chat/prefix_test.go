package chat

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

type prefixCompleter struct {
	fakeCompleter
	definitions []string
}

func (c *prefixCompleter) ChatCompletion(ctx context.Context, p providers.Provider, model, token string, messages []providers.ChatMessage, defs []providers.ChatToolDef) (providers.ChatResponse, error) {
	raw, err := json.Marshal(defs)
	if err != nil {
		return providers.ChatResponse{}, err
	}
	c.definitions = append(c.definitions, string(raw))
	return c.fakeCompleter.ChatCompletion(ctx, p, model, token, messages, defs)
}

func TestPrefixFollowsEffectiveRoster(t *testing.T) {
	fc := &prefixCompleter{}
	svc, db := newService(t, fc)
	svc.toolProv = emptyBase{}
	svc.SetPromptComposer(func(context.Context, string) (ComposedPrompt, error) {
		return ComposedPrompt{System: "stable instructions"}, nil
	})
	roster := []domain.Tool{stubTool{"write"}, stubTool{"read"}}
	svc.SetExtraToolsForModel(func(session string, p providers.Provider, model string) []domain.Tool {
		if session != DefaultSessionID || p.Name != "local" || model != "m" {
			return []domain.Tool{stubTool{"read"}}
		}
		return roster
	})
	send := func(session, provider, model string) {
		t.Helper()
		if out := svc.SendIn(t.Context(), session, "question", provider, model); out.Err != nil {
			t.Fatal(out.Err)
		}
	}
	send(DefaultSessionID, "local", "m")
	slices.Reverse(roster)
	send(DefaultSessionID, "local", "m")
	roster = roster[:1]
	send(DefaultSessionID, "local", "m")
	send(DefaultSessionID, "local", "next")
	send(DefaultSessionID, "remote", "m")
	if _, err := db.EnsureSession("other", "chat"); err != nil {
		t.Fatal(err)
	}
	send("other", "local", "m")
	if fc.definitions[0] != fc.definitions[1] || !strings.Contains(fc.definitions[0], "write") || !strings.Contains(fc.definitions[0], "read") {
		t.Fatal("unstable effective roster")
	}
	for _, defs := range fc.definitions[2:] {
		if strings.Contains(defs, "write") || !strings.Contains(defs, "read") {
			t.Fatal("stale authorization")
		}
	}
	if len(fc.lastMessages) != 2 || fc.lastMessages[0].Content != "stable instructions" {
		t.Fatal("cross-session history")
	}
}
