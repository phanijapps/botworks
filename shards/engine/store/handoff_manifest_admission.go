package store

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"zbot/zh/domain"
)

// validateHandoffManifestAdmission binds every candidate source to the exact
// identities already checked by this admission. Completeness and current
// agent, hook, ward and MCP policy are separate caller responsibilities.
func validateHandoffManifestAdmission(ctx context.Context, db intentQueryer, root domain.Actor, expected HandoffManifestReference, feeds []FeedHistoryReference, mcp []MCPHistoryReference, childMCP []ChildMCPHistoryReference, native NativeSourceHistory) error {
	if expected.Delegation.SessionID != root.SessionID || expected.Bytes < 0 || expected.Bytes > delegationExactMaxBytes || len(expected.Digest) != 64 || !slices.Contains(native.Delegations, expected.Delegation) {
		return fmt.Errorf("handoff manifest is not bound to the admitted delegation")
	}
	actual, manifest, err := readHandoffManifest(ctx, db, root.SessionID, expected.Delegation.ParentID, expected.Delegation.MessageID)
	if err != nil || actual != expected || manifest.Sources.RootID != root.ExecutionID {
		return fmt.Errorf("handoff evidence manifest changed before admission")
	}
	if native.RequireHandoffCheckpoints && manifest.Intents == nil {
		return fmt.Errorf("handoff intent checkpoint is required")
	}
	if native.RequireFinalizedHandoffs && !manifest.RoundFinalized {
		return fmt.Errorf("handoff round is not finalized")
	}
	if manifest.Intents != nil {
		if err := validateHandoffIntentCheckpoint(ctx, db, root.SessionID, root.ExecutionID, *manifest.Intents); err != nil {
			return err
		}
		var siblings []ExactDelegationReference
		if native.RequireHandoffCheckpoints {
			siblings = native.Delegations
		}
		if err := validateHandoffKnownSources(ctx, db, root.SessionID, expected.Delegation, manifest, siblings); err != nil {
			return err
		}
	}
	return validateManifestSources(manifest.Sources, feeds, mcp, childMCP, native)
}

// sameWardIdentity reports whether two ward source identities name the same
// ward, token and policy. The host's source epoch is deliberately excluded:
// it advances whenever the ward identity is (re)issued, which can happen
// between a source being saved and its handoff being finalized, and the
// history admission leases under WithSourceIdentity(expected, false, ...),
// which does not require the same epoch.
func sameWardIdentity(a, b domain.WardSourceIdentity) bool {
	a.Epoch, b.Epoch = 0, 0
	return a == b
}

// sameNativeSource compares a native fetch reference by identity and content;
// see sameWardIdentity for why the epoch is not part of it.
func sameNativeSource(a, b NativeFetchHistoryReference) bool {
	return a.MessageID == b.MessageID && a.SessionID == b.SessionID && a.ExecutionID == b.ExecutionID && a.Agent == b.Agent && a.AttemptID == b.AttemptID &&
		a.ArgsDigest == b.ArgsDigest && a.ViewDigest == b.ViewDigest && a.FetchedAt == b.FetchedAt && a.Seq == b.Seq && a.RowID == b.RowID && a.Bytes == b.Bytes &&
		a.SourceNamed == b.SourceNamed && a.Reusable == b.Reusable && sameWardIdentity(a.Ward, b.Ward)
}

// sameWardReadSource compares a ward-read reference the same way.
func sameWardReadSource(a, b WardReadHistoryReference) bool {
	a.Ward.Epoch, b.Ward.Epoch = 0, 0
	return a == b
}

func validateManifestSources(source HandoffEvidenceSources, feeds []FeedHistoryReference, mcp []MCPHistoryReference, childMCP []ChildMCPHistoryReference, native NativeSourceHistory) error {
	for _, ref := range source.Proofs {
		if !slices.Contains(native.Delegations, ref) {
			return fmt.Errorf("handoff delegation proof was not admitted")
		}
	}
	for _, ref := range source.Delegations {
		if !slices.Contains(native.Delegations, ref) {
			return fmt.Errorf("handoff nested delegation was not admitted")
		}
	}
	for _, ref := range source.NativeRoots {
		if !slices.ContainsFunc(native.Roots, func(actual NativeFetchHistoryReference) bool { return sameNativeSource(actual, ref) }) {
			return fmt.Errorf("handoff native source was not admitted")
		}
	}
	for _, item := range source.NativeChildren {
		if !slices.ContainsFunc(native.Children, func(actual ChildNativeFetchHistoryReference) bool {
			return sameNativeSource(actual.Reference, item.Reference) && actual.RootExecutionID == item.RootExecutionID && reflect.DeepEqual(actual.Origins, item.Origins)
		}) {
			return fmt.Errorf("handoff child native source was not admitted")
		}
	}
	for _, ref := range source.MCPRoots {
		if !slices.Contains(mcp, ref) {
			return fmt.Errorf("handoff MCP source was not admitted")
		}
	}
	for _, item := range source.MCPChildren {
		if !slices.ContainsFunc(childMCP, func(actual ChildMCPHistoryReference) bool { return reflect.DeepEqual(actual, item) }) {
			return fmt.Errorf("handoff child MCP source was not admitted")
		}
	}
	for _, ref := range source.Controls {
		if !slices.Contains(native.Controls, ref) {
			return fmt.Errorf("handoff control source was not admitted")
		}
	}
	for _, ref := range source.ControlRefusals {
		if !slices.Contains(native.ControlRefusals, ref) {
			return fmt.Errorf("handoff control refusal was not admitted")
		}
	}
	for _, item := range source.ChildControls {
		if !slices.ContainsFunc(native.ChildControls, func(actual ChildControlHistoryReference) bool { return reflect.DeepEqual(actual, item) }) {
			return fmt.Errorf("handoff child control source was not admitted")
		}
	}
	for _, item := range source.WardReads {
		if !slices.ContainsFunc(native.WardReads, func(actual WardReadHistoryReference) bool { return sameWardReadSource(actual, item.Reference) }) {
			return fmt.Errorf("handoff ward source was not admitted")
		}
	}
	for _, ref := range source.Feeds {
		if !slices.Contains(feeds, ref) {
			return fmt.Errorf("handoff feed source was not admitted")
		}
	}
	return nil
}
