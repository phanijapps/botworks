package intent

import (
	"context"
	"fmt"

	"zbot/zh/domain"
)

// applyOrchestrator applies the bound ward's model pin when present.
func (w *Wrapper) applyOrchestrator(req *domain.GoalRequest) string {
	if w.Cfg.OrchestratorModel == nil || req.SessionID == "" {
		return ""
	}
	m := w.Cfg.OrchestratorModel(req.SessionID)
	if m != "" && req.Model == "" {
		req.Model = m
		req.ModelSource = "ward"
	}
	return m
}

func (w *Wrapper) bindRootSelection(ctx context.Context, req *domain.GoalRequest) (string, string, error) {
	wardModel := w.applyOrchestrator(req)
	if req.Agent != "" {
		spec, ok := w.snapshot().Agents[req.Agent]
		if !ok {
			return "", "", fmt.Errorf("intent: unknown agent %q", req.Agent)
		}
		req.FreezeAgentModel = true
		if req.Model == "" && spec.Model != "" {
			req.Model, req.ModelSource = spec.Model, "agent_pin"
		}
	}
	if err := w.applyLocalPolicy(req); err != nil {
		return "", "", err
	}
	if req.Model != "" && w.Cfg.BindModel != nil {
		fingerprint, tier, err := w.Cfg.BindModel(ctx, req.Model)
		if err != nil {
			return "", "", fmt.Errorf("intent: bind selected model: %w", err)
		}
		req.ProviderFingerprint = fingerprint
		req.BoundModelTier = tier
		return wardModel, tier, nil
	}
	return wardModel, "", nil
}

func (w *Wrapper) authorizeModels(ctx context.Context, req domain.GoalRequest, proposals []domain.IntentModelProposal, drops []string) ([]domain.IntentModelProposal, []string) {
	selected := req.Model
	if selected == "" && req.Agent != "" {
		selected = w.snapshot().Agents[req.Agent].Model
	}
	accepted := make([]domain.IntentModelProposal, 0, len(proposals))
	// Validate the root first so child suggestions cannot raise an
	// analyst-selected local root to cloud.
	ordered := make([]domain.IntentModelProposal, 0, len(proposals))
	for _, p := range proposals {
		if p.Agent == "root" && p.StepID == "" {
			ordered = append(ordered, p)
		}
	}
	for _, p := range proposals {
		if p.Agent != "root" || p.StepID != "" {
			ordered = append(ordered, p)
		}
	}
	for _, proposal := range ordered {
		if req.LocalOnly && (w.Cfg.ModelIsLocal == nil || !w.Cfg.ModelIsLocal(proposal.Model)) {
			drops = append(drops, "model:"+proposal.Model+": local-only ward")
			continue
		}
		if w.Cfg.ValidateModelProposal == nil {
			drops = append(drops, "model:"+proposal.Model+": validation unavailable")
			continue
		}
		validationSelection := selected
		if req.LocalOnly && validationSelection == "" {
			validationSelection = proposal.Model
		}
		if err := w.Cfg.ValidateModelProposal(ctx, validationSelection, proposal); err != nil {
			drops = append(drops, "model:"+proposal.Model+": "+err.Error())
			continue
		}
		accepted = append(accepted, proposal)
		if selected == "" && proposal.Agent == "root" && proposal.StepID == "" {
			selected = proposal.Model
		}
	}
	return accepted, drops
}

func (w *Wrapper) applyLocalPolicy(req *domain.GoalRequest) error {
	if w.Cfg.LocalOnly == nil {
		return nil
	}
	local, err := w.Cfg.LocalOnly(req.SessionID)
	if err != nil {
		return err
	}
	req.LocalOnly = local
	selected := req.Model
	if selected == "" && req.Agent != "" {
		selected = w.snapshot().Agents[req.Agent].Model
	}
	if local && selected != "" && (w.Cfg.ModelIsLocal == nil || !w.Cfg.ModelIsLocal(selected)) {
		return fmt.Errorf("session's local-only history requires a known local model; clear the session before using a cloud model")
	}
	return nil
}

func (w *Wrapper) selectRootModel(req *domain.GoalRequest, proposals []domain.IntentModelProposal) {
	if req.Model != "" {
		if req.ModelSource == "" {
			req.ModelSource = "user"
		}
		return
	}
	for _, p := range proposals {
		if p.Agent == "root" && p.StepID == "" {
			req.Model, req.ModelSource, req.ModelReason = p.Model, "intent", "Selected for the task by intent analysis."
			return
		}
	}
}
