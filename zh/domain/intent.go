package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// IntentAnalysis is the typed contract one pre-execution intent call
// produces for a ROOT goal run. It classifies the task, bounds the run
// (complexity → step budget), recommends registry resources, picks the
// execution approach, and recommends a ward (advisory until slice 3).
// The analysis never runs tools and never browses; the runtime supplies
// the schema and validates every recommended name against the index.
type IntentAnalysis struct {
	PrimaryIntent      string                `json:"primary_intent"`
	HiddenIntents      []string              `json:"hidden_intents"`
	SolutionPath       string                `json:"solution_path"`
	Complexity         IntentComplexity      `json:"complexity"`
	RecommendedSkills  []string              `json:"recommended_skills"`
	RecommendedAgents  []string              `json:"recommended_agents"`
	RecommendedMCPs    []string              `json:"recommended_mcp_tools"`
	WardRecommendation WardRecommendation    `json:"ward_recommendation"`
	ExecutionStrategy  IntentExecutionPlan   `json:"execution_strategy"`
	PlanSteps          []IntentPlanStep      `json:"plan_steps,omitempty"`
	ModelProposals     []IntentModelProposal `json:"model_proposals,omitempty"`
}

// IntentExecutionPlan is the strategy part of the contract.
type IntentExecutionPlan struct {
	Approach    ExecutionApproach `json:"approach"`
	Explanation string            `json:"explanation"`
}

// IntentPlanStep is the analyst's advisory plan input. The host assigns
// lifecycle state and execution IDs; the model cannot claim completion.
type IntentPlanStep struct {
	ID                 string   `json:"id"`
	Task               string   `json:"task"`
	DependsOn          []string `json:"depends_on"`
	AcceptanceCriteria []string `json:"acceptance_criteria"`
	Agent              string   `json:"agent,omitempty"`
}

// IntentTestResult is one operator probe's outcome (Settings → Advanced →
// Intent Analysis → Test analysis): the real packet and decision with
// its cost — no session, no execution row, no timeline events.
type IntentTestResult struct {
	Status        IntentAnalysisStatus // analyzed | failed
	Reason        string
	Model         string
	ContextWindow int
	WindowSource  IntentWindowSource
	Attempts      int
	TokensIn      int64
	TokensOut     int64
	DurationMS    int64
	Trimmed       bool
	// PacketTokens estimates the composed prompt (rubric + request).
	PacketTokens int
	Analysis     *IntentAnalysisPayload
}

// ParseIntentAnalysis strictly decodes ONE flat JSON contract: no
// envelope, no unknown fields, no trailing values, and the required
// semantic fields present (primary_intent, complexity, approach, ward
// action, ward name). A response that is empty, partial, null, or
// followed by more JSON is a typed error — the caller retries or
// degrades; a malformed response must never influence execution as if
// it were a valid analysis.
func ParseIntentAnalysis(raw string) (IntentAnalysis, error) {
	var a IntentAnalysis
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return IntentAnalysis{}, fmt.Errorf("intent: parse contract: %w", err)
	}
	if dec.More() {
		return IntentAnalysis{}, fmt.Errorf("intent: parse contract: trailing data after the JSON object")
	}
	if err := a.requiredFields(); err != nil {
		return IntentAnalysis{}, err
	}
	if err := ValidateIntentPlan(a.PlanSteps); err != nil {
		return IntentAnalysis{}, fmt.Errorf("intent: invalid plan: %w", err)
	}
	if err := ValidateIntentModelProposals(a.ModelProposals, a.PlanSteps); err != nil {
		return IntentAnalysis{}, fmt.Errorf("intent: invalid model proposals: %w", err)
	}
	return a, nil
}

// StepBudget returns the engine step budget for the complexity
// (S=4, M=8, L=16, XL=24). An unknown complexity is an error — the
// caller degrades to the engine default.
func (c IntentComplexity) StepBudget() (int, error) {
	switch c {
	case ComplexityS:
		return 4, nil
	case ComplexityM:
		return 8, nil
	case ComplexityL:
		return 16, nil
	case ComplexityXL:
		return 24, nil
	}
	return 0, fmt.Errorf("intent: unknown complexity %q", string(c))
}

// requiredFields validates the contract's mandatory semantics.
func (a IntentAnalysis) requiredFields() error {
	if strings.TrimSpace(a.PrimaryIntent) == "" {
		return fmt.Errorf("intent: contract missing primary_intent")
	}
	if _, err := a.Complexity.StepBudget(); err != nil {
		return fmt.Errorf("intent: contract missing/invalid complexity")
	}
	if a.ExecutionStrategy.Approach != ApproachSimple && a.ExecutionStrategy.Approach != ApproachGraph {
		return fmt.Errorf("intent: contract missing/invalid execution_strategy.approach")
	}
	if a.WardRecommendation.Action != WardUseExisting && a.WardRecommendation.Action != WardCreateNew {
		return fmt.Errorf("intent: contract missing/invalid ward_recommendation.action")
	}
	if strings.TrimSpace(a.WardRecommendation.WardName) == "" {
		return fmt.Errorf("intent: contract missing ward_recommendation.ward_name")
	}
	return nil
}

const (
	// ApproachSimple runs the root alone with its provisions.
	ApproachSimple ExecutionApproach = "simple"
	// ApproachGraph runs multi-agent / pipeline work.
	ApproachGraph ExecutionApproach = "graph"
)

const (
	// ComplexityS is a small task (4-step budget).
	ComplexityS IntentComplexity = "S"
	// ComplexityM is a medium task (8-step budget).
	ComplexityM IntentComplexity = "M"
	// ComplexityL is a large task (16-step budget).
	ComplexityL IntentComplexity = "L"
	// ComplexityXL is an extra-large task (24-step budget).
	ComplexityXL IntentComplexity = "XL"
)

// Contract bounds (the wire payload's declared limits): lists and
// strings the analyst may produce at most this much of. Enforced by
// clamping in Sanitize — an over-long advisory text is trimmed, never a
// reason to fail a decision.
const (
	MaxHiddenIntents    = 12
	MaxHiddenIntentLen  = 512
	MaxSolutionPathLen  = 2048
	MaxExplanationLen   = 2048
	MaxWardReasonLen    = 1024
	MaxWardArchetypeLen = 64
)

var planIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// Where the analysis model's context window came from — the one
// resolution chain, in order (the engine owns it; the kernel names it).
const (
	// WindowFile — the operator's model_limits.yaml entry.
	WindowFile IntentWindowSource = "file"
	// WindowOllama — discovered from the provider (Ollama /api/show).
	WindowOllama IntentWindowSource = "ollama"
	// WindowCatalog — declared by the model-metadata vendor the provider
	// is bound to.
	WindowCatalog IntentWindowSource = "catalog"
	// WindowTable — the residual built-in limits table (local families).
	WindowTable IntentWindowSource = "table"
	// WindowCatalogMin — the model-metadata catalog's cross-vendor
	// minimum, the smallest context any vendor publishes for the id.
	WindowCatalogMin IntentWindowSource = "catalog-min"
	// WindowFallback — nobody declares a window: the 128K default.
	WindowFallback IntentWindowSource = "fallback"
)
