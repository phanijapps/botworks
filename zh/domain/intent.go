package domain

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

const (
	// ApproachSimple runs the root alone with its provisions.
	ApproachSimple ExecutionApproach = "simple"
	// ApproachGraph runs multi-agent / pipeline work.
	ApproachGraph ExecutionApproach = "graph"
)

const (
	// ComplexityS is the smallest complexity a recorded analysis may carry.
	ComplexityS IntentComplexity = "S"
	// ComplexityM is a medium one.
	ComplexityM IntentComplexity = "M"
	// ComplexityL is a large one.
	ComplexityL IntentComplexity = "L"
	// ComplexityXL is the largest. They set no budget since 38b (the
	// analyst left); replay reads them.
	ComplexityXL IntentComplexity = "XL"
)
