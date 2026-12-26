package eino

import (
	"context"
	"fmt"

	"zbot/shard/engine/providers"
	"zbot/zh/domain"
)

func (a *Adapter) resolveRunProvider(ctx context.Context, in runInput) (providers.Provider, string, error) {
	provider, token, err := a.provStore.ResolvedLookup(ctx, in.providerName)
	if err != nil {
		return provider, "", fmt.Errorf("engine: provider %q: %w", in.providerName, err)
	}
	return provider, token, nil
}

func (a *Adapter) bindRunProvider(ctx context.Context, in *runInput, expected, expectedTier string) (providers.Provider, string, error) {
	provider, token, err := a.resolveRunProvider(ctx, *in)
	if err != nil {
		return provider, "", err
	}
	fingerprint := providers.Fingerprint(provider)
	if expected != "" && providers.RoutingFingerprint(provider) != expected {
		return provider, "", fmt.Errorf("engine: selected provider changed during analysis; start the goal again")
	}
	in.routingRootFingerprint = fingerprint
	// Read one catalog snapshot so a refresh cannot mix two locality checks.
	actualTier := a.modelTier(provider, in.modelID)
	if in.localOnly && actualTier != "local" {
		return provider, "", fmt.Errorf("local-only policy: resolved provider is not a known local model")
	}
	// Unknown locality is restricted too: it cannot authorize cloud work.
	in.rootLocal = actualTier != "cloud"
	in.rootTier = actualTier
	if expectedTier != "" && actualTier != expectedTier {
		return provider, "", fmt.Errorf("engine: selected model locality changed during analysis; start the goal again")
	}
	return provider, token, nil
}

func (a *Adapter) modelTier(provider providers.Provider, model string) string {
	if a.resolvedModelTier != nil {
		if tier := a.resolvedModelTier(provider, model); tier == "local" || tier == "cloud" {
			return tier
		}
		return "unknown"
	}
	if a.resolvedLocalModel != nil && a.resolvedLocalModel(provider, model) {
		return "local"
	}
	if a.resolvedCloudModel != nil && a.resolvedCloudModel(provider, model) {
		return "cloud"
	}
	return "unknown"
}

// SetResolvedModelTier reads the model's effective locality in one lookup.
func (a *Adapter) SetResolvedModelTier(fn func(providers.Provider, string) string) {
	a.resolvedModelTier = fn
}

// SetResolvedLocalModel validates the exact provider snapshot used to send.
func (a *Adapter) SetResolvedLocalModel(fn func(providers.Provider, string) bool) {
	a.resolvedLocalModel = fn
}

// SetResolvedCloudModel binds cloud permission to the exact provider snapshot.
func (a *Adapter) SetResolvedCloudModel(fn func(providers.Provider, string) bool) {
	a.resolvedCloudModel = fn
}

func initializeModelSelection(in *runInput, req domain.GoalRequest) {
	in.assignments, in.modelSource, in.modelReason = req.ModelAssignments, req.ModelSource, req.ModelReason
	in.localOnly = req.LocalOnly
	in.attemptID = new(string)
	in.attemptStartSeq = new(int64)
	in.historyPolicy = &historyPolicy{}
	if in.modelSource == "" && req.Model != "" {
		in.modelSource = "user"
	}
}

// SetModelProposalValidator installs the host's live catalog and policy check.
func (a *Adapter) SetModelProposalValidator(validate func(context.Context, string, domain.IntentModelProposal) error) {
	a.modelProposalValidator = validate
}

// SetPinnedModelPolicy checks whether a pinned child may run under the root's locality.
func (a *Adapter) SetPinnedModelPolicy(validate func(string, string) error) {
	a.pinnedModelPolicy = validate
}

func (a *Adapter) compactorForRun(in runInput) domain.Compactor {
	if in.localOnly || in.rootLocal || in.restrictedAfterFallback {
		return nil // fail closed until summarizer provider resolution is bound atomically
	}
	if a.compactorFor == nil {
		return nil
	}
	compactor := a.compactorFor(in.providerName, in.modelID)
	if compactor != nil && a.fallbackEligible(in) {
		return &fallbackAwareCompactor{in: in, inner: compactor}
	}
	return compactor
}

func (d delegateTool) chooseChildModel(child *runInput, pinned, stepID string) string {
	child.modelSource, child.modelReason = "inherited", ""
	if pinned != "" {
		child.modelSource = "agent_pin"
		return pinned
	}
	for _, exact := range []bool{true, false} {
		for _, p := range child.assignments {
			if p.Agent != child.agent() || (exact && (stepID == "" || p.StepID != stepID)) || (!exact && p.StepID != "") {
				continue
			}
			if d.adapter.modelProposalValidator == nil || d.adapter.modelProposalValidator(d.ctx, child.routingRoot, p) != nil {
				child.modelSource, child.modelReason = "fallback", "Assignment rejected by current model policy; inherited parent model."
				continue
			}
			child.modelSource, child.modelReason = "intent", "Selected for the task by intent analysis."
			return p.Model
		}
	}
	return ""
}
