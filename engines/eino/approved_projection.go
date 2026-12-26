package eino

import (
	"context"
	"strings"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// rememberApproved saves the approved projection of an ordinary tool result
// and returns what the model sees. The projection is what PostToolUse left
// (a block already replaced content above); a failed write is surfaced as
// a safe paired error rather than silently leaving the result unreferencable.
func (a *Adapter) rememberApproved(ctx context.Context, id, content, name, args string, result domain.Result, in runInput, events chan domain.TimelineEvent, ward domain.WardSourceIdentity) (string, bool) {
	if id == "" {
		return "error: could not persist the approved result view", false
	}
	var err error
	provenanceRecorded := true
	if strings.HasPrefix(name, "mcp_") && !in.isChild && a.mcpAdmission != nil && result.MCPOrigin != nil && result.Err == nil && !result.Failed && in.attemptID != nil {
		o := result.MCPOrigin
		ref := store.MCPHistoryReference{MessageID: id, SessionID: in.sessionID, ExecutionID: in.execID, Agent: in.agent(), SourceNamed: in.agentName != "", AttemptID: *in.attemptID, Server: o.Server, Tool: o.Tool, ExternalName: o.ExternalName, Generation: o.Generation}
		var saved store.MCPHistoryReference
		saved, err = a.st.SaveRootMCPHistory(ctx, ref, content)
		if err == nil {
			in.historyPolicy.addCurrentMCP(saved)
		}
	} else if strings.HasPrefix(name, "mcp_") && in.isChild && a.mcpAdmission != nil && result.MCPOrigin != nil && result.Err == nil && !result.Failed && in.sourceAttemptID != nil {
		o := result.MCPOrigin
		ref := store.MCPHistoryReference{MessageID: id, SessionID: in.sessionID, ExecutionID: in.execID, Agent: in.agent(), SourceNamed: true, AttemptID: *in.sourceAttemptID, Server: o.Server, Tool: o.Tool, ExternalName: o.ExternalName, Generation: o.Generation}
		var saved store.MCPHistoryReference
		saved, err = a.st.SaveChildMCPHistory(ctx, in.sourceRootID, ref, content)
		if err == nil {
			origins := make([]store.FeedOriginActor, 0, len(in.historyActors))
			for i := len(in.historyActors) - 1; i >= 0; i-- {
				actor := in.historyActors[i]
				origins = append(origins, store.FeedOriginActor{ExecutionID: actor.executionID, ParentID: actor.parentID, Agent: actor.name, Depth: actor.depth})
			}
			in.historyPolicy.addCurrentChildMCP(store.ChildMCPHistoryReference{Reference: saved, RootExecutionID: in.sourceRootID, Origins: origins})
		}
	} else if result.ControlOrigin != "" && !in.isChild && result.Err == nil && !result.Failed && in.attemptID != nil && *in.attemptID != "" {
		ref := store.ControlHistoryReference{MessageID: id, SessionID: in.sessionID, ExecutionID: in.execID, Agent: in.agent(), SourceNamed: in.agentName != "", AttemptID: *in.attemptID, Class: result.ControlOrigin}
		err = in.historyPolicy.recordControlSource(func() (store.ControlHistoryReference, error) {
			return a.st.SaveRootControlHistory(ctx, ref, args, content)
		}, name)
	} else if result.ControlOrigin != "" && in.isChild && result.Err == nil && !result.Failed {
		err = a.saveChildControlApproved(ctx, in, id, name, args, content, result)
	} else if result.WardRead {
		err = a.saveWardReadApproved(ctx, in, id, args, content, result)
	} else if name == "karta_fetch_url" && result.NativeFetch && result.Err == nil && !result.Failed && !result.SourceFetchedAt.IsZero() {
		err = a.saveNativeApproved(ctx, in, id, args, content, result, ward)
		provenanceRecorded = (!in.isChild && in.attemptID != nil && *in.attemptID != "") || (in.isChild && a.mcpAdmission != nil)
	} else {
		err = a.st.SaveDelegationView(id, content, true)
		provenanceRecorded = false
	}
	if err != nil {
		a.emitStep(events, in, "engine: approved projection not saved — "+err.Error())
		return "error: could not persist the approved result view", false
	}
	return content, provenanceRecorded
}
