package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/config"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

const readDelegationName = "karta_read_delegation"

func delegationToolName(name string) bool { return strings.HasPrefix(name, "delegate_") }

func hasDelegationView(name string) bool {
	return delegationToolName(name) || name == readDelegationName
}

func (a *Adapter) delegationCap() int {
	if a.opts.ToolResultCap > 0 {
		return min(a.opts.ToolResultCap, config.DefaultToolResultCap)
	}
	return config.DefaultToolResultCap
}

func (a *Adapter) rememberDelegation(id, view string, readable bool) string {
	if id == "" || a.st.SaveDelegationView(id, view, readable) != nil {
		return "error: could not persist the delegation result view"
	}
	return view
}

// replayDelegations projects only copies for the model; immutable durable
// rows continue to carry the audit record. Missing authorization is never
// interpreted as permission to replay a raw delegation result.
func (a *Adapter) replayDelegations(ctx context.Context, in runInput, rows []store.Message) error {
	if in.historyPolicy != nil && !in.isChild {
		selected, err := a.st.FullHandoffSelections(ctx, in.sessionID, in.execID)
		if err != nil {
			return fmt.Errorf("delegation selection cannot be restored: %w", err)
		}
		if err := in.historyPolicy.retainFullHandoffs(selected); err != nil {
			return err
		}
		if err := a.restoreSelectedProofs(ctx, in, selected); err != nil {
			return err
		}
	}
	total := 0
	for _, row := range rows {
		total += len(row.Content) + len(row.ToolCalls) + len(row.ID) + len(row.SessionID) + len(row.ExecutionID) + len(row.Role) + len(row.Agent) + len(row.Provider) + len(row.Model) + len(row.ToolName) + len(row.ToolCallID)
	}
	if total > exactHistoryMaxBytes {
		return fmt.Errorf("research history exceeds the safe reconstruction memory limit")
	}
	for i := range rows {
		row := &rows[i]
		if row.Role != "tool" {
			continue
		}
		// Every tool result now carries an approved projection written after
		// PostToolUse settled. A row with NO projection is denied or legacy;
		// an absent projection is never permission to reload raw bytes. Prior
		// results also require a guard below because later assistant text may
		// contain material derived from them.
		view, found := row.Content, row.ApprovedViewPresent
		var err error
		if !row.ProjectionObserved {
			view, found, err = a.st.DelegationView(row.ID)
			if err != nil {
				return err
			}
		}
		if delegationToolName(row.ToolName) && found {
			if err := a.restoreDelegation(ctx, in, row.ID); err != nil {
				return fmt.Errorf("historical delegation identity cannot be restored: %w", err)
			}
		}
		// A post-hook projection alone does not identify the MCP server or
		// its current permissions. Later assistant text can repeat the result,
		// so dropping just the tool row would still expose it.
		if in.attemptStartSeq != nil && row.Seq < *in.attemptStartSeq && strings.HasPrefix(row.ToolName, "mcp_") && !row.MCPHistoryPresent {
			return fmt.Errorf("earlier MCP research without authorization provenance cannot be reauthorized; review the saved work and start a new session")
		}
		// A missing approval on an older MCP/delegation result cannot be
		// repaired by hiding its tool row: later assistant text may repeat it.
		// Current-run results are handled by the live tool/hook path instead.
		if !found && in.attemptStartSeq != nil && row.Seq < *in.attemptStartSeq && (hasDelegationView(row.ToolName) || strings.HasPrefix(row.ToolName, "mcp_")) {
			return fmt.Errorf("earlier research contains a tool result without authorization provenance; review the saved work and start a new session")
		}
		if !found && row.ToolName == readFeedToolName {
			actor := domain.Actor{SessionID: in.sessionID, ExecutionID: in.execID, Agent: in.agent(), Orchestrator: in.depth == 0}
			view, found, err = a.st.ReadFeedHistoryVersioned(ctx, actor, row.ID, row.FeedHistoryRowID, row.FeedHistoryBytes, row.FeedHistoryDigest)
			if err != nil {
				return fmt.Errorf("historical feed result cannot be safely reauthorized: %w", err)
			}
		}
		if !found && isSessionStateTool(row.ToolName) {
			return fmt.Errorf("historical session-state result cannot be safely reauthorized; review the saved work and start a narrower session")
		}
		// An omitted tool row does not make its contents safe: subsequent
		// assistant messages may repeat an unapproved or legacy result.
		if !found && in.attemptStartSeq != nil && row.Seq < *in.attemptStartSeq {
			return fmt.Errorf("earlier tool result lacks an approved view; review the saved work and start a new session")
		}
		if !found || view == "" {
			if hasDelegationView(row.ToolName) {
				view = "[Historical delegation result omitted; see the Timeline for the original.]"
			} else {
				view = "[Historical result omitted; see the Timeline for the original.]"
			}
		}
		total += len(view) - len(row.Content)
		if total > exactHistoryMaxBytes {
			return fmt.Errorf("research history exceeds the safe reconstruction memory limit")
		}
		row.Content = view
	}
	return nil
}

func (a *Adapter) needsDelegationReader(in runInput, input []*schema.Message) bool {
	if a.delegationGranted(in) {
		return true // plumbing, even for a pure orchestrator with no work tools
	}
	if in.toolAllow != nil && len(in.toolAllow) == 0 {
		return false
	}
	for _, msg := range input {
		if msg.Role == schema.Tool && delegationToolName(msg.ToolName) {
			return true
		}
	}
	return false
}

type delegationReader struct {
	st *store.Store
	in runInput
}

func (delegationReader) Def() domain.Def {
	return domain.Def{Name: readDelegationName, Description: "Delegation detail retrieval is unavailable until source authorization can be verified. Use the bounded handoff and explain any missing evidence.",
		ParamsJSON: `{"type":"object","properties":{"id":{"type":"string"},"offset":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":0}},"required":["id"],"additionalProperties":false}`}
}

func (r delegationReader) Exec(_ context.Context, args string) domain.Result {
	var req struct {
		ID     string `json:"id"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(args), &req); err != nil || req.ID == "" || req.Offset < 0 || req.Offset > 1<<31-1 || req.Limit < 0 {
		return domain.Result{Err: errors.New("read delegation: invalid id, offset, or limit")}
	}
	return domain.Result{Err: errors.New("read delegation: detail unavailable until source authorization can be verified")}
}
