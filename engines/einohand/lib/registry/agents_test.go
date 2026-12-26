package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAgentsYAMLDelegationFields(t *testing.T) {
	dir := t.TempDir()
	ag := filepath.Join(dir, "agents")
	if err := os.MkdirAll(ag, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(ag, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("research.yaml", "name: research-agent\ndescription: Gathers and synthesizes evidence.\ndisplay_name: Research Agent\nmodel: zai/glm-5.3\ntools:\n  - clock_now\nmax_depth: 1\nsystem_prompt: You research things.\n")
	write("plain.yaml", "name: plain\nsystem_prompt: No description, no depth.\n")
	write("bad.yaml", "name: bad\nsurprise: yes\nsystem_prompt: Unknown field.\n")
	reg := New()
	snap, errs := reg.LoadAll(Dirs{Agents: ag})
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "bad") {
		t.Fatalf("want exactly the bad-file error, got %v", errs)
	}
	r := snap.Agents["research-agent"]
	if r.Description == "" || r.DisplayName == "" || r.MaxDepth != 1 || r.SystemPrompt != "You research things." {
		t.Fatalf("fields lost: %+v", r)
	}
	if p := snap.Agents["plain"]; p.Description != "" || p.MaxDepth != 0 {
		t.Fatalf("plain agent should have zero delegation metadata: %+v", p)
	}
}

func TestAgentSpecRequireToolUse(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("guard.yaml", "name: guard\ndescription: d\nrequire_tool_use: true\n")
	write("plain.yaml", "name: plain\ndescription: d\nsystem_prompt: body\n")
	snap, errs := New().LoadAll(Dirs{Agents: dir})
	if len(errs) > 0 {
		t.Fatalf("load errors: %+v", errs)
	}
	if !snap.Agents["guard"].RequireToolUse {
		t.Fatal("require_tool_use must load from YAML")
	}
	if snap.Agents["plain"].RequireToolUse {
		t.Fatal("an absent require_tool_use reads false")
	}
}

func TestAgentSpecReasoningEffort(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("builder.yaml", "name: builder\ndescription: d\nreasoning_effort: low\n")
	write("writer.yaml", "name: writer\ndescription: d\nreasoning_effort: none\nsystem_prompt: body\n")
	write("plain.yaml", "name: plain\ndescription: d\nsystem_prompt: body\n")
	write("turbo.yaml", "name: turbo\ndescription: d\nreasoning_effort: turbo\nsystem_prompt: body\n")
	snap, errs := New().LoadAll(Dirs{Agents: dir})
	if len(errs) != 1 || !strings.Contains(errs[0].Err.Error(), "reasoning_effort") || !strings.Contains(errs[0].Err.Error(), "turbo") {
		t.Fatalf("the unknown effort fails its agent naming the field: %+v", errs)
	}
	if snap.Agents["builder"].ReasoningEffort != EffortLow || snap.Agents["writer"].ReasoningEffort != EffortNone || snap.Agents["plain"].ReasoningEffort != "" {
		t.Fatalf("efforts: builder %q writer %q plain %q", snap.Agents["builder"].ReasoningEffort, snap.Agents["writer"].ReasoningEffort, snap.Agents["plain"].ReasoningEffort)
	}
	if _, ok := snap.Agents["turbo"]; ok {
		t.Fatal("an invalid agent must not load")
	}
}

func TestAgentSpecWorkspaceAndWorkflowFields(t *testing.T) {
	home := t.TempDir()
	ag := filepath.Join(home, "agents")
	if err := os.MkdirAll(ag, 0o755); err != nil {
		t.Fatal(err)
	}
	extDir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(ag, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("coder.yaml", "name: coder\ndisplay_name: Coder\nfolder: "+extDir+"\nmax_steps: 48\nmax_parallel: 3\nallowed_subagents: [reviewer]\nmemory_recall: true\nmemory_recall_limit: 12\nskills: false\nmcps: [github]\ncompaction: clear\nsystem_prompt: Write clean Go.\n")
	write("researcher.yaml", "name: researcher\nward: markets\nprompt_kind: research\nsystem_prompt: Research.\n")
	write("both.yaml", "name: both\nward: markets\nfolder: "+extDir+"\nsystem_prompt: Bad.\n")
	write("inside_home.yaml", "name: inside\nfolder: "+filepath.Join(home, "data")+"\nsystem_prompt: Bad.\n")
	write("bad_compact.yaml", "name: badc\ncompaction: magic\nsystem_prompt: Bad.\n")

	snap, errs := New().LoadAll(Dirs{Agents: ag})
	if len(errs) != 3 {
		t.Fatalf("want 3 load errors (both, inside_home, bad_compact), got %d: %+v", len(errs), errs)
	}
	coder := snap.Agents["coder"]
	wantExt, _ := resolveExistingAncestors(extDir)
	if coder.Folder != wantExt || coder.MaxSteps != 48 || coder.MaxParallel != 3 || coder.EffectiveMemoryRecallLimit() != 12 || !coder.WantMemoryRecall() || coder.WantSkills() || coder.Compaction != "clear" {
		t.Fatalf("coder spec mismatch: %+v", coder)
	}
	res := snap.Agents["researcher"]
	if res.Ward != "markets" || res.PromptKind != "research" || !res.WantMemoryRecall() || !res.WantSkills() || res.EffectiveMemoryRecallLimit() != 8 {
		t.Fatalf("researcher spec mismatch: %+v", res)
	}

	// Symlink outside home pointing inside home must be rejected (Rule 1),
	// and path-traversal prompt_kind must be rejected.
	linkDir := filepath.Join(t.TempDir(), "escape-link")
	if err := os.Symlink(filepath.Join(home, "data"), linkDir); err != nil {
		t.Fatal(err)
	}
	write("symlink_escape.yaml", "name: escape\nfolder: "+linkDir+"\nsystem_prompt: Bad.\n")
	write("bad_kind.yaml", "name: badkind\nprompt_kind: ../secrets\nsystem_prompt: Bad.\n")
	snap2, errs2 := New().LoadAll(Dirs{Agents: ag})
	if _, ok := snap2.Agents["escape"]; ok {
		t.Fatal("symlink pointing into Karta home must be rejected")
	}
	if _, ok := snap2.Agents["badkind"]; ok {
		t.Fatal("path-traversal prompt_kind must be rejected")
	}
	if len(errs2) != 5 {
		t.Fatalf("want 5 load errors total, got %d: %+v", len(errs2), errs2)
	}
}
