package boot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// The chat plane offers the guarded tools, end to end: the lean exchange's
// request offers the capability plane's guarded `memory_remember` as a
// definition, and the persona reaches the system message (the prompt
// roster section went with it — 30/31).
func TestChatPlaneOffersTheGuardedTools(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	svc, fc, _ := chatForTest(t, ctx, home, filepath.Join(home, "config", "mcps"), nil)
	fc.responses = []providers.ChatResponse{{Message: providers.ChatMessage{Role: "assistant", Content: "done"}}}
	if out := svc.SendIn(ctx, chat.DefaultSessionID, "hello", "fake", "model"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	msgs, defs := fc.last(), fc.defs()
	system := ""
	for _, m := range msgs {
		if m.Role == "system" {
			system = m.Content
		}
	}
	if !strings.Contains(system, "You are Karta.") || strings.Contains(system, "tool-roster") {
		t.Fatalf("the system message = %q", system)
	}
	offered := make([]string, 0, len(defs))
	for _, d := range defs {
		offered = append(offered, d.Function.Name)
	}
	sort.Strings(offered)
	if !contains(offered, "memory_remember") {
		t.Fatalf("the chat exchange does not offer memory_remember: %v", offered)
	}
}

// capturingCompleter records what the exchange asked and answers from a
// script of raw JSON responses.
type capturingCompleter struct {
	mu           sync.Mutex
	responses    []providers.ChatResponse
	calls        int
	lastMessages []providers.ChatMessage
	lastDefs     []providers.ChatToolDef
}

func (f *capturingCompleter) last() []providers.ChatMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastMessages
}
func (f *capturingCompleter) defs() []providers.ChatToolDef {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastDefs
}

func (f *capturingCompleter) ChatCompletion(_ context.Context, _ providers.Provider, _, _ string, messages []providers.ChatMessage, defs []providers.ChatToolDef) (providers.ChatResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastMessages, f.lastDefs = messages, defs
	i := f.calls
	f.calls++
	if i >= len(f.responses) {
		return providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: "done"}}, nil
	}
	return f.responses[i], nil
}

type listProv struct{ tools []domain.Tool }

func (l listProv) Tools() []domain.Tool { return l.tools }

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// chatForTest wires the lean exchange the way the product does (boot.go):
// a store, a provider store, a fake completer, the persona
// marker, the registry, and the chat plane's tools from it.
func chatForTest(t *testing.T, ctx context.Context, home, mcps string, adopt func(*engineKit), wards ...domain.WardProvider) (*chat.Service, *capturingCompleter, *alaya.System) {
	t.Helper()
	kit := &engineKit{}
	if adopt != nil {
		adopt(kit)
	}
	mounted, sys := mountForTest(t, ctx, home, mcps)
	var wardProvider domain.WardProvider
	if len(wards) > 0 {
		wardProvider = wards[0]
		// The root's relay (boot.go): the product's account into the registry.
		if cp, ok := wardProvider.(domain.CapabilityPublisher); ok {
			for _, c := range cp.Capabilities() {
				mounted.caps.Publish(c)
			}
		}
	}
	db, err := store.Open(filepath.Join(home, "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	model := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(model.Close)
	paths := config.NewPaths(home)
	if err := mkdirAll(paths.ProvidersDir); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "fake", Type: "openai-compatible", BaseURL: model.URL + "/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ps.Close)
	bus := eventbus.New()
	fc := &capturingCompleter{}
	svc := chat.NewStoreBacked(db, ps, fc, listProv{}, bus, nil) // an empty base provider, as the product's emptyProvider{}
	svc.SetPromptComposer(func(context.Context, string) (chat.ComposedPrompt, error) {
		return chat.ComposedPrompt{System: "## Role\n\nYou are Karta.\n\n## Custom\n\nx"}, nil
	})
	wireChatToolPlane(svc, wardProvider, mounted.caps, db, bus, kit, providers.NewCatalog())
	return svc, fc, sys
}
