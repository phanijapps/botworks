package config_test

// The registry round-trip lives in the EXTERNAL test package on purpose:
// package config's internal tests stay free of sibling-package imports
// (the dependency graph's config-only-domain reading); this integration
// seam uses only the exported surface (NewPaths/Bootstrap/registry).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/registry"
)

var (
	wantSeededSkills = []string{"book-reader", "clean-code", "eagle-eye", "explain-like-socrates", "humanizer"}
	wantSeededAgents = []string{
		"adversarial-reviewer", "builder-agent", "planner-agent",
		"research-agent", "reviewer-agent", "writing-agent",
	}
)

// Every seeded SKILL.md must pass the registry's STRICT loader (the
// same parse it gets at load time — exercised here over what Bootstrap
// actually wrote) and carry a bounded description (the mutation API
// would reject longer ones on any future edit).
func TestSeededSkillsPassStrictLoader(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := config.Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	for _, name := range wantSeededSkills {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(paths.SkillsDir, name, "SKILL.md"))
			if err != nil {
				t.Fatalf("read seeded skill: %v", err)
			}
			skillName, desc, _, err := registry.ParseSkillMD(string(raw))
			if err != nil {
				t.Fatalf("strict parse: %v", err)
			}
			if skillName != name {
				t.Fatalf("frontmatter name %q != directory %q", skillName, name)
			}
			if len(desc) > 512 {
				t.Fatalf("description %d chars exceeds the 512 bound the mutation API enforces", len(desc))
			}
		})
	}
}

// Every embedded agent seed must decode via the agent frontmatter
// loader with the intended portable shape: no model pin, no tools
// key (all tools), max_depth 0, a description (delegatability).
func TestSeedAgentsDecode(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := config.Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	reg := registry.New()
	snap, errs := reg.LoadAll(registry.Dirs{Agents: paths.AgentsDir, Skills: paths.SkillsDir})
	if len(errs) > 0 {
		t.Fatalf("load errors over a fresh home: %+v", errs)
	}
	// The example roster — and no system agent since the analyst's seed
	// left (38d).
	if len(snap.Agents) != len(wantSeededAgents) {
		t.Fatalf("agent count: %d want %d (%+v)", len(snap.Agents), len(wantSeededAgents), snap.Agents)
	}
	if len(snap.Skills) != len(wantSeededSkills) {
		t.Fatalf("skill count: %d want %d", len(snap.Skills), len(wantSeededSkills))
	}
	for _, name := range wantSeededAgents {
		spec, ok := snap.Agents[name]
		if !ok {
			t.Fatalf("agent %q missing from snapshot", name)
		}
		if spec.Model != "" {
			t.Fatalf("agent %q pins a model (%q); seeds use the caller's model", name, spec.Model)
		}
		if spec.Description == "" {
			t.Fatalf("agent %q lacks a description (not delegatable)", name)
		}
		if spec.SystemPrompt == "" {
			t.Fatalf("agent %q lacks a system prompt", name)
		}
		// Seeds omit the tools key entirely (all tools) — assert on the
		// raw YAML file so a future `tools:` line cannot slip in unnoticed.
		raw, err := os.ReadFile(filepath.Join(paths.AgentsDir, name+".example.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "\ntools:") {
			t.Fatalf("agent %q declares a tools key; seeds grant all tools by omission", name)
		}
	}
	for _, name := range wantSeededSkills {
		spec, ok := snap.Skills[name]
		if !ok {
			t.Fatalf("skill %q missing from snapshot", name)
		}
		if spec.Origin != "local" {
			t.Fatalf("skill %q origin %q; seeds are local", name, spec.Origin)
		}
	}
}

// The registry loads the seeded skills from the NEW top-level root
// (relocate-skills-hooks) — external package keeps config sibling-free.
func TestRegistryLoadsTopLevelSkillsRoot(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := config.Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	reg := registry.New()
	snap, errs := reg.LoadAll(registry.Dirs{Agents: paths.AgentsDir, Skills: paths.SkillsDir, Hooks: paths.HooksDir})
	if len(errs) > 0 {
		t.Fatalf("load errors: %+v", errs)
	}
	if len(snap.Skills) != 5 {
		t.Fatalf("seeded skills at the new root: %d", len(snap.Skills))
	}
}
