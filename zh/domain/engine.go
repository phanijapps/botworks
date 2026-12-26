package domain

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// AgentEngine is the seam between the daemon and any agent engine.
type AgentEngine interface {
	// Name identifies the engine (einohand, the one engine).
	Name() string
	// RunGoal starts an autonomous run toward req.Goal, streaming every step
	// as TimelineEvents on the returned channel until the run completes or
	// ctx is cancelled.
	RunGoal(ctx context.Context, req GoalRequest) (<-chan TimelineEvent, error)
	// Resume continues a waiting session with user input, streaming events
	// like RunGoal.
	Resume(ctx context.Context, sessionID string, input UserInput) (<-chan TimelineEvent, error)
	// Cancel stops a session's active run.
	Cancel(ctx context.Context, sessionID string) error
	// IsLive reports whether the engine has a live run for the session —
	// the ONE independent truth about liveness. The durable execution row
	// is opened optimistically ('running') before a run starts and can be
	// left that way by any failure before the engine owns the run; readers
	// that matter (the roster's run flag, deletion's busy check) reconcile
	// the row against this before trusting it.
	IsLive(sessionID string) bool
	// Steer queues a user message for the session's active run; it is
	// injected as a user turn before the next model call. Returns the
	// queue depth. With no run in flight it returns ErrNoLiveRun — it never
	// queues silently for a future run; the harness maps that to a typed
	// API error.
	Steer(ctx context.Context, sessionID string, text string) (int, error)
}

// StepExtender is the optional seam behind POST /api/sessions/{id}/continue
// (33): an engine that takes grants extends a session's live run by
// additional steps and returns the bound as it will stand; with no live
// run it returns ErrNoLiveRun.
type StepExtender interface {
	ExtendSteps(ctx context.Context, sessionID string, additional int) (int, error)
}

// AgentRoot names the root run's acting agent on rows and events.
const AgentRoot = "root"

const (
	// HookAllow — proceed (hook exit 0). Context may carry injected context.
	HookAllow HookAction = "allow"
	// HookBlock — stop the action; Reason is surfaced to the agent as a
	// recoverable error (hook exit 2, from stderr).
	HookBlock HookAction = "block"
	// HookWarn — log a warning event and continue (other non-zero exit).
	HookWarn HookAction = "warn"
)

// HookEvent is the payload delivered to hook commands as JSON on stdin.
type HookEvent struct {
	Event     HookEventName `json:"event"`
	SessionID string        `json:"session_id"`
	// ToolName is set for tool events; hook matchers are regexes over it.
	ToolName string `json:"tool_name,omitempty"`
	// ToolInput carries the tool call arguments, when relevant.
	ToolInput map[string]any `json:"tool_input,omitempty"`
	// Payload carries kind-specific extras (e.g. compaction stats).
	Payload map[string]any `json:"payload,omitempty"`
}

// Message is one conversation message, engine-agnostic.
type Message struct {
	Role    Role   `json:"role"`
	Content string `json:"content"`
	// Tokens is the message's token count when known; 0 when unknown.
	Tokens int `json:"tokens,omitempty"`
	// Provenance says where the content came from, so compaction can keep
	// another agent's post bodies out of the summarizer's input.
	Provenance Provenance `json:"provenance,omitempty"`
	// ID is the stable store row ID, so a summary can cite the message for
	// get_message_by_id. Empty when the bridge could not resolve one.
	ID string `json:"id,omitempty"`
}

// TokenBudget bounds the context window for compaction decisions.
type TokenBudget struct {
	// MaxTotalTokens is the model's context window.
	MaxTotalTokens int `json:"max_total_tokens"`
	// ReserveOutput is the token count reserved for the model's reply.
	ReserveOutput int `json:"reserve_output"`
}

// UserInput is a user turn delivered to a waiting session.
type UserInput struct {
	Text string `json:"text"`
}

// GoalRequest starts a goal run.
type GoalRequest struct {
	// SessionID optionally names the session; the daemon assigns one when empty.
	SessionID string `json:"session_id,omitempty"`
	// Goal is the objective for the autonomous run.
	Goal string `json:"goal"`
	// Agent optionally selects a registry agent; the default agent is used when empty.
	Agent string `json:"agent,omitempty"`
	// Model optionally names the qualified provider/model ("provider/model-id").
	Model string `json:"model,omitempty"`
	// Context carries prior conversation messages into the run, when resuming
	// history client-side.
	Context []Message `json:"context,omitempty"`
	// MaxSteps optionally bounds this run's model calls (advisory: 0 =
	// the engine default; values above the engine's hard cap clamp to
	// it). The intent middleware sets it from the analysis complexity.
	MaxSteps int `json:"max_steps,omitempty"`
	// SystemPrompt overrides the ROOT run's system prompt. json:"-":
	// it is daemon-only wiring (the intent middleware's composed
	// prompt) — never client input, never contract-visible.
	SystemPrompt        string                `json:"-"` // PlanSteps are validated advisory steps from intent analysis; the host owns lifecycle.
	PlanSteps           []IntentPlanStep      `json:"-"`
	ModelAssignments    []IntentModelProposal `json:"-"`
	ModelSource         string                `json:"-"`
	ModelReason         string                `json:"-"`
	ProviderFingerprint string                `json:"-"` // internal binding across analysis and invocation
	BoundModelTier      string                `json:"-"` // observed locality before analysis
	FreezeAgentModel    bool                  `json:"-"` // pin presence was resolved before analysis
	LocalOnly           bool                  `json:"-"`
	Budget              GoalExecutionBudget   `json:"budget,omitempty"`
	// Research continuation state is daemon-owned and cannot be supplied by API clients.
	ResearchContinuation     bool                   `json:"-"`
	ResearchIntentOwner      bool                   `json:"-"`
	ResearchOriginalGoal     string                 `json:"-"`
	ResearchOriginalAnalysis *IntentAnalysisPayload `json:"-"`
	// Deadline is set by the daemon before analysis and cannot be supplied by clients.
	Deadline time.Time `json:"-"`
}

// Provenance tags a message's origin.
type Provenance string

// Role is a message author role.
type Role string

// GoalExecutionBudget holds validated limits in milliseconds and counts.
// Zero means unspecified at an override boundary.
type GoalExecutionBudget struct {
	GoalTimeoutMS            int `json:"goal_timeout_ms,omitempty"`
	ChildTimeoutMS           int `json:"child_timeout_ms,omitempty"`
	ModelTimeoutMS           int `json:"model_timeout_ms,omitempty"`
	SlowObservationMS        int `json:"-"`
	RetrievalTimeoutMS       int `json:"retrieval_timeout_ms,omitempty"`
	RetrievalAttemptsPerHost int `json:"retrieval_attempts_per_host,omitempty"`
	MaxModelCalls            int `json:"max_model_calls,omitempty"`
}

// ContextState is the token accounting snapshot evaluated by ShouldCompact.
type ContextState struct {
	SessionID    string      `json:"session_id"`
	TotalTokens  int         `json:"total_tokens"`
	MessageCount int         `json:"message_count"`
	Budget       TokenBudget `json:"budget"`
}

// IntentOutputReserve is the one safety valve's hold-back: a composed prompt
// may not push the request within this many tokens of the model's window.
const IntentOutputReserve = 4000

const (
	// RoleSystem — a system-authored message role.
	RoleSystem Role = "system"
	// RoleUser — user-authored message role.
	RoleUser Role = "user"
	// RoleAssistant — model-authored message role.
	RoleAssistant Role = "assistant"
	// RoleTool — tool-result message role.
	RoleTool Role = "tool"
)

// Override applies only explicitly provided positive values.
func (b GoalExecutionBudget) Override(override GoalExecutionBudget) GoalExecutionBudget {
	if override.GoalTimeoutMS > 0 {
		b.GoalTimeoutMS = override.GoalTimeoutMS
	}
	if override.ChildTimeoutMS > 0 {
		b.ChildTimeoutMS = override.ChildTimeoutMS
	}
	if override.ModelTimeoutMS > 0 {
		b.ModelTimeoutMS = override.ModelTimeoutMS
	}
	if override.RetrievalTimeoutMS > 0 {
		b.RetrievalTimeoutMS = override.RetrievalTimeoutMS
	}
	if override.RetrievalAttemptsPerHost > 0 {
		b.RetrievalAttemptsPerHost = override.RetrievalAttemptsPerHost
	}
	if override.MaxModelCalls > 0 {
		b.MaxModelCalls = override.MaxModelCalls
	}
	return b
}

// Validate rejects out-of-contract values; zero is an unspecified override.
func (b GoalExecutionBudget) Validate() error {
	for _, field := range []struct {
		name       string
		value, max int
	}{
		{"goal_timeout_ms", b.GoalTimeoutMS, 86_400_000}, {"child_timeout_ms", b.ChildTimeoutMS, 86_400_000},
		{"model_timeout_ms", b.ModelTimeoutMS, 3_600_000}, {"retrieval_timeout_ms", b.RetrievalTimeoutMS, 3_600_000}, {"retrieval_attempts_per_host", b.RetrievalAttemptsPerHost, 10},
		{"max_model_calls", b.MaxModelCalls, 1000},
	} {
		if field.value < 0 || field.value > field.max {
			return fmt.Errorf("invalid %s", field.name)
		}
	}
	return nil
}

const (
	// ProvenanceOwn — the agent's own conversation history (the default).
	ProvenanceOwn Provenance = ""
	// ProvenancePeerPost — another agent's post body that arrived through
	// a feed read. Citable by post ID, never summarized as the agent's own.
	ProvenancePeerPost Provenance = "peer_post"
)

// Compactor encapsulates the context-window compaction algorithm. The
// algorithm lives in shards/engine/compaction/ and operates purely on domain
// types; engines integrate it through a thin middleware adapter and never
// implement compaction policy themselves (see the engine shard's AGENTS.md).
type Compactor interface {
	// ShouldCompact reports whether the current context state warrants
	// compaction (evaluated before each LLM call by engine middleware).
	ShouldCompact(ctx context.Context, state ContextState) bool
	// Compact produces a replacement message slice fitting the budget,
	// with statistics for the CompactionTriggered timeline event.
	Compact(ctx context.Context, messages []Message, budget TokenBudget) ([]Message, CompactionStats, error)
}

// HookRunner executes Claude Code-style lifecycle hooks declared in
// ~/.zbot/hooks/*.yaml (top-level root). The executor lives in shards/engine/hooks/.
type HookRunner interface {
	// Run executes the hooks matching event and returns the combined
	// decision. Exit-code semantics: 0 -> allow (optionally modifying input
	// or injecting context), 2 -> block with stderr surfaced to the agent as
	// a recoverable error, other non-zero -> warn and continue.
	Run(ctx context.Context, event HookEvent) (HookDecision, error)
}

// ErrNoLiveRun is returned by AgentEngine.Steer when the session has no
// run in flight; the harness maps it to a typed API error.
var ErrNoLiveRun = errors.New("engine: no live run to steer")

// EventCommitter is implemented by session-state backends that can report
// the timeline event committed by the most recent write, so the engine can
// stream the identical frame after the transaction succeeds (the row is
// already durable; the bus is fire-and-forget). Optional: a backend without
// it simply does not stream live mutations.
type EventCommitter interface {
	// LastEvent returns the event a backend just committed — its session,
	// ID, kind, execution attribution and session-state payload — so the
	// engine can publish the IDENTICAL frame live. Live and replayed frames
	// must match byte for byte in their metadata.
	LastEvent() (ev TimelineEvent, ok bool)
}

// SharedMemoryWriteTool names mutations to the global Alaya stores. Local-only
// sessions cannot write there until records carry enforceable locality labels.
func SharedMemoryWriteTool(name string) bool {
	switch name {
	case "memory_remember", "memory_revise", "knowledge_connect":
		return true
	default:
		return false
	}
}
