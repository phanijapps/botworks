package domain

import (
	"context"
	"reflect"
	"testing"
)

// fakeCapTool is a tool with just a name and a description.
type fakeCapTool struct{ name, desc string }

func (f fakeCapTool) Def() Def                                { return Def{Name: f.name, Description: f.desc} }
func (f fakeCapTool) Exec(_ context.Context, _ string) Result { return Result{} }

func capTools(names ...string) []Tool {
	out := make([]Tool, 0, len(names))
	for _, n := range names {
		out = append(out, fakeCapTool{name: n, desc: "def description of " + n})
	}
	return out
}

type listProvider struct{ tools []Tool }

func (l listProvider) Tools() []Tool { return l.tools }

func TestRegistryPublishReplaceForProviderFor(t *testing.T) {
	r := NewCapabilityRegistry()
	if got := r.For(PlaneChat); got != nil {
		t.Fatalf("empty registry offers %v", got)
	}
	r.Publish(Capability{Name: "memory", Provider: listProvider{tools: capTools("memory_remember")}})
	r.Publish(Capability{Name: "delegation", Planes: []string{PlaneDelegation}, Provider: listProvider{tools: capTools("delegate_a")}})
	r.Publish(Capability{Name: "memory", Provider: listProvider{tools: capTools("memory_remember", "memory_recall")}}) // a remount replaces
	if len(r.For(PlaneChat)) != 1 || r.For(PlaneChat)[0].Name != "memory" {
		t.Fatalf("chat sees %v", r.For(PlaneChat))
	}
	if len(r.For(PlaneDelegation)) != 2 {
		t.Fatalf("delegation sees %v", r.For(PlaneDelegation))
	}
	names := toolNames(r.ProviderFor(PlaneChat).Tools())
	if !reflect.DeepEqual(names, []string{"memory_recall", "memory_remember"}) {
		t.Fatalf("chat roster %v", names)
	}
	// Live: a capability whose provider changes answers for what it holds now.
	live := &liveProvider{}
	r.Publish(Capability{Name: "mcp", Provider: live})
	if names := toolNames(r.ProviderFor(PlaneChat).Tools()); len(names) != 2 {
		t.Fatalf("mcp holds nothing yet: %v", names)
	}
	live.set(capTools("mcp_x"))
	if names := toolNames(r.ProviderFor(PlaneChat).Tools()); !reflect.DeepEqual(names, []string{"mcp_x", "memory_recall", "memory_remember"}) {
		t.Fatalf("after mcp publishes a tool: %v", names)
	}
	var nilRegistry *CapabilityRegistry
	if got := nilRegistry.ProviderFor(PlaneChat).Tools(); got != nil {
		t.Fatalf("a nil registry offers %v", got)
	}
}

type liveProvider struct{ tools []Tool }

func (l *liveProvider) Tools() []Tool { return l.tools }
func (l *liveProvider) set(t []Tool)  { l.tools = t }

func toolNames(tools []Tool) []string {
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Def().Name)
	}
	sortStrings(out)
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
