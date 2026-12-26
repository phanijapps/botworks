package domain

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Sanitize clamps the contract to values the runtime can act on:
// budgets/approach fall back when invalid; recommended names are
// filtered through the known predicates (a name the predicate does not
// know is DROPPED, not guessed); use_existing must match a known ward
// exactly or degrades to create_new; ward names must be valid shapes;
// the advisory texts are clamped to the contract's declared bounds.
// It returns the dropped names so the caller can warn.
func (a IntentAnalysis) Sanitize(knownSkill, knownAgent, knownMCP, knownWard func(string) bool) (IntentAnalysis, []string) {
	dropped := []string{}
	keepNames := func(in []string, known func(string) bool) []string {
		out := make([]string, 0, len(in))
		for _, n := range in {
			if known != nil && known(n) {
				out = append(out, n)
			} else {
				dropped = append(dropped, n)
			}
		}
		return out
	}
	a.RecommendedSkills = keepNames(a.RecommendedSkills, knownSkill)
	a.RecommendedAgents = keepNames(a.RecommendedAgents, knownAgent)
	a.RecommendedMCPs = keepNames(a.RecommendedMCPs, knownMCP)
	proposals := make([]IntentModelProposal, 0, len(a.ModelProposals))
	for _, proposal := range a.ModelProposals {
		if proposal.Agent == "root" || (knownAgent != nil && knownAgent(proposal.Agent)) {
			proposals = append(proposals, proposal)
		} else {
			dropped = append(dropped, "model_agent:"+proposal.Agent)
		}
	}
	a.ModelProposals = proposals
	for i := range a.PlanSteps {
		agent := a.PlanSteps[i].Agent
		if agent != "" && agent != "root" && (knownAgent == nil || !knownAgent(agent)) {
			dropped = append(dropped, "plan_agent:"+agent)
			a.PlanSteps[i].Agent = ""
		}
	}
	switch a.WardRecommendation.Action {
	case WardUseExisting:
		if knownWard == nil || !knownWard(a.WardRecommendation.WardName) {
			// Never invent a near-duplicate: degrade to create_new and
			// REPORT the rejected recommendation.
			a.WardRecommendation.Action = WardCreateNew
			dropped = append(dropped, "ward(use_existing not in index):"+a.WardRecommendation.WardName)
		}
	case WardCreateNew:
		// valid below
	default:
		a.WardRecommendation.Action = WardCreateNew
	}
	if !ValidWardName(a.WardRecommendation.WardName) {
		if a.WardRecommendation.WardName != "" {
			dropped = append(dropped, "ward:"+a.WardRecommendation.WardName)
		}
		a.WardRecommendation = WardRecommendation{Action: WardCreateNew, Reason: a.WardRecommendation.Reason}
	}
	if a.ExecutionStrategy.Approach != ApproachSimple && a.ExecutionStrategy.Approach != ApproachGraph {
		a.ExecutionStrategy.Approach = ApproachSimple
	}
	if _, err := a.Complexity.StepBudget(); err != nil {
		if a.Complexity != "" {
			dropped = append(dropped, "complexity:"+string(a.Complexity))
		}
		a.Complexity = ComplexityM
	}
	a.HiddenIntents = clampList(a.HiddenIntents, MaxHiddenIntents, MaxHiddenIntentLen)
	a.SolutionPath = clampLen(a.SolutionPath, MaxSolutionPathLen)
	a.ExecutionStrategy.Explanation = clampLen(a.ExecutionStrategy.Explanation, MaxExplanationLen)
	a.WardRecommendation.Reason = clampLen(a.WardRecommendation.Reason, MaxWardReasonLen)
	a.WardRecommendation.Archetype = clampLen(a.WardRecommendation.Archetype, MaxWardArchetypeLen)
	return a, dropped
}

// ValidateIntentModelProposals rejects ambiguous or unbounded assignments.
func ValidateIntentModelProposals(proposals []IntentModelProposal, steps []IntentPlanStep) error {
	if len(proposals) > 64 {
		return fmt.Errorf("too many model proposals")
	}
	ids := make(map[string]bool, len(steps))
	for _, step := range steps {
		ids[step.ID] = true
	}
	seen := make(map[string]bool, len(proposals))
	for _, p := range proposals {
		if strings.TrimSpace(p.Agent) == "" || len(p.Agent) > 128 || len(p.StepID) > 128 || strings.TrimSpace(p.Model) == "" || len(p.Model) > 384 || strings.TrimSpace(p.Reason) == "" || len(p.Reason) > 512 {
			return fmt.Errorf("invalid model proposal")
		}
		if p.StepID != "" && !ids[p.StepID] {
			return fmt.Errorf("unknown step %q", p.StepID)
		}
		key := p.Agent + "\x00" + p.StepID
		if seen[key] {
			return fmt.Errorf("duplicate model assignment")
		}
		seen[key] = true
	}
	return nil
}

// ValidateIntentPlan rejects oversized, ambiguous or cyclic plans before they
// can gate execution. An absent plan preserves legacy and bypassed analysis.
func ValidateIntentPlan(steps []IntentPlanStep) error {
	if len(steps) > 64 {
		return fmt.Errorf("too many steps")
	}
	ids := make(map[string]int, len(steps))
	for i, step := range steps {
		if !planIDPattern.MatchString(step.ID) || strings.TrimSpace(step.Task) == "" || len(step.Task) > 4096 || len(step.Agent) > 128 {
			return fmt.Errorf("invalid step %d", i)
		}
		if _, exists := ids[step.ID]; exists {
			return fmt.Errorf("duplicate step %q", step.ID)
		}
		if len(step.DependsOn) > 64 || len(step.AcceptanceCriteria) > 16 {
			return fmt.Errorf("step %q exceeds bounds", step.ID)
		}
		for _, criterion := range step.AcceptanceCriteria {
			if strings.TrimSpace(criterion) == "" || len(criterion) > 1024 {
				return fmt.Errorf("invalid criterion in %q", step.ID)
			}
		}
		ids[step.ID] = i
	}
	color := make([]uint8, len(steps))
	var visit func(int) error
	visit = func(i int) error {
		if color[i] == 1 {
			return fmt.Errorf("cycle at %q", steps[i].ID)
		}
		if color[i] == 2 {
			return nil
		}
		color[i] = 1
		seen := make(map[string]bool, len(steps[i].DependsOn))
		for _, dep := range steps[i].DependsOn {
			j, ok := ids[dep]
			if !ok || seen[dep] {
				return fmt.Errorf("unknown or duplicate dependency %q", dep)
			}
			seen[dep] = true
			if err := visit(j); err != nil {
				return err
			}
		}
		color[i] = 2
		return nil
	}
	for i := range steps {
		if err := visit(i); err != nil {
			return err
		}
	}
	return nil
}

// clampList bounds a string list's length and each entry's length.
func clampList(in []string, maxItems, maxLen int) []string {
	if len(in) > maxItems {
		in = in[:maxItems]
	}
	for i, s := range in {
		in[i] = clampLen(s, maxLen)
	}
	return in
}

// clampLen bounds a string's byte length, cutting on a rune boundary so
// a multi-byte character is never split into an invalid sequence.
func clampLen(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	for maxLen > 0 && !utf8.RuneStart(s[maxLen]) {
		maxLen--
	}
	return s[:maxLen]
}
