// The harness contracts the kernel and engine name: hooks, sessions,
// intent, goal vocabulary. Copied by reference from the donor with go/ast.

package domain

import (
	"context"
)

// Actor is the trusted identity of a caller, derived from the execution
// tree by the host — never from model-supplied arguments.
type Actor struct {
	SessionID    string
	ExecutionID  string // "" means the orchestrator acting on the session
	Agent        string
	Orchestrator bool
}

// HookEventName enumerates lifecycle hook trigger points.
type HookEventName string

// HookEventName values — the lifecycle points where hooks run.
const (
	HookPreToolUse HookEventName = "PreToolUse"
	// HookPostToolUse — after a tool call, with its outcome.
	HookPostToolUse  HookEventName = "PostToolUse"
	HookPreCompact   HookEventName = "PreCompact"
	HookSessionStart HookEventName = "SessionStart"
	HookSessionEnd   HookEventName = "SessionEnd"
	HookSubagentStop HookEventName = "SubagentStop"
)

// IntentModelProposal is untrusted analyst advice, never a routing grant.
type IntentModelProposal struct {
	Agent  string `json:"agent"`
	StepID string `json:"step_id,omitempty"`
	Model  string `json:"model"`
	Reason string `json:"reason"`
}

// IntentWindowSource says where the analysis model's context window came
// from (the resolution chain: the operator's file → the provider's
// report → the catalog → the residual table → the catalog's
// cross-vendor minimum → the default).
type IntentWindowSource string

// ExcerptVerifier proves an excerpt is a substring of the approved view it
// cites, and that the actor may read that view. The host supplies it; a
// store never guesses. nil disables excerpts (every excerpt refused).
type ExcerptVerifier interface {
	VerifyExcerpt(ctx context.Context, a Actor, ref, text string) (ok bool, err error)
}

// FeedPage is one page of a feed, newest first. NextBefore is the cursor
// for the next older page, empty when the feed is exhausted.
type FeedPage struct {
	Posts      []Post `json:"posts"`
	NextBefore string `json:"next_before,omitempty"`
}

// Post is one append-only row. Feed is the author's execution ID or
// "shared". A correction is a new post citing the one it corrects.
type Post struct {
	ID        string      `json:"id"`
	SessionID string      `json:"session_id"`
	Author    string      `json:"author"` // execution ID; "orchestrator" for the root
	Feed      string      `json:"feed"`
	Body      PostRequest `json:"body"`
	CreatedAt string      `json:"created_at"`
	RepostOf  string      `json:"repost_of,omitempty"`
	Pinned    bool        `json:"pinned"`
	ClosedBy  string      `json:"closed_by,omitempty"`
	ClosedAt  string      `json:"closed_at,omitempty"`
}

// PostRequest is a structured post. Claim is short free text and carries no
// denied-byte guarantee; Refs cite approved result references or post IDs;
// Excerpts are verified against the approved view each one cites.
type PostRequest struct {
	Claim    string        `json:"claim"`
	Refs     []string      `json:"refs,omitempty"`
	Excerpts []PostExcerpt `json:"excerpts,omitempty"`
}

// PostExcerpt quotes an approved view. Text must appear verbatim in the
// approved view named by Ref, or the post is refused.
type PostExcerpt struct {
	Ref  string `json:"ref"`
	Text string `json:"text"`
}

// SessionState is the seam between agents and the session's shared record.
// Every agent writes only its own feed; reading another agent's feed needs a
// follow the owner grants; the shared feed is readable by all and receives
// only reposts. The engine consumes this interface and never a driver, so
// the SQLite implementation is swappable. Authority (who the caller is,
// whether it is the orchestrator) comes from trusted runtime context, never
// from tool arguments — implementations must ignore any actor named in a
// request body and trust only the Actor in the call.
type SessionState interface {
	// Post writes a structured post to the actor's own feed. Excerpts must be
	// substrings of the approved views they cite or the post is refused.
	Post(ctx context.Context, actor Actor, p PostRequest) (Post, error)
	// Repost promotes a post into the shared feed. Only the source post's
	// author or the orchestrator may repost; a follower cannot.
	Repost(ctx context.Context, actor Actor, sourcePostID, note string) (Post, error)
	// GrantFollow lets a feed's owner admit a follower. The owner is always
	// the actor; the recipient must be an existing execution in the session.
	GrantFollow(ctx context.Context, owner Actor, followerExecID string) error
	// Pin and Close curate the shared feed; orchestrator only.
	Pin(ctx context.Context, actor Actor, postID string) error
	Close(ctx context.Context, actor Actor, postID string, supersededBy string) error
	// ReadFeed returns one bounded page, newest first, when the actor may
	// read the feed: it owns it, follows it, is the orchestrator, or the
	// feed is shared.
	ReadFeed(ctx context.Context, actor Actor, feed string, before string, limit int) (FeedPage, error)
	// DeleteSessionState removes every row for a session, in the caller's
	// transaction, and is invoked by the store's session-delete path.
	DeleteSessionState(ctx context.Context, sessionID string) error
}

// Session-state errors. Callers compare with errors.Is.
var (
	ErrStateForbidden      = errStr("session state: forbidden")
	ErrStateNotFound       = errStr("session state: not found")
	ErrStateBadExcerpt     = errStr("session state: excerpt does not match approved view")
	ErrStateNotSameSession = errStr("session state: recipient not in session")
)

type errStr string

func (e errStr) Error() string { return string(e) }

// SessionType is a session's pipeline depth, set at creation and
// immutable afterwards (add-chat-modes: the session model — no mode
// toggle; the session's type IS the mode).
type SessionType string

const (
	// SessionTypeChat is the lean pipeline: no intent analysis, no ward
	// tools, no delegation. Memory recall still runs. Exactly ONE such
	// session exists ("default", the persistent quick chat).
	SessionTypeChat SessionType = "chat"
	// SessionTypeResearch is the full pipeline through the engine:
	// intent analysis, skills provision, ward tools, delegation,
	// progress budgets. Many sessions, each its own conversation.
	SessionTypeResearch SessionType = "research"
)

const (
	// SharedFeed is the session-wide feed every agent reads from birth.
	SharedFeed = "shared"
	// OrchestratorFeed is the root agent's feed.
	OrchestratorFeed = "orchestrator"
)

// SessionStatePayload is the metadata for a session-state mutation. Bodies
// never travel in events; a private feed's content is readable only through
// the feed's visibility rules.
type SessionStatePayload struct {
	PostID string `json:"post_id"`
	Feed   string `json:"feed"`
	Actor  string `json:"actor"`
	Ref    string `json:"ref,omitempty"`
}

// GoalPlan is the authoritative, revisioned plan for one goal execution.
type GoalPlan struct {
	ExecutionID string         `json:"execution_id"`
	Revision    int            `json:"revision"`
	Steps       []GoalPlanStep `json:"steps"`
}

// HookAction is the outcome of running hooks for one event.
type HookAction string

// ProvisionalFinding is a post-hook-approved delegation summary.
type ProvisionalFinding struct {
	ExecutionID string `json:"execution_id"`
	Agent       string `json:"agent"`
	Summary     string `json:"summary"`
	Status      string `json:"status"`
	Ref         string `json:"ref,omitempty"`
}

// UnresolvedRequirement is an acceptance criterion not factually verified.
type UnresolvedRequirement struct {
	StepID       string   `json:"step_id"`
	Criterion    string   `json:"criterion"`
	Status       string   `json:"status"`
	EvidenceRefs []string `json:"evidence_refs,omitempty"`
}

// GoalPlanStep records dependencies and acceptance criteria alongside its lifecycle.
type GoalPlanStep struct {
	ID                 string   `json:"id"`
	Task               string   `json:"task"`
	DependsOn          []string `json:"depends_on"`
	AcceptanceCriteria []string `json:"acceptance_criteria"`
	Status             string   `json:"status"`
	Agent              string   `json:"agent,omitempty"`
	ExecutionID        string   `json:"execution_id,omitempty"`
}

const (
	// IntentStatusStarted marks the in-flight call (analysis_started).
	IntentStatusStarted IntentAnalysisStatus = "started"
	// IntentStatusAnalyzed marks a successful analysis.
	IntentStatusAnalyzed IntentAnalysisStatus = "analyzed"
	// IntentStatusBypassed marks a trivial goal (deterministic router).
	IntentStatusBypassed IntentAnalysisStatus = "bypassed"
	// IntentStatusFailed marks a non-fatal analysis failure.
	IntentStatusFailed IntentAnalysisStatus = "failed"
)

// NormalizeSessionType maps a stored type string to its canonical
// value (unknown → chat, the safe lean default).
func NormalizeSessionType(typ string) SessionType {
	if typ == string(SessionTypeResearch) {
		return SessionTypeResearch
	}
	return SessionTypeChat
}
