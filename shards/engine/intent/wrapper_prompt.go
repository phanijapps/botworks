package intent

import (
	"context"
	"fmt"
	"strings"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/sysprompt"
	"zbot/zh/domain"
)

// composePrompt assembles persona + ## Context + ## Task Analysis +
// ## Skills (goal runs only; slices that render empty are omitted).
func (w *Wrapper) composePrompt(ctx context.Context, goal, persona string, a domain.IntentAnalysis, budget int) string {
	var b strings.Builder
	b.WriteString(persona)
	if w.RecallFn != nil {
		mem, kg := w.RecallFn(ctx, goal)
		if s := sysprompt.Context(mem, kg); s != "" {
			b.WriteString("\n\n" + s)
		}
	}
	if a.PrimaryIntent != "" {
		taskAnalysis := sysprompt.TaskAnalysis
		if w.ProgressiveSkills {
			taskAnalysis = sysprompt.TaskAnalysisProgressive
		}
		if s := taskAnalysis(a); s != "" {
			b.WriteString("\n\n" + s)
		}
		// The ward recommendation is ACTIONABLE: instruct the root to
		// call the ward tool as its first structural step. The analysis
		// stays advisory — the MODEL calls the tool; the middleware
		// never enters a ward itself. With no ward index bound (a
		// product without wards) the ward tools are not offered, so the
		// step is omitted — commanding an unoffered tool only earns the
		// model a not-offered refusal (reviewer P2-11).
		if w.Wards != nil {
			switch a.WardRecommendation.Action {
			case domain.WardUseExisting:
				fmt.Fprintf(&b, "\nWard step: call ward_use(name=%q) to host this run in the recommended ward.\n", a.WardRecommendation.WardName)
			case domain.WardCreateNew:
				arch := a.WardRecommendation.Archetype
				if arch == "" {
					arch = "generic"
				}
				fmt.Fprintf(&b, "\nWard step: call ward_create(name=%q, archetype=%q) to host this run in a new ward.\n", a.WardRecommendation.WardName, arch)
			}
		}
		var skillsSection string
		if w.ProgressiveSkills {
			skillsSection = sysprompt.SkillsProgressive(w.provisionedSkills(a.RecommendedSkills))
		} else {
			skillsSection = sysprompt.Skills(w.skillBodies(a.RecommendedSkills))
		}
		if skillsSection != "" {
			b.WriteString("\n\n" + skillsSection)
		}
	}
	_ = budget
	return b.String()
}

// skillBodies loads the validated recommended skills' bodies from the
// registry (runtime provisioning; no load_skill tool).
// provisionedSkills filters the analysis's skill names to the provisioned
// ones (an unknown recommendation is dropped, like the bodies path does).
func (w *Wrapper) provisionedSkills(names []string) []string {
	snap := w.snapshot()
	out := []string{} // non-nil: "the analysis ran" (an empty list offers every provisioned skill)
	for _, n := range names {
		if _, ok := snap.Skills[n]; ok {
			out = append(out, n)
		}
	}
	return out
}

func (w *Wrapper) skillBodies(names []string) map[string]string {
	if len(names) == 0 {
		return nil
	}
	snap := w.snapshot()
	bodies := map[string]string{}
	for _, n := range names {
		if s, ok := snap.Skills[n]; ok {
			bodies[n] = s.Body
		}
	}
	return bodies
}

func (w *Wrapper) snapshot() registry.Snapshot {
	if w.Snapshot == nil {
		return registry.Snapshot{}
	}
	return w.Snapshot()
}

func (w *Wrapper) knownSkills() func(string) bool {
	return func(n string) bool { _, ok := w.snapshot().Skills[n]; return ok }
}

// knownAgents: root is always valid; system agents (the analyst) are
// never a recommendation.
func (w *Wrapper) knownAgents() func(string) bool {
	return func(n string) bool {
		if n == "root" {
			return true
		}
		if registry.IsSystemAgent(n) {
			return false
		}
		_, ok := w.snapshot().Agents[n]
		return ok
	}
}

func (w *Wrapper) knownWards() func(string) bool {
	if w.Wards == nil {
		return nil
	}
	names := w.Wards()
	set := make(map[string]bool, len(names))
	for _, ward := range names {
		set[ward.Name] = true
	}
	return func(n string) bool { return set[n] }
}

// knownMCP validates recommended MCP tool names: the semantic seam
// when wired, else every recommendation drops (MCP tools are not
// offered at runtime until slice 3).
func (w *Wrapper) knownMCP() func(string) bool {
	if w.Cfg.KnownMCPs != nil {
		return w.Cfg.KnownMCPs
	}
	return func(string) bool { return false }
}
