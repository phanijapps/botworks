package domain

import (
	"context"
	"reflect"
	"strings"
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

func TestRenderRosterListsExactlyTheOfferedTools(t *testing.T) {
	caps := []Capability{
		{Name: "memory", Title: "memory (alaya)", Prompt: "Store what matters across sessions.", Provider: listProvider{tools: capTools("memory_remember", "memory_recall", "memory_revise")}, Descriptions: map[string]string{"memory_remember": "store a durable fact"}},
		{Name: "builtin", Title: "builtin", Provider: listProvider{tools: capTools("clock.now", "echo")}},
	}
	// The plane offers memory_remember and clock.now — NOT memory_recall, memory_revise or echo — plus an engine tool no capability describes.
	offered := []Tool{fakeCapTool{name: "memory_remember"}, fakeCapTool{name: "karta_plan", desc: "the plan"}, fakeCapTool{name: "clock.now"}, fakeCapTool{name: "memory_remember"}}
	out := RenderRoster(offered, caps)
	want := []string{"clock.now", "karta_plan", "memory_remember"}
	if got := RosterNames(out); !reflect.DeepEqual(got, want) {
		t.Fatalf("roster names %v, want %v:\n%s", got, want, out)
	}
	for _, must := range []string{"### memory (alaya)", "Store what matters across sessions.", "`memory_remember`: store a durable fact", "### engine", "`karta_plan`: the plan", "`clock.now`: def description of clock.now"} {
		if !strings.Contains(out, must) {
			t.Errorf("roster lacks %q:\n%s", must, out)
		}
	}
	for _, mustNot := range []string{"memory_recall", "memory_revise", "echo"} {
		if strings.Contains(out, mustNot) {
			t.Errorf("roster advertises %q, which the plane does not offer:\n%s", mustNot, out)
		}
	}
}

func TestRenderRosterIsEmptyForNoTools(t *testing.T) {
	if out := RenderRoster(nil, []Capability{{Name: "x", Title: "x", Provider: listProvider{tools: capTools("a")}}}); out != "" {
		t.Fatalf("an empty plane rendered %q", out)
	}
}

func TestWithRosterFillsOrStripsTheMarker(t *testing.T) {
	caps := []Capability{{Name: "builtin", Title: "builtin", Provider: listProvider{tools: capTools("echo")}}}
	filled := WithRoster("Role.\n\n"+ToolRosterMarker+"\n\nSoul.", capTools("echo"), caps)
	if strings.Contains(filled, ToolRosterMarker) || !strings.Contains(filled, "`echo`") {
		t.Fatalf("marker not filled: %q", filled)
	}
	stripped := WithRoster("Role.\n\n"+ToolRosterMarker+"\n\nSoul.", nil, caps)
	if strings.Contains(stripped, ToolRosterMarker) {
		t.Fatalf("marker left in a prompt with no tools: %q", stripped)
	}
}

func TestRegistryPublishReplaceForProviderFor(t *testing.T) {
	r := NewCapabilityRegistry()
	if got := r.For(PlaneChat); got != nil {
		t.Fatalf("empty registry offers %v", got)
	}
	r.Publish(Capability{Name: "memory", Title: "memory", Provider: listProvider{tools: capTools("memory_remember")}})
	r.Publish(Capability{Name: "delegation", Title: "delegation", Planes: []string{PlaneDelegation}, Provider: listProvider{tools: capTools("delegate_a")}})
	r.Publish(Capability{Name: "memory", Title: "memory v2", Provider: listProvider{tools: capTools("memory_remember", "memory_recall")}}) // a remount replaces
	if len(r.For(PlaneChat)) != 1 || r.For(PlaneChat)[0].Title != "memory v2" {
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
	r.Publish(Capability{Name: "mcp", Title: "mcp", Provider: live})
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

// Memory and knowledge share one provider (the alaya system's seven tools);
// the capability that DESCRIBES a tool owns it, so each tool is rendered
// under its own group — never under whichever capability was published last.
func TestSharedProviderToolsGroupByDescription(t *testing.T) {
	seven := listProvider{tools: capTools("memory_remember", "knowledge_connect", "knowledge_schema")}
	caps := []Capability{
		{Name: "memory", Title: "memory (alaya)", Provider: seven, Descriptions: map[string]string{"memory_remember": "store a durable fact"}},
		{Name: "knowledge", Title: "knowledge graph", Provider: seven, Descriptions: map[string]string{"knowledge_connect": "link two entities", "knowledge_schema": "explain the ontology"}},
	}
	out := RenderRoster(seven.Tools(), caps)
	mem, kno := strings.Index(out, "### memory (alaya)"), strings.Index(out, "### knowledge graph")
	if mem < 0 || kno < 0 || mem > kno {
		t.Fatalf("groups missing or out of order:\n%s", out)
	}
	memSection, knSection := out[mem:kno], out[kno:]
	for _, want := range []string{"`memory_remember`: store a durable fact"} {
		if !strings.Contains(memSection, want) {
			t.Errorf("memory section lacks %q:\n%s", want, memSection)
		}
	}
	for _, want := range []string{"`knowledge_connect`: link two entities", "`knowledge_schema`: explain the ontology"} {
		if !strings.Contains(knSection, want) {
			t.Errorf("knowledge section lacks %q:\n%s", want, knSection)
		}
	}
	if strings.Contains(memSection, "knowledge_") || strings.Contains(knSection, "memory_") {
		t.Errorf("a tool landed under the wrong group:\n%s", out)
	}
}
