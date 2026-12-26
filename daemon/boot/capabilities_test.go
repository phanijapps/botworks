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
	"zbot/shard/engine/config"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// Advertised equals offered, on the chat plane, end to end: the lean
// exchange's prompt roster section names exactly the tools its request
// offers — the invariant 14's "unknown tool memory_remember" violated when
// the prompt was a seed file and the roster was hand-wired.
func TestAdvertisedEqualsOffered(t *testing.T) {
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
		if m.Role == "system" && strings.Contains(m.Content, "## Tools offered in this exchange") {
			system = m.Content
		}
	}
	if system == "" {
		t.Fatal("no roster section in the system message")
	}
	if strings.Contains(system, domain.ToolRosterMarker) {
		t.Fatal("the marker reached the model")
	}
	offered := make([]string, 0, len(defs))
	for _, d := range defs {
		offered = append(offered, d.Function.Name)
	}
	sort.Strings(offered)
	advertised := domain.RosterNames(system)
	if strings.Join(advertised, ",") != strings.Join(offered, ",") {
		t.Fatalf("advertised %v\n   offered %v", advertised, offered)
	}
	if !contains(offered, "memory_remember") {
		t.Fatalf("the chat exchange does not offer memory_remember: %v", offered)
	}
	if !strings.Contains(system, "store a durable fact") {
		t.Errorf("the memory capability's own text is not in the roster:\n%s", system)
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
// a store, a provider store, a fake completer, the persona with the roster
// marker, the registry, and the chat plane's tools from it.
func chatForTest(t *testing.T, ctx context.Context, home, mcps string, adopt func(*engineKit), wards ...domain.WardProvider) (*chat.Service, *capturingCompleter, *alaya.System) {
	t.Helper()
	mounted, sys := mountForTest(t, ctx, home, mcps, adopt)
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
	svc.SetPersona(func() (string, error) {
		return "## Role\n\nYou are Karta.\n\n" + domain.ToolRosterMarker + "\n\n## Custom\n\nx", nil
	})
	svc.SetCapabilities(mounted.caps)
	wireChatToolPlane(svc, wardProvider, mounted.caps, db, bus, providers.NewCatalog())
	return svc, fc, sys
}
