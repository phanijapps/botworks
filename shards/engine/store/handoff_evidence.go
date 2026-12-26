package store

import (
	"context"
	"fmt"
	"sort"

	"zbot/zh/domain"
)

// HandoffEvidenceSources is an explicit set of occurrence identities to
// reconstruct. It does not prove that the set is complete or authorize reuse.
type HandoffEvidenceSources struct {
	SessionID, RootID string
	NativeRoots       []NativeFetchHistoryReference
	NativeChildren    []ChildNativeFetchHistoryReference
	MCPRoots          []MCPHistoryReference
	MCPChildren       []ChildMCPHistoryReference
	Controls          []ControlHistoryReference
	ControlRefusals   []ControlRefusalReference
	ChildControls     []ChildControlHistoryReference
	Delegations       []ExactDelegationReference
	Proofs            []ExactDelegationReference
	WardReads         []WardReadOccurrence
	Feeds             []FeedHistoryReference
	Readers           []domain.Actor
	Origins           []FeedOriginActor
}

// HandoffEvidenceView retains each exact approved source under its occurrence
// identity. Kind is host-assigned and does not itself confer permission.
type HandoffEvidenceView struct {
	Kind, MessageID, Text string
	Failed                bool // fixed failure or denial, not source content
}

// SnapshotHandoffEvidence assembles known approved evidence without invoking
// any tool. Each class is read from a consistent database snapshot, but the
// overall collection is not one transaction. Before use, callers must prove
// completeness and recheck all identities, recipients and current policy
// together under the model admission lease.
func (s *Store) SnapshotHandoffEvidence(ctx context.Context, sources HandoffEvidenceSources) ([]HandoffEvidenceView, error) {
	if sources.SessionID == "" || sources.RootID == "" {
		return nil, fmt.Errorf("handoff evidence has an invalid boundary")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result []HandoffEvidenceView
	seen := make(map[string]bool)
	var total int64
	add := func(kind, id, text string, failed bool) error {
		if id == "" || seen[id] || len(result) >= 128 || int64(len(text)) > 32*1024*1024-total {
			return fmt.Errorf("handoff evidence repeats a source or exceeds safety limits")
		}
		seen[id] = true
		total += int64(len(text))
		result = append(result, HandoffEvidenceView{Kind: kind, MessageID: id, Text: text, Failed: failed})
		return nil
	}
	if len(sources.NativeRoots)+len(sources.NativeChildren) != 0 {
		native, err := s.SnapshotNativeEvidence(ctx, sources.SessionID, sources.RootID, sources.NativeRoots, sources.NativeChildren)
		if err != nil {
			return nil, err
		}
		for _, item := range native {
			if err := add("native", item.MessageID, item.Text, false); err != nil {
				return nil, err
			}
		}
	}
	if len(sources.MCPRoots)+len(sources.MCPChildren) != 0 {
		mcp, err := s.SnapshotMCPEvidence(ctx, sources.SessionID, sources.RootID, sources.MCPRoots, sources.MCPChildren)
		if err != nil {
			return nil, err
		}
		for _, item := range mcp {
			if err := add("mcp", item.MessageID, item.Text, false); err != nil {
				return nil, err
			}
		}
	}
	if len(sources.Controls)+len(sources.ChildControls) != 0 {
		controls, err := s.SnapshotControlEvidence(ctx, sources.SessionID, sources.RootID, sources.Controls, sources.ChildControls)
		if err != nil {
			return nil, err
		}
		for _, item := range controls {
			if err := add("control", item.MessageID, item.Text, item.Failed); err != nil {
				return nil, err
			}
		}
	}
	for _, ref := range sources.Delegations {
		if ref.SessionID != sources.SessionID || ref.ParentID == sources.RootID {
			return nil, fmt.Errorf("handoff nested delegation has an invalid boundary")
		}
		actual, text, err := s.SnapshotExactDelegation(ctx, ref.SessionID, ref.ParentID, ref.MessageID)
		if err != nil || actual != ref {
			return nil, fmt.Errorf("handoff nested delegation is unavailable or changed")
		}
		if err := add("delegation", ref.MessageID, text, false); err != nil {
			return nil, err
		}
	}
	if len(sources.WardReads) != 0 {
		ward, err := s.SnapshotWardReadEvidence(ctx, sources.SessionID, sources.RootID, sources.WardReads)
		if err != nil {
			return nil, err
		}
		for _, item := range ward {
			if err := add("ward_read", item.MessageID, item.Text, item.Failed); err != nil {
				return nil, err
			}
		}
	}
	if len(sources.Feeds) != 0 {
		if len(sources.Readers) == 0 || sources.Readers[0].SessionID != sources.SessionID || sources.Readers[0].ExecutionID != sources.RootID {
			return nil, fmt.Errorf("handoff feed evidence has an invalid root")
		}
		feeds, err := s.SnapshotFeedEvidence(ctx, sources.Feeds, sources.Readers, sources.Origins)
		if err != nil {
			return nil, err
		}
		for _, item := range feeds {
			if err := add("feed", item.MessageID, item.Text, false); err != nil {
				return nil, err
			}
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].MessageID < result[j].MessageID })
	return result, ctx.Err()
}
