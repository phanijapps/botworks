//go:build !einohand

package boot

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"zbot/daemon/chat"
	einoengine "zbot/engine/eino"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/wardtest"
	"zbot/shard/memory/alaya"
	"zbot/shard/tools/core"
	"zbot/zh/domain"
)

// The capabilities the pieces publish (15): the tools shard its builtins
// and its live MCP roster at its mount, the memory piece its memory and
// knowledge tools at its. The product's ward capability arrives through the
// relay the root does for a WardProvider that is a CapabilityPublisher —
// exercised here with a fake publisher, since the daemon may not import
// the product (rule 6.4).
func TestMountPublishesEveryCapability(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	mcps := filepath.Join(home, "config", "mcps")
	if err := mkdirAll(mcps); err != nil {
		t.Fatal(err)
	}
	eng := einoengine.New(nil, nil, nil, core.BuiltinProvider{}, nil)
	mounted, sys := mountForTest(t, ctx, home, mcps, func(k *engineKit) { k.afterToolsMounted = adoptMCPTools(eng) })
	defer mounted.Shutdown(ctx)

	have := map[string]domain.Capability{}
	for _, c := range mounted.caps.For(domain.PlaneResearch) {
		have[c.Name] = c
	}
	for _, name := range []string{"builtin", "mcp", "memory", "knowledge"} {
		c, ok := have[name]
		if !ok {
			t.Fatalf("the registry holds no %q capability (has %v)", name, keysOf(have))
		}
		if c.Title == "" || c.Provider == nil {
			t.Errorf("%s: title %q, provider %v — a capability names what it offers", name, c.Title, c.Provider)
		}
		// The MCP roster is live: with no servers configured it holds nothing
		// — which is the honest answer, not a missing capability.
		if name != "mcp" && len(c.Provider.Tools()) == 0 {
			t.Errorf("%s: no tools", name)
		}
	}
	mem := have["memory"]
	if mem.Descriptions["memory_remember"] == "" || mem.Prompt == "" {
		t.Errorf("memory carries no model-facing text: %+v", mem)
	}
	if !have["memory"].ForPlane(domain.PlaneChat) {
		t.Error("memory is not offered on the chat plane — 14's gap")
	}

	// The product's ward capability, relayed as the root relays it.
	fakeWard := fakeWardPublisher{tools: []string{"ward_index", "ward_use"}}
	for _, c := range fakeWard.Capabilities() {
		mounted.caps.Publish(c)
	}
	// The registry's chat plane: memory and knowledge yes, the builtins
	// no (the lean surface offers no clock/echo — operator direction,
	// now the capability's own declaration), and never the ward
	// declaration's tools (PlaneOwned: a plane binds those to its host).
	roster := toolNamesOf(mounted.caps.ProviderFor(domain.PlaneChat).Tools())
	for _, want := range []string{"memory_remember", "knowledge_about"} {
		if !contains(roster, want) {
			t.Errorf("the chat roster lacks %s: %v", want, roster)
		}
	}
	for _, not := range []string{"clock.now", "echo", "ward_use"} {
		if contains(roster, not) {
			t.Errorf("the registry's chat plane hands out %s: %v", not, roster)
		}
	}
	if !contains(toolNamesOf(mounted.caps.ProviderFor(domain.PlaneResearch).Tools()), "clock.now") {
		t.Error("the research plane lacks the builtins")
	}
	_ = sys
}

// 14's floor: a memory_remember through the chat plane stores a record that
// a later recall finds.
func TestChatRememberStoresARecord(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	svc, fc, sys := chatForEinoTest(t, ctx, home, filepath.Join(home, "config", "mcps"))
	args, _ := json.Marshal(map[string]any{"observations": []map[string]string{{"kind": "fact", "content": "The operator keeps notes in Karta (15 test).", "subject": "user"}}})
	quoted, _ := json.Marshal(string(args)) // the arguments field is a JSON string
	var call providers.ChatToolCall
	if err := json.Unmarshal([]byte(`{"id":"c1","type":"function","function":{"name":"memory_remember","arguments":`+string(quoted)+`}}`), &call); err != nil {
		t.Fatal(err)
	}
	fc.responses = []providers.ChatResponse{
		{FinishReason: "tool_calls", Message: providers.ChatMessage{Role: "assistant", ToolCalls: []providers.ChatToolCall{call}}},
		{Message: providers.ChatMessage{Role: "assistant", Content: "remembered"}},
	}
	out := svc.SendIn(ctx, chat.DefaultSessionID, "Remember that I keep notes in Karta", "fake", "model")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	for _, row := range out.Rows {
		if row.Role == "tool" && strings.Contains(row.Content, "error") {
			t.Fatalf("the tool round errored: %s", row.Content)
		}
	}
	page, err := sys.Recall(ctx, domain.RecallRequest{Query: "notes in Karta", Limit: 5}, domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"})
	if err != nil {
		t.Fatalf("recall: %v", err)
	}
	found := false
	for _, h := range page.Items {
		if strings.Contains(h.Record.Content, "notes in Karta") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the record the chat stored is not recalled: %+v", page.Items)
	}
}

// A plane-owned capability reaches a plane only through the instance the
// plane owns: the chat plane binds the ward tools to its sticky host — the
// declaration's throwaway tools never execute (15's review: the research
// inventory used to take them ahead of the guarded plane).
func TestChatBindsTheWardCapabilityToItsStickyHost(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	root := t.TempDir()
	wp, err := wardtest.New(root)
	if err != nil {
		t.Fatal(err)
	}
	publishing := publishingWard{Provider: wp}
	svc, fc, _ := chatForEinoTest(t, ctx, home, filepath.Join(home, "config", "mcps"), publishing)
	fc.responses = []providers.ChatResponse{{Message: providers.ChatMessage{Role: "assistant", Content: "done"}}}
	if out := svc.SendIn(ctx, chat.DefaultSessionID, "hello", "fake", "model"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	var offered []string
	for _, d := range fc.defs() {
		offered = append(offered, d.Function.Name)
	}
	for _, n := range []string{"ward_use", "ward_create", "ward_list"} {
		if count(offered, n) != 1 {
			t.Errorf("%s offered %d times: %v", n, count(offered, n), offered)
		}
	}
	if count(offered, "wards") > 0 {
		t.Errorf("the index tool offered on the chat plane: %v", offered)
	}
}

// chatForEinoTest is chatForTest with the eino engine adopting the tool
// plane, as the product does.
func chatForEinoTest(t *testing.T, ctx context.Context, home, mcps string, wards ...domain.WardProvider) (*chat.Service, *capturingCompleter, *alaya.System) {
	t.Helper()
	eng := einoengine.New(nil, nil, nil, core.BuiltinProvider{}, nil)
	return chatForTest(t, ctx, home, mcps, func(k *engineKit) { k.afterToolsMounted = adoptMCPTools(eng) }, wards...)
}

// helpers the eino-typed tests use (the engine-less tests under the hand
// build do not)

func count(xs []string, x string) int {
	n := 0
	for _, v := range xs {
		if v == x {
			n++
		}
	}
	return n
}

func toolNamesOf(tools []domain.Tool) []string {
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Def().Name)
	}
	return out
}

func keysOf(m map[string]domain.Capability) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// helpers the eino-typed tests use (the engine-less tests under the hand
// build do not)

// publishingWard is a product's ward provider that publishes its capability
// (domain.CapabilityPublisher) — the declaration's tools come from a
// throwaway host, exactly as the product's does.
type publishingWard struct{ *wardtest.Provider }

func (p publishingWard) Capabilities() []domain.Capability {
	throwaway := p.NewHost()
	return []domain.Capability{{
		Name: "ward", Title: "ward", PlaneOwned: true, Planes: []string{domain.PlaneResearch, domain.PlaneChat},
		Provider: throwaway.Tools().Provider(),
	}}
}

type fakeWardPublisher struct{ tools []string }

func (f fakeWardPublisher) Capabilities() []domain.Capability {
	var ts []domain.Tool
	for _, n := range f.tools {
		ts = append(ts, defOnlyTool{name: n})
	}
	return []domain.Capability{{Name: "ward", Title: "ward", Planes: []string{domain.PlaneResearch, domain.PlaneChat}, PlaneOwned: true, Prompt: "the ward's files", Provider: listProv{ts}}}
}

type defOnlyTool struct{ name string }

func (d defOnlyTool) Def() domain.Def {
	return domain.Def{Name: d.name, Description: "the " + d.name + " tool"}
}
func (d defOnlyTool) Exec(context.Context, string) domain.Result {
	return domain.Result{}
}
