package agents

import (
	"context"
	"errors"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
)

func TestParseCommand(t *testing.T) {
	name, prompt, ok, err := ParseCommand("$coder fix the race test")
	if err != nil || !ok || name != "coder" || prompt != "fix the race test" {
		t.Fatalf("got (%q, %q, %t, %v)", name, prompt, ok, err)
	}
	// Currency values must never parse as agent commands.
	for _, plain := range []string{"$100 budget", "hello $coder", "$USD/EUR rate", "$", "ordinary text"} {
		if _, _, ok, err := ParseCommand(plain); ok || err != nil {
			t.Fatalf("%q should not parse as command: ok=%t err=%v", plain, ok, err)
		}
	}
	if _, _, ok, err := ParseCommand("$coder   "); !ok || !errors.Is(err, ErrMissingPrompt) {
		t.Fatalf("bare $coder: ok=%t err=%v", ok, err)
	}
}

func TestResolveAndVerbs(t *testing.T) {
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{
		"coder":      {Name: "coder", Folder: "/tmp/repo", Description: "Writes code", MaxSteps: 48},
		"researcher": {Name: "researcher", Ward: "markets", Description: "Researches markets", MaxDepth: 1},
	}}
	if _, err := Resolve(snap, "missing"); !errors.Is(err, ErrUnknownAgent) || !strings.Contains(err.Error(), "coder") {
		t.Fatalf("unknown agent error: %v", err)
	}
	list := NewListTool(func() registry.Snapshot { return snap }).Exec(context.Background(), `{}`)
	if list.Err != nil || !strings.Contains(list.Output, "$coder [folder:/tmp/repo]") || !strings.Contains(list.Output, "$researcher [ward:markets]") {
		t.Fatalf("agent list: %+v", list)
	}
	show := NewShowTool(func() registry.Snapshot { return snap }).Exec(context.Background(), `{"name":"coder"}`)
	if show.Err != nil || !strings.Contains(show.Output, "Workspace: folder:/tmp/repo") || !strings.Contains(show.Output, "Max steps: 48") {
		t.Fatalf("agent show: %+v", show)
	}
}
