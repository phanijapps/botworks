// The timeline: the harness's record of what happened, one append-only
// event per step, published on domain.EventBus. The envelope and the
// payloads come from the donor's domain/event.go by reference: each
// payload field entered when an emitter in the new tree first named it
// (AlayaToolInvoked with the memory shard, the engine's kinds with the
// engine shard, 05). The envelope is the harness's spine — store
// persists it, every client reads it — so it carries the whole
// vocabulary, not a per-shard subset.

package domain

import (
	"time"
)

// TimelineEventKind enumerates the kinds of events in the Timeline Tree.
// Every agent step, delegation, tool call, hook decision, and compaction
// pass emits one; the set here and the contract's event schema must stay
// aligned (contracts/openapi.yaml).
type TimelineEventKind string

// The Timeline event-kind vocabulary — every kind the harness emits.
const (
	EventAgentStep           TimelineEventKind = "agent_step"
	EventSurfacePublished    TimelineEventKind = "surface_published"
	EventArtifactPublished   TimelineEventKind = "artifact_published"
	EventAlayaToolInvoked    TimelineEventKind = "alaya_tool_invoked"
	EventMemoryRecallContext TimelineEventKind = "memory_recall_context"
	EventAnalysisCompleted   TimelineEventKind = "analysis_completed" // the intent analysis landed; the store names it (entered with 05)
	EventSession             TimelineEventKind = "session"
	EventDelegation          TimelineEventKind = "delegation"
	EventDelegationQueued    TimelineEventKind = "delegation_queued"
	EventDelegationDequeued  TimelineEventKind = "delegation_dequeued"
	EventDelegationStarted   TimelineEventKind = "delegation_started"
	EventDelegationCompleted TimelineEventKind = "delegation_completed"
	EventToolCall            TimelineEventKind = "tool_call"
	EventManagedJob          TimelineEventKind = "managed_job"
	EventHookDecision        TimelineEventKind = "hook_decision"
	EventCompactionTriggered TimelineEventKind = "compaction_triggered"
	EventExecutionTelemetry  TimelineEventKind = "execution_telemetry"
	EventGoalProgress        TimelineEventKind = "goal_progress"
	EventPlanCreated         TimelineEventKind = "plan_created"
	EventPlanUpdated         TimelineEventKind = "plan_updated"
	EventPlanStepStarted     TimelineEventKind = "plan_step_started"
	EventPlanStepCompleted   TimelineEventKind = "plan_step_completed"
	EventPlanStepFailed      TimelineEventKind = "plan_step_failed"
	EventPlanStepCancelled   TimelineEventKind = "plan_step_cancelled"
	EventAnalysisStarted     TimelineEventKind = "analysis_started"
	EventAnalysisBypassed    TimelineEventKind = "analysis_bypassed"
	EventAnalysisFailed      TimelineEventKind = "analysis_failed"
	EventWardEntered         TimelineEventKind = "ward_entered"
	EventWardCreated         TimelineEventKind = "ward_created"
	EventPostCreated         TimelineEventKind = "post_created"
	EventFollowGranted       TimelineEventKind = "follow_granted"
	EventPostReposted        TimelineEventKind = "post_reposted"
	EventPostPinned          TimelineEventKind = "post_pinned"
	EventPostClosed          TimelineEventKind = "post_closed"
	EventChatDelta           TimelineEventKind = "chat_delta"
)

// TimelineEvent is a single observable node in the Timeline Tree. Events
// stream to all clients over SSE and persist for recall.
type TimelineEvent struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	// ParentID nests events (a delegation's children reference it); empty at root.
	ParentID string `json:"parent_id,omitempty"`
	// Agent names the ACTING agent: "root", a named root agent, the
	// delegated sub-agent's name, or "intent-analyst". Every frame and
	// durable row carries it.
	Agent string `json:"agent,omitempty"`
	// ExecutionID is the execution the event belongs to (root, analyst,
	// or the delegated child's) — attribution for grouping and cost.
	ExecutionID string            `json:"execution_id,omitempty"`
	Kind        TimelineEventKind `json:"kind"`
	Timestamp   time.Time         `json:"timestamp"`
	// Text is the human-readable description of the step.
	Text             string               `json:"text,omitempty"`
	Artifact         *ArtifactReceipt     `json:"artifact,omitempty"`
	SurfaceMessageID string               `json:"surface_message_id,omitempty"`
	AgentAnswer      *AgentAnswerPreview  `json:"agent_answer,omitempty"`
	ManagedJob       *ManagedJob          `json:"managed_job,omitempty"`
	MemoryRecall     *MemoryRecallContext `json:"memory_recall_context,omitempty"`

	// Kind-specific payloads; exactly the one matching Kind is set.
	//
	// The envelope carries every payload the harness's kinds need — the
	// engine's (hook, compaction, telemetry, goal plan/progress, evidence
	// review, steering, intent analysis) entered with the engine shard
	// (05): a contract grows by reference, one emitter at a time.
	// SessionState carries metadata for the post_*/follow_granted kinds:
	// post ID, feed, actor and cited post — never a private feed's body.
	// AlayaToolInvoked carries one alaya tool invocation's observability
	// record (tool, outcome, affected ids, host provenance).
	AlayaToolInvoked *AlayaToolInvokedPayload `json:"alaya_tool_invoked,omitempty"`
	// IntentAnalysis carries the pre-execution analysis outcome. The
	// STORE names it (it persists the analysis with the research intent),
	// so it enters the envelope with 05 — not before.
	IntentAnalysis     *IntentAnalysisPayload `json:"intent_analysis,omitempty"`
	Hook               *HookDecision          `json:"hook,omitempty"`
	Compaction         *CompactionStats       `json:"compaction,omitempty"`
	ExecutionTelemetry *ExecutionTelemetry    `json:"execution_telemetry,omitempty"`
	GoalPlan           *GoalPlanEvent         `json:"goal_plan,omitempty"`
	GoalProgress       *GoalProgress          `json:"goal_progress,omitempty"`
	EvidenceReview     *EvidenceReview        `json:"evidence_review,omitempty"`
	Steering           *SteeringEvent         `json:"steering,omitempty"`
	SessionState       *SessionStatePayload   `json:"session_state,omitempty"`
	ToolCall           *ToolCallPayload       `json:"tool_call,omitempty"`
	Delegation         *DelegationPayload     `json:"delegation,omitempty"`
	Ward               *WardEventPayload      `json:"ward,omitempty"`
	// IntentAnalysis carries the pre-execution analysis outcome
	// (exactly one of analyzed/bypassed/failed).
}

// AgentAnswerPreview is a volatile root answer prefix. Only the completed
// assistant row belongs in the transcript.
type AgentAnswerPreview struct {
	GoalMessageID string `json:"goal_message_id"`
	Content       string `json:"content"`
}

// MemoryRecallContext identifies the root turn and counts its supplied Alaya records.
type MemoryRecallContext struct {
	GoalMessageID  string `json:"goal_message_id"`
	Status         string `json:"status"`
	MemoryCount    int    `json:"memory_count"`
	KnowledgeCount int    `json:"knowledge_count"`
}

// AlayaToolInvokedPayload details one alaya tool call. Publication is
// best-effort; a failed publication never fails the tool call.
type AlayaToolInvokedPayload struct {
	Tool        string            `json:"tool"`
	Outcome     string            `json:"outcome"` // "success" | "error"
	ErrorCode   string            `json:"error_code,omitempty"`
	AffectedIDs []string          `json:"affected_ids"`
	Provenance  *MemoryProvenance `json:"provenance,omitempty"`
}

// ExecutionApproach gates the run shape: simple = root alone with
// provisions; graph = multi-agent / pipeline / spec-plan-artifact work.
type ExecutionApproach string

// IntentAnalysisPayload details one pre-execution intent analysis. A
// failed analysis is NON-FATAL: the run proceeds without one and
// Reason says why. The cost fields (Model, TokensIn/Out, DurationMS,
// Attempts, Trimmed) are filled on the terminal kinds of an analyzed
// run; the window fields on every analyzed event.
type IntentAnalysisPayload struct {
	Status        IntentAnalysisStatus `json:"status"`
	Reason        string               `json:"reason,omitempty"`
	PrimaryIntent string               `json:"primary_intent,omitempty"`
	Complexity    IntentComplexity     `json:"complexity,omitempty"`
	StepBudget    int                  `json:"step_budget,omitempty"`
	Approach      ExecutionApproach    `json:"approach,omitempty"`
	WardAction    WardAction           `json:"ward_action,omitempty"`
	WardName      string               `json:"ward_name,omitempty"`
	// RecommendedSkills/Agents carry the SANITIZED (listed, 34)
	// rosters — the session-state surface renders them (the analysis
	// card's skill chips and the context panel's roster).
	RecommendedSkills []string              `json:"recommended_skills,omitempty"`
	RecommendedAgents []string              `json:"recommended_agents,omitempty"`
	ModelProposals    []IntentModelProposal `json:"model_proposals,omitempty"`
	RecommendedMCPs   []string              `json:"recommended_mcp_tools,omitempty"`
	Dropped           []string              `json:"dropped,omitempty"`
	// The rest of the v1 contract the analyst decided (intent-analysis-
	// detail): what it read into the request, how it plans to proceed,
	// and why.
	HiddenIntents []string `json:"hidden_intents,omitempty"`
	SolutionPath  string   `json:"solution_path,omitempty"`
	Explanation   string   `json:"explanation,omitempty"`
	WardArchetype string   `json:"ward_archetype,omitempty"`
	WardReason    string   `json:"ward_reason,omitempty"`

	// Model is the resolved analysis model as "provider/model".
	Model string `json:"model,omitempty"`
	// Mode is the output mode the analyst used ("text_json" until the
	// provider-mode ladder lands).
	Mode string `json:"mode,omitempty"`
	// ContextWindow + WindowSource: the model-derived limits the decision
	// ran under.
	ContextWindow int                `json:"context_window,omitempty"`
	WindowSource  IntentWindowSource `json:"window_source,omitempty"`
	// TokensIn/Out sum over every attempt; DurationMS covers the whole
	// decision; Attempts counts completions including correction retries.
	TokensIn   int64 `json:"tokens_in,omitempty"`
	TokensOut  int64 `json:"tokens_out,omitempty"`
	DurationMS int64 `json:"duration_ms,omitempty"`
	Attempts   int   `json:"attempts,omitempty"`
	// Trimmed: the one safety valve fired (packet caps shrank to fit
	// window − reserve).
	Trimmed bool `json:"trimmed,omitempty"`
}

// IntentAnalysisStatus is the analysis outcome.
type IntentAnalysisStatus string

// IntentComplexity classifies task size; it maps to the run's step
// budget (the engine's hard cap still applies).
type IntentComplexity string

// WardAction says whether the run should enter an existing ward or
// create a new one.
type WardAction string

// CompactionStats reports what one compaction pass did. Carried on the
// CompactionTriggered timeline event so compaction is always observable.
type CompactionStats struct {
	Strategy       string `json:"strategy"`
	TokensBefore   int    `json:"tokens_before"`
	TokensAfter    int    `json:"tokens_after"`
	MessagesBefore int    `json:"messages_before"`
	MessagesAfter  int    `json:"messages_after"`
	// LiteralsStripped counts number/identifier literals the fidelity pass
	// removed from the adopted summary because they were absent from the
	// approved input. Zero for non-summarize strategies.
	LiteralsStripped int `json:"literals_stripped,omitempty"`
}

// EvidenceReview describes an independent, unverified relevance assessment.
type EvidenceReview struct {
	Status      string `json:"status"`
	Model       string `json:"model,omitempty"`
	UsageStatus string `json:"usage_status"`
	TokensIn    *int64 `json:"tokens_in,omitempty"`
	TokensOut   *int64 `json:"tokens_out,omitempty"`
	DurationMS  *int64 `json:"duration_ms,omitempty"`
}

// ExecutionTelemetry describes one execution at a phase boundary. Missing
// measurements remain absent instead of being reported as zero.
type ExecutionTelemetry struct {
	Phase             string           `json:"phase"`
	ObservedAt        time.Time        `json:"observed_at"`
	PhaseStartedAt    *time.Time       `json:"phase_started_at,omitempty"`
	ElapsedMS         *int64           `json:"elapsed_ms,omitempty"`
	PhaseElapsedMS    *int64           `json:"phase_elapsed_ms,omitempty"`
	PhaseDurationsMS  map[string]int64 `json:"phase_durations_ms,omitempty"`
	Model             string           `json:"model,omitempty"`
	ModelSource       string           `json:"model_source,omitempty"`
	ModelReason       string           `json:"model_reason,omitempty"`
	UsageStatus       string           `json:"usage_status"`
	TerminationReason string           `json:"termination_reason,omitempty"`
	TokensIn          *int64           `json:"tokens_in,omitempty"`
	TokensOut         *int64           `json:"tokens_out,omitempty"`
	BudgetMS          *int64           `json:"budget_ms,omitempty"`
	BudgetRemainingMS *int64           `json:"budget_remaining_ms,omitempty"`
}

// GoalPlanEvent carries the latest plan and the step changed by a lifecycle event.
type GoalPlanEvent struct {
	Plan   GoalPlan `json:"plan"`
	StepID string   `json:"step_id,omitempty"`
}

// GoalProgress is a bounded attributed view of provisional work, not truth.
type GoalProgress struct {
	AttemptID   string                  `json:"attempt_id,omitempty"`
	ExecutionID string                  `json:"execution_id"`
	Revision    int                     `json:"revision"`
	Findings    []ProvisionalFinding    `json:"findings"`
	Unresolved  []UnresolvedRequirement `json:"unresolved"`
	Truncated   bool                    `json:"truncated,omitempty"`
}

// HookDecision is the combined outcome for a HookEvent.
type HookDecision struct {
	Action HookAction `json:"action"`
	// Reason explains a block and is surfaced to the agent.
	Reason string `json:"reason,omitempty"`
	// Context optionally injects context into the agent conversation
	// (allowed hook stdout).
	Context map[string]any `json:"context,omitempty"`
}

// SteeringEvent records one user instruction's submission or lifecycle.
// A queued instruction has not necessarily reached a model.
type SteeringEvent struct {
	SubmissionID   string `json:"submission_id"`
	Status         string `json:"status"`
	Text           string `json:"text,omitempty"`
	HasAttachments bool   `json:"has_attachments,omitempty"`
}

// ToolCallPayload details one tool invocation.
type ToolCallPayload struct {
	Tool       string         `json:"tool"`
	Input      map[string]any `json:"input,omitempty"`
	Output     string         `json:"output,omitempty"`
	Error      string         `json:"error,omitempty"`
	DurationMS int64          `json:"duration_ms,omitempty"`
}

// WardEventPayload details a ward hosting transition (entered /
// switched / created). Previous names the ward a switch left.
type WardEventPayload struct {
	Ward      string `json:"ward"`
	Archetype string `json:"archetype"`
	Previous  string `json:"previous,omitempty"`
	Digest    string `json:"digest,omitempty"`
}
