package eino

import (
	"sync/atomic"
	"zbot/shard/engine/retrieval"

	"zbot/shard/engine/providers"
	"zbot/zh/domain"
)

// runInput is one run's wiring: session identity, resolved model +
// credential, delegation posture, and ward hosting. Declarative state
// — extracted from adapter.go (LOC budget).

type runInput struct {
	sessionID, execID, goal      string
	providerName, modelID, token string
	modelSource, modelReason     string
	assignments                  []domain.IntentModelProposal
	routingRoot                  string
	routingRootFingerprint       string
	localOnly                    bool
	rootLocal                    bool
	rootTier                     string
	assignedTier                 string
	restrictedAfterFallback      bool
	fallbackOrigin               string
	selection                    *modelSelection
	attemptID                    *string
	attemptStartSeq              *int64  // persisted goal boundary shared by run copies
	sourceAttemptID              *string // root attempt inherited by child sources
	sourceRootID                 string
	historyPolicy                *historyPolicy
	historyActors                []historyActor // delegated ancestors, in order
	prov                         providers.Provider
	maxSteps                     int // per-run bound (clamped to MaxSteps; 0 = default)

	// Delegation wiring: agent-shaped runs and children.
	systemPrompt string      // resolved system prompt (agent body or default)
	toolAllow    []string    // agent allowlist (nil = all tools)
	agentName    string      // "" for root default wiring
	depth        int         // 0 = root
	grant        int         // may delegate while depth < grant (agent max_depth; root = cap)
	isChild      bool        // children surface steps as delegation events
	ids          *messageIDs // model message → store row ID for compaction citations
	// requireToolUse (the agent's declaration): a first answer without
	// tool calls is nudged once before it is accepted.
	requireToolUse  bool
	maxOutputTokens int
	toolEvidence    *atomic.Bool // non-nil for a delegate with required tool work
	capabilities    *requiredCapabilities
	modelInvoked    *atomic.Bool     // non-nil for a delegated run
	finishReason    *string          // final observed provider finish reason
	wardWrites      *delegatedWrites // writes attributable to this execution only
	// reasoningEffort (the agent's declaration, D5) rides every model call
	// of this run on the ADK path ("" = the provider's default).
	reasoningEffort string
	// skills narrows the skill tool to the analysis's recommendations
	// (nil/empty = every provisioned skill) — ADK path, progressive skills.
	skills []string

	// Ward hosting (slice 3): the session's sticky host; nil = wards
	// off. Root runs get the ward tools; children get the file tools +
	// the Active Ward packet on their prompt (read + declared roles).
	wardHost                  domain.WardHost
	wardTools                 domain.WardTools // the host's plane, captured ONCE per inventory build (see liveInventory)
	wardToolsCaptured         bool             // true once wardTools holds this build's plane
	plan                      *goalPlanController
	progress                  *goalProgressController
	reviewOriginalIntentOwner bool
	admission                 *goalAdmission
	chargeReview              func() bool
	budget                    domain.GoalExecutionBudget
	retrieval                 *retrieval.Retrieval
	parallel                  *parallelScope
	partial                   *partialOutcome
}

// agent names the acting agent on rows and events: "root" for the root
// run (a named root run uses its agent's name), the sub-agent's name
// for children. Provider/model is provenance, not an agent.
func (in runInput) agent() string {
	if in.agentName != "" {
		return in.agentName
	}
	return domain.AgentRoot
}
