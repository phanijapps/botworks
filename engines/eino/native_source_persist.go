package eino

import (
	"context"
	"fmt"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// saveNativeRefusal records a fixed safe response, never the denied source.
func (a *Adapter) saveNativeRefusal(ctx context.Context, in runInput, id string) error {
	root, attempt := in.execID, in.attemptID
	if in.isChild {
		root, attempt = in.sourceRootID, in.sourceAttemptID
	}
	if attempt == nil || *attempt == "" {
		return fmt.Errorf("native refusal attempt unavailable")
	}
	return a.st.SaveNativeFetchRefusal(ctx, id, in.sessionID, root, in.execID, in.agent(), *attempt)
}

func (a *Adapter) saveMCPRefusal(ctx context.Context, in runInput, id, name, args string) error {
	root, attempt := in.execID, in.attemptID
	if in.isChild {
		root, attempt = in.sourceRootID, in.sourceAttemptID
	}
	if attempt == nil || *attempt == "" || id == "" {
		return fmt.Errorf("MCP refusal attempt unavailable")
	}
	return a.st.SaveMCPRefusal(ctx, id, in.sessionID, root, in.execID, in.agent(), *attempt, name, args)
}

func (a *Adapter) saveNativeApproved(ctx context.Context, in runInput, id, args, content string, result domain.Result, ward domain.WardSourceIdentity) error {
	// No ward bound → nothing to guard: the write proceeds under the
	// unhosted identity (rule: an empty slot is a feature off, not an error).
	guard := func(prepare func() error) error { return prepare() }
	if in.wardHost != nil {
		guard = func(prepare func() error) error { return in.wardHost.WithSourceIdentity(ward, true, prepare) }
	}
	if !in.isChild && in.attemptID != nil && *in.attemptID != "" {
		return in.historyPolicy.recordNativeSource(func() (store.NativeFetchHistoryReference, error) {
			return a.st.SaveRootNativeFetchReference(ctx, id, in.sessionID, in.execID, in.agent(), *in.attemptID, args, content, in.agentName != "", result.SourceFetchedAt, result.SourceCacheable, ward, guard)
		}, in.execID, nil)
	}
	if in.isChild && a.mcpAdmission != nil {
		if in.sourceAttemptID == nil || *in.sourceAttemptID == "" || in.sourceRootID == "" {
			return fmt.Errorf("child source attempt unavailable")
		}
		return in.historyPolicy.recordNativeSource(func() (store.NativeFetchHistoryReference, error) {
			return a.st.SaveChildNativeFetchReference(ctx, id, in.sessionID, in.sourceRootID, in.execID, in.agent(), *in.sourceAttemptID, args, content, result.SourceFetchedAt, result.SourceCacheable, ward, guard)
		}, in.sourceRootID, in.historyActors)
	}
	return a.st.SaveApprovedSource(id, content, result.SourceFetchedAt, result.SourceCacheable)
}
