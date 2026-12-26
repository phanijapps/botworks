package eino

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// Candidate capture is optional until full handoff admission is integrated.
// Bound synchronous copying while allowing evidence larger than a typical
// 80K-token context. The model's own input budget is checked separately.
const handoffCandidateMaxBytes = 4 * 1024 * 1024

var errHandoffCandidateLimit = errors.New("handoff evidence exceeds the safe capture limit")
var errHandoffSourceUnavailable = errors.New("handoff source snapshot is unavailable or changed")
var errHandoffIntentUnavailable = errors.New("handoff intent checkpoint is unavailable or changed")

// handoffCandidateOrExplain captures the candidate and, when it cannot be
// captured, says why at capture time: the parent's round would otherwise only
// see a missing manifest hundreds of steps later, with the cause swallowed.
func (a *Adapter) handoffCandidateOrExplain(ctx context.Context, in runInput, events chan domain.TimelineEvent) *store.HandoffEvidenceManifest {
	manifest, err := a.snapshotHandoffCandidate(ctx, in)
	if err != nil {
		a.emitStep(events, in, "engine: complete handoff evidence could not be captured ("+err.Error()+"); the compact receipt and durable reference were saved and the evidence gap will be reported")
		return nil
	}
	return manifest
}

// snapshotHandoffCandidate captures known source identities and approved
// views for later verification. It does not establish dependency completeness
// or authorize the views for a parent or a model.
func (a *Adapter) snapshotHandoffCandidate(ctx context.Context, in runInput) (*store.HandoffEvidenceManifest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p := in.historyPolicy
	if p == nil || a.st == nil {
		return nil, fmt.Errorf("handoff source history is unavailable")
	}
	p.mu.RLock()
	root := p.root
	sources := store.HandoffEvidenceSources{SessionID: in.sessionID, RootID: root.ExecutionID}
	sources.Feeds = append(sources.Feeds, p.feeds...)
	sources.MCPRoots = append(sources.MCPRoots, p.mcpRefs...)
	sources.MCPChildren = append(sources.MCPChildren, p.childMCPRefs...)
	for _, ref := range p.nativeRoots {
		sources.NativeRoots = append(sources.NativeRoots, ref)
	}
	for _, ref := range p.nativeChildren {
		sources.NativeChildren = append(sources.NativeChildren, ref)
	}
	for _, ref := range p.controlRoots {
		sources.Controls = append(sources.Controls, ref)
	}
	for _, ref := range p.controlRefusals {
		sources.ControlRefusals = append(sources.ControlRefusals, ref)
	}
	for _, ref := range p.controlChildren {
		sources.ChildControls = append(sources.ChildControls, ref)
	}
	for _, ref := range p.delegations {
		sources.Proofs = append(sources.Proofs, ref)
		if ref.ParentID != root.ExecutionID {
			sources.Delegations = append(sources.Delegations, ref)
		}
	}
	actors := append([]historyActor(nil), p.originActors...)
	for _, actor := range p.wardFailureOrigins {
		if !slices.Contains(actors, actor) {
			actors = append(actors, actor)
		}
	}
	for _, actor := range actors {
		sources.Origins = append(sources.Origins, store.FeedOriginActor{ExecutionID: actor.executionID, ParentID: actor.parentID, Agent: actor.name, Depth: actor.depth})
	}
	for _, ref := range p.wardReads {
		item := store.WardReadOccurrence{Reference: ref}
		current := ref.ExecutionID
		for current != root.ExecutionID {
			index := slices.IndexFunc(actors, func(actor historyActor) bool { return actor.executionID == current })
			if index < 0 || len(item.Origins) >= 15 {
				p.mu.RUnlock()
				return nil, fmt.Errorf("handoff ward source ancestry is unavailable")
			}
			actor := actors[index]
			item.Origins = append(item.Origins, store.FeedOriginActor{ExecutionID: actor.executionID, ParentID: actor.parentID, Agent: actor.name, Depth: actor.depth})
			current = actor.parentID
		}
		sources.WardReads = append(sources.WardReads, item)
	}
	p.mu.RUnlock()
	if root.SessionID != in.sessionID || root.ExecutionID == "" {
		return nil, fmt.Errorf("handoff root is unavailable")
	}
	var bytes int64
	reserve := func(n int64) error {
		if n < 0 || n > handoffCandidateMaxBytes-bytes {
			return errHandoffCandidateLimit
		}
		bytes += n
		return nil
	}
	for _, ref := range sources.Feeds {
		if err := reserve(ref.Bytes); err != nil {
			return nil, err
		}
	}
	for _, ref := range sources.MCPRoots {
		if err := reserve(ref.Bytes); err != nil {
			return nil, err
		}
	}
	for _, item := range sources.MCPChildren {
		if err := reserve(item.Reference.Bytes); err != nil {
			return nil, err
		}
	}
	for _, ref := range sources.NativeRoots {
		if err := reserve(ref.Bytes); err != nil {
			return nil, err
		}
	}
	for _, item := range sources.NativeChildren {
		if err := reserve(item.Reference.Bytes); err != nil {
			return nil, err
		}
	}
	for _, ref := range sources.Controls {
		if err := reserve(ref.Bytes); err != nil {
			return nil, err
		}
	}
	for _, item := range sources.ChildControls {
		if err := reserve(item.Reference.Bytes); err != nil {
			return nil, err
		}
	}
	for _, ref := range sources.Delegations {
		if err := reserve(ref.Bytes); err != nil {
			return nil, err
		}
	}
	for _, item := range sources.WardReads {
		if err := reserve(item.Reference.Bytes); err != nil {
			return nil, err
		}
	}
	sources.Readers = append(sources.Readers, root)
	for _, actor := range in.historyActors {
		sources.Readers = append(sources.Readers, domain.Actor{SessionID: in.sessionID, ExecutionID: actor.executionID, Agent: actor.name})
	}
	manifest := &store.HandoffEvidenceManifest{Sources: sources}
	if len(sources.Feeds)+len(sources.MCPRoots)+len(sources.MCPChildren)+len(sources.NativeRoots)+len(sources.NativeChildren)+len(sources.Controls)+len(sources.ChildControls)+len(sources.Delegations)+len(sources.WardReads) != 0 {
		views, err := a.st.SnapshotHandoffEvidence(ctx, sources)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("%w: %w", errHandoffSourceUnavailable, err)
		}
		manifest.Views = views
	}
	attempt := in.attemptID
	if in.isChild {
		attempt = in.sourceAttemptID
	}
	if attempt != nil {
		if *attempt == "" {
			return nil, errHandoffIntentUnavailable
		}
		checkpoint, err := a.st.SnapshotHandoffIntentCheckpoint(ctx, in.sessionID, *attempt)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("%w: %w", errHandoffIntentUnavailable, err)
		}
		manifest.Intents = &checkpoint
	}
	return manifest, nil
}
