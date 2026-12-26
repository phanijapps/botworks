// the structured report a delegation hands back — the shape the engine shard's distiller and delegation
// produce. Copied by reference when the harness was rebuilt; nothing here
// was copied ahead of a caller.

package domain

// DelegationHandoffStep is one next step a delegation proposes to the parent.
type DelegationHandoffStep struct {
	Task     string `json:"task"`
	Required bool   `json:"required"`
}

// DelegationHandoffArtifact names a file the delegation produced and its state.
type DelegationHandoffArtifact struct {
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`
	State       string `json:"state"`
}

// DelegationHandoff is the structured report a delegation hands back at the
// end of its run: what it did, with which model, and what is left.
type DelegationHandoff struct {
	Status         string                      `json:"status"`
	Outcome        string                      `json:"outcome"`
	Model          *string                     `json:"model"`
	FinishReason   string                      `json:"finish_reason,omitempty"`
	ModelSource    string                      `json:"model_source,omitempty"`
	ModelReason    string                      `json:"model_reason,omitempty"`
	Response       DelegationHandoffResponse   `json:"response"`
	NextSteps      []DelegationHandoffStep     `json:"next_steps"`
	Artifacts      []DelegationHandoffArtifact `json:"artifacts"`
	SharedFeedRefs []string                    `json:"shared_feed_refs,omitempty"`
	Advisory       string                      `json:"advisory,omitempty"`
	OmittedDetail  bool                        `json:"omitted_detail,omitempty"`
}

// DelegationHandoffResponse is the delegation's summary plus a reference to
// where the full answer lives.
type DelegationHandoffResponse struct {
	Summary string `json:"summary"`
	Ref     string `json:"ref,omitempty"`
}

// DelegationPayload details a sub-agent delegation.
type DelegationPayload struct {
	ChildAgent     string `json:"child_agent"`
	ChildSessionID string `json:"child_session_id,omitempty"`
	Task           string `json:"task"`
	// ExecutionID, tokens, duration and status ride the completed
	// event (the started one carries the execution id only).
	ExecutionID string             `json:"execution_id,omitempty"`
	CallID      string             `json:"call_id,omitempty"`
	TokensIn    int64              `json:"tokens_in,omitempty"`
	TokensOut   int64              `json:"tokens_out,omitempty"`
	DurationMS  int64              `json:"duration_ms,omitempty"`
	Status      string             `json:"status,omitempty"`
	Handoff     *DelegationHandoff `json:"handoff,omitempty"`
}
