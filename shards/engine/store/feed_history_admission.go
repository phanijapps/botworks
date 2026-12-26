package store

import (
	"context"
	"crypto/sha256"
	"fmt"

	"zbot/zh/domain"
)

// FeedHistoryReference identifies exactly the approved page in a history snapshot.
type FeedHistoryReference struct {
	MessageID, SessionID, ExecutionID, Digest string
	RowID, Bytes                              int64
}

// FeedOriginActor is a host-recorded source execution and its original parent.
type FeedOriginActor struct {
	ExecutionID, ParentID, Agent string
	Depth                        int
}

// WithFeedHistoryAdmission rechecks all pages and each execution's visibility
// under a short SQLite write lease. bind must only bind a prepared request; it
// must never call a model, hook, event bus, or mutate session state.
func (s *Store) WithFeedHistoryAdmission(ctx context.Context, refs []FeedHistoryReference, readers []domain.Actor, origins []FeedOriginActor, bind func() error) error {
	return s.WithSourceHistoryAdmission(ctx, refs, nil, "", readers, origins, bind)
}

// WithSourceHistoryAdmission validates feed pages and root MCP occurrences
// under the same short SQLite write lease before binding a prepared request.
func (s *Store) WithSourceHistoryAdmission(ctx context.Context, refs []FeedHistoryReference, mcp []MCPHistoryReference, attemptID string, readers []domain.Actor, origins []FeedOriginActor, bind func() error) error {
	return s.WithAllSourceHistoryAdmission(ctx, refs, mcp, nil, nil, false, attemptID, readers, origins, bind)
}

// WithAllSourceHistoryAdmission also rechecks guarded child MCP sources.
func (s *Store) WithAllSourceHistoryAdmission(ctx context.Context, refs []FeedHistoryReference, mcp []MCPHistoryReference, childMCP []ChildMCPHistoryReference, recipients []ChildMCPRecipient, verifyCoverage bool, attemptID string, readers []domain.Actor, origins []FeedOriginActor, bind func() error) error {
	return s.WithNativeSourceHistoryAdmission(ctx, refs, mcp, childMCP, NativeSourceHistory{}, recipients, verifyCoverage, attemptID, readers, origins, bind)
}

// NativeSourceHistory is the exact set of root and child fetches to recheck.
// Coverage flags additionally reject unrecorded historical occurrences.
type NativeSourceHistory struct {
	Delegations                []ExactDelegationReference
	HandoffManifests           []HandoffManifestReference
	SelectedHandoffs           []HandoffManifestReference
	RequireHandoffCheckpoints  bool
	RequireFinalizedHandoffs   bool
	Controls                   []ControlHistoryReference
	ControlRefusals            []ControlRefusalReference
	ChildControls              []ChildControlHistoryReference
	WardReads                  []WardReadHistoryReference
	VerifyWardReads            bool
	VerifyWardReadRecipients   bool
	VerifyChildControls        bool
	Roots                      []NativeFetchHistoryReference
	Children                   []ChildNativeFetchHistoryReference
	VerifyRoot, VerifyChildren bool
}

// WithNativeSourceHistoryAdmission validates all source references inside the
// same lease. A native receipt proves identity, not current capability policy;
// the caller must also recheck the agent, tool and recipients before binding.
func (s *Store) WithNativeSourceHistoryAdmission(ctx context.Context, refs []FeedHistoryReference, mcp []MCPHistoryReference, childMCP []ChildMCPHistoryReference, native NativeSourceHistory, recipients []ChildMCPRecipient, verifyCoverage bool, attemptID string, readers []domain.Actor, origins []FeedOriginActor, bind func() error) error {
	if native.RequireFinalizedHandoffs && (!native.RequireHandoffCheckpoints || len(native.HandoffManifests) == 0) {
		return fmt.Errorf("finalized handoff admission requires checkpointed manifests")
	}
	if len(refs) == 0 && len(mcp) == 0 && len(childMCP) == 0 && len(native.Delegations) == 0 && len(native.HandoffManifests) == 0 && !native.RequireHandoffCheckpoints && len(native.Controls) == 0 && len(native.ControlRefusals) == 0 && len(native.ChildControls) == 0 && len(native.WardReads) == 0 && !native.VerifyWardReads && !native.VerifyWardReadRecipients && !native.VerifyChildControls && len(native.Roots) == 0 && len(native.Children) == 0 && !native.VerifyRoot && !native.VerifyChildren && len(recipients) == 0 && !verifyCoverage {
		return bind()
	}
	if len(refs) > 128 || len(native.HandoffManifests) > 128 || len(mcp)+len(childMCP)+len(native.Delegations)+len(native.Controls)+len(native.ControlRefusals)+len(native.ChildControls)+len(native.WardReads)+len(native.Roots)+len(native.Children) > 128 || len(recipients) > 128 || len(readers) == 0 || len(readers) > 16 || len(origins) > 128 {
		return fmt.Errorf("feed history exceeds safe admission limits; review saved work and narrow the task")
	}
	if native.RequireHandoffCheckpoints && (len(native.HandoffManifests) == 0 || len(native.HandoffManifests) != len(native.Delegations)) {
		return fmt.Errorf("a handoff intent checkpoint is required for every delegation")
	}
	var sourceBytes int64
	for _, ref := range native.WardReads {
		if ref.Bytes < 0 || ref.Bytes > 32*1024*1024 {
			return fmt.Errorf("ward read history exceeds admission limits")
		}
		sourceBytes += ref.Bytes
	}
	for _, ref := range native.Delegations {
		if ref.Bytes < 0 || ref.Bytes > delegationExactMaxBytes {
			return fmt.Errorf("delegation history exceeds admission limits")
		}
		sourceBytes += ref.Bytes
	}
	for _, ref := range native.Controls {
		if ref.Bytes < 0 || ref.Bytes > 8192 {
			return fmt.Errorf("control history exceeds admission limits")
		}
		sourceBytes += ref.Bytes
	}
	for _, item := range native.ChildControls {
		if item.Reference.Bytes < 0 || item.Reference.Bytes > 8192 {
			return fmt.Errorf("child control history exceeds admission limits")
		}
		sourceBytes += item.Reference.Bytes
	}
	for _, ref := range mcp {
		if ref.Bytes < 0 || ref.Bytes > 32*1024*1024 {
			return fmt.Errorf("MCP source history exceeds admission limits")
		}
		sourceBytes += ref.Bytes
	}
	for _, item := range childMCP {
		if item.Reference.Bytes < 0 || item.Reference.Bytes > 32*1024*1024 {
			return fmt.Errorf("MCP source history exceeds admission limits")
		}
		sourceBytes += item.Reference.Bytes
	}
	for _, ref := range native.Roots {
		if ref.Bytes < 0 || ref.Bytes > 32*1024*1024 {
			return fmt.Errorf("native fetch history exceeds admission limits")
		}
		sourceBytes += ref.Bytes
	}
	for _, item := range native.Children {
		if item.Reference.Bytes < 0 || item.Reference.Bytes > 32*1024*1024 {
			return fmt.Errorf("child native fetch history exceeds admission limits")
		}
		sourceBytes += item.Reference.Bytes
	}
	if sourceBytes > 32*1024*1024 {
		return fmt.Errorf("source history exceeds admission limits")
	}
	total := sourceBytes
	for _, ref := range refs {
		if ref.RowID <= 0 || ref.Bytes < 0 || ref.Bytes > maxFeedHistoryBytes || len(ref.Digest) != sha256.Size*2 {
			return fmt.Errorf("feed history lacks an approved snapshot")
		}
		total += ref.Bytes
		if total > 32*1024*1024 {
			return fmt.Errorf("feed history exceeds safe admission memory limits")
		}
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("store: feed admission connection: %w", err)
	}
	defer func() { _ = conn.Close() }()
	// Do not hold the registry admission lease behind a long SQLite writer.
	// Restore the pool's normal wait before returning this connection.
	if _, err = conn.ExecContext(ctx, `PRAGMA busy_timeout=1000`); err != nil {
		return fmt.Errorf("store: configure feed admission: %w", err)
	}
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA busy_timeout=5000`) }() //nolint:errcheck // best-effort pool reset
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("store: feed admission unavailable: %w", err)
	}
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK") }() //nolint:errcheck // cleanup after commit or failure
	root, err := feedAdmissionReaders(ctx, conn, readers)
	if err != nil {
		return err
	}
	if native.RequireFinalizedHandoffs {
		selected, err := fullHandoffSelections(ctx, conn, root.SessionID, root.ExecutionID)
		if err != nil || len(selected) != len(native.SelectedHandoffs) {
			return fmt.Errorf("handoff selection coverage is unavailable or changed")
		}
		byID := make(map[string]HandoffManifestReference, len(selected))
		for _, ref := range selected {
			byID[ref.Delegation.MessageID] = ref
		}
		for _, ref := range native.SelectedHandoffs {
			if byID[ref.Delegation.MessageID] != ref {
				return fmt.Errorf("handoff selection changed before admission")
			}
		}
	}
	if err = validateMCPHistoryAdmission(ctx, conn, root, attemptID, mcp); err != nil {
		return err
	}
	if err = validateChildMCPHistoryAdmission(ctx, conn, root, attemptID, childMCP); err != nil {
		return err
	}
	if err = validateControlAdmission(ctx, conn, root, attemptID, native.Controls, native.ControlRefusals); err != nil {
		return err
	}
	if err = validateChildControlAdmission(ctx, conn, root, attemptID, native.ChildControls, native.VerifyChildControls); err != nil {
		return err
	}
	if err = validateNativeFetchAdmission(ctx, conn, root, attemptID, native.Roots, native.VerifyRoot); err != nil {
		return err
	}
	if err = validateChildNativeFetchAdmission(ctx, conn, root, attemptID, native.Children, native.VerifyChildren); err != nil {
		return err
	}
	if err = validateChildMCPRecipientAdmission(ctx, conn, root, attemptID, recipients, verifyCoverage); err != nil {
		return err
	}
	if err = validateWardReadRecipientCoverage(ctx, conn, root, attemptID, native.WardReads, recipients, native.VerifyWardReadRecipients, verifyCoverage); err != nil {
		return err
	}

	originMap := make(map[string]FeedOriginActor, len(origins))
	for _, actor := range origins {
		if old, exists := originMap[actor.ExecutionID]; actor.ExecutionID == "" || (exists && old != actor) {
			return fmt.Errorf("feed history has an invalid source chain")
		}
		originMap[actor.ExecutionID] = actor
	}
	if err = validateWardReadAdmission(ctx, conn, root, attemptID, native.WardReads, native.VerifyWardReads, originMap); err != nil {
		return err
	}
	seenDelegations := make(map[string]bool, len(native.Delegations))
	for _, ref := range native.Delegations {
		if ref.SessionID != root.SessionID || ref.MessageID == "" || seenDelegations[ref.MessageID] {
			return fmt.Errorf("delegation history has an invalid identity")
		}
		seenDelegations[ref.MessageID] = true
		if _, _, err := feedAdmissionOrigin(ctx, conn, root, ref.ParentID, originMap); err != nil {
			return fmt.Errorf("delegation history parent chain cannot be reauthorized: %w", err)
		}
		if err := validateExactDelegation(ctx, conn, ref); err != nil {
			return err
		}
	}
	if _, err = collectFeedEvidence(ctx, conn, root, readers, refs, originMap); err != nil {
		return err
	}
	var manifestBytes int64
	seenManifests := make(map[string]bool, len(native.HandoffManifests))
	for _, ref := range native.HandoffManifests {
		if ref.Bytes < 0 || ref.Bytes > delegationExactMaxBytes-manifestBytes || seenManifests[ref.Delegation.MessageID] {
			return fmt.Errorf("handoff manifests repeat an occurrence or exceed admission limits")
		}
		manifestBytes += ref.Bytes
		seenManifests[ref.Delegation.MessageID] = true
		if err := validateHandoffManifestAdmission(ctx, conn, root, ref, refs, mcp, childMCP, native); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = bind(); err != nil {
		return err
	}
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("store: commit feed admission: %w", err)
	}
	return nil
}

// feedAdmissionReaders verifies the execution chain and derives root authority
// from stored execution records instead of trusting caller-supplied role flags.
func feedAdmissionReaders(ctx context.Context, conn queryer, readers []domain.Actor) (domain.Actor, error) {
	root := readers[0]
	if root.SessionID == "" || root.ExecutionID == "" {
		return domain.Actor{}, domain.ErrStateForbidden
	}
	var isRoot bool
	if err := conn.QueryRowContext(ctx, `SELECT parent_id IS NULL AND delegation='root' FROM executions WHERE id=? AND session_id=?`, root.ExecutionID, root.SessionID).Scan(&isRoot); err != nil || !isRoot {
		return domain.Actor{}, domain.ErrStateForbidden
	}
	root.Orchestrator = true
	parent := root.ExecutionID
	for _, actor := range readers[1:] {
		var storedParent, storedAgent, delegation string
		if actor.SessionID != root.SessionID || actor.ExecutionID == "" || actor.Agent == "" {
			return domain.Actor{}, domain.ErrStateForbidden
		}
		if err := conn.QueryRowContext(ctx, `SELECT COALESCE(parent_id,''), agent, delegation FROM executions WHERE id=? AND session_id=?`, actor.ExecutionID, actor.SessionID).Scan(&storedParent, &storedAgent, &delegation); err != nil || storedParent != parent || storedAgent != actor.Agent || delegation != actor.Agent {
			return domain.Actor{}, domain.ErrStateForbidden
		}
		parent = actor.ExecutionID
	}
	return root, nil
}
