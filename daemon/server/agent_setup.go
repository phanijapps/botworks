package server

import (
	"fmt"
	"net/http"
	"strings"

	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// InspectAgentSetup reports safe recovery choices before the wizard writes its draft.
func (s *Server) InspectAgentSetup(w http.ResponseWriter, r *http.Request) {
	var req apigen.AgentSetupLocation
	if !decodeBoundedJSON(w, r, 32<<10, &req) {
		return
	}
	setup, ok := s.wards.(domain.WardAgentSetup)
	if !ok || s.reg == nil {
		writeError(w, http.StatusServiceUnavailable, "wards_unavailable", "Ward setup is unavailable.")
		return
	}
	state, err := setup.InspectWardSetup(r.Context(), req.Name, derefStr(req.Path))
	if err != nil {
		writeWardLocationError(w, err)
		return
	}
	actions := make([]apigen.AgentSetupAction, 0, len(state.Actions))
	for _, action := range state.Actions {
		if action == "replace" && s.wardHasAgent(req.Name) {
			continue
		}
		actions = append(actions, apigen.AgentSetupAction(action))
	}
	view := apigen.AgentSetupInspection{Path: state.Path, Fingerprint: state.Fingerprint, Actions: actions,
		LocalOnly: state.LocalOnly, LocalityUnknown: state.LocalityUnknown, HasInstructions: state.HasInstructions}
	view.InheritedSoul = s.inheritedAgentSoul("")
	if state.Message != "" {
		view.Message = &state.Message
	}
	if state.RegisteredPath != "" {
		view.RegisteredPath = &state.RegisteredPath
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) wardHasAgent(ward string) bool {
	for _, agent := range s.reg.Snapshot().Agents {
		if agent.Ward == ward {
			return true
		}
	}
	return false
}

// CommitAgentSetup applies the confirmed setup and publishes the agent manifest.
func (s *Server) CommitAgentSetup(w http.ResponseWriter, r *http.Request) {
	var req apigen.AgentSetupCommit
	if !decodeBoundedJSON(w, r, maxAgentRequestBytes, &req) {
		return
	}
	if req.OnboardingRevision != nil {
		if !onboardingOperator(r) || s.reg == nil {
			writeError(w, 403, "loopback_required", "Finish setup on the host computer")
			return
		}
		s.onboardingMu.Lock()
		defer s.onboardingMu.Unlock()
		progress, err := s.onboardingState()
		if err != nil || progress.Status != "in_progress" || progress.Revision != *req.OnboardingRevision ||
			derefStr(progress.Agent) != req.Agent.Name || derefStr(progress.Agent) != req.Location.Name ||
			derefStr(progress.Model) != derefStr(req.Agent.Model) || derefStr(progress.OperationId) != req.OperationId ||
			derefStr(progress.Fingerprint) != req.Fingerprint || req.Action != "create" || derefStr(req.Location.Path) != "" {
			writeError(w, 409, "setup_changed", "The first-run setup reservation changed. Resume setup.")
			return
		}
	}
	setup, ok := s.wards.(domain.WardAgentSetup)
	if !ok || s.reg == nil {
		writeError(w, http.StatusServiceUnavailable, "wards_unavailable", "Ward setup is unavailable.")
		return
	}
	if !agentSoulInputOK(w, req.Agent.Soul, req.Agent.OperatingInstructions) {
		return
	}
	// The legacy ward-backed shape keeps its mode independently of Soul storage.
	authored := req.Agent.OperatingInstructions != nil
	spec := agentSpecFromCreate(req.Agent)
	if err := s.validateAgentEffort(spec.Model, spec.ReasoningEffort); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_reasoning_effort", err.Error())
		return
	}
	if spec.WardPrompt && nestedSoul(req.Agent.OperatingInstructions) != nil &&
		*spec.OperatingInstructions == (registry.OperatingInstructions{}) {
		authored = false
	}

	if spec.Type != registry.AgentWard || strings.TrimSpace(spec.Ward) != req.Location.Name || (!authored && !spec.WardPrompt) || (authored && spec.WardPrompt) {
		writeError(w, http.StatusBadRequest, "agent_assignment", "Create a ward agent using the selected ward's instructions.")
		return
	}
	if authored {
		body := spec.OperatingInstructions
		if strings.TrimSpace(body.Goal) == "" || strings.TrimSpace(body.Workflow) == "" || strings.TrimSpace(body.Guardrails) == "" {
			writeError(w, http.StatusBadRequest, "invalid_config", "Enter a goal, workflow, and guardrails to create the agent.")
			return
		}
		spec.DefaultIfMissing = req.Agent.WardDefault == nil
		spec.GenerativeUI = req.Agent.GenerativeUi == nil || *req.Agent.GenerativeUi
	}
	_, release := s.wardMutation(w)
	if release == nil {
		return
	}
	defer release()
	op := domain.WardSetupRequest{Ward: req.Location.Name, Path: derefStr(req.Location.Path), Fingerprint: req.Fingerprint,
		Action: string(req.Action), OperationID: req.OperationId, Agent: spec.Name, Prompt: spec.SystemPrompt,
		ConfirmReplace: req.ConfirmReplace != nil && *req.ConfirmReplace, AllowRemote: req.AllowRemote != nil && *req.AllowRemote}
	if authored {
		op.Prompt = wardSetupPrompt(spec)
	}
	completed, err := setup.CompletedWardSetup(r.Context(), op)
	if err != nil {
		writeWardLocationError(w, err)
		return
	}
	if completed {
		agent, found := s.reg.Snapshot().Agents[spec.Name]
		if !found || agent.Ward != spec.Ward {
			writeError(w, http.StatusConflict, "ward_location_conflict", "The completed setup no longer matches this agent.")
			return
		}
		s.evictWardHosts(op.Ward)
		s.sendSetupAgent(w, agent)
		return
	}
	if req.OnboardingRevision != nil && !s.onboardingModelAvailable(spec.Model) {
		writeError(w, 409, "invalid_model", "The selected chat model is no longer available. Choose another model or restore the connection.")
		return
	}
	var finish func(bool) error
	var setupErr error
	agent, err := s.reg.CreateAgentWithSetup(spec, func(validated registry.AgentSpec) (func() error, error) {
		op.ManifestDigest, setupErr = registry.AgentSetupManifestDigest(validated)
		if setupErr != nil {
			return nil, setupErr
		}
		if op.Action == "replace" && s.wardHasAgent(op.Ward) {
			setupErr = fmt.Errorf("%w: other agents still use this ward", domain.ErrWardLocationConflict)
		} else {
			finish, setupErr = setup.PrepareWardSetup(r.Context(), op)
		}
		if setupErr != nil {
			return nil, setupErr
		}
		return func() error { return finish(false) }, nil
	})
	if setupErr != nil {
		writeWardLocationError(w, setupErr)
		return
	}
	if err != nil {
		writeRegistryError(w, err, registry.KindAgent)
		return
	}
	if err := finish(true); err != nil {
		writeError(w, http.StatusInternalServerError, "setup_finalize", "The agent was saved. Retry to finish ward setup.")
		return
	}
	s.evictWardHosts(op.Ward)
	s.sendSetupAgent(w, agent)
}

func (s *Server) evictWardHosts(ward string) {
	if s.wardEvictor != nil {
		s.wardEvictor(ward)
	}
	if gate, ok := s.chat.(vaultDeletionGate); ok {
		gate.EvictWard(ward)
	}
}

func (s *Server) sendSetupAgent(w http.ResponseWriter, agent registry.AgentSpec) {
	if files, ok := s.wards.(domain.WardRuntimeFiles); ok && agent.WardPrompt {
		prompt, err := files.ReadAgentPrompt(agent.Ward, agent.Name)
		if err != nil {
			writeError(w, http.StatusConflict, "ward_prompt_unavailable", "The agent was saved. Check the ward location and its system instructions.")
			return
		}
		agent.SystemPrompt = prompt
	}
	writeJSON(w, http.StatusCreated, s.agentDetailView(agent))
}

func (s *Server) setupDraftLocality(r *http.Request, req apigen.AgentDraftRequest) (bool, error) {
	if req.SetupLocation == nil {
		return false, nil
	}
	setup, ok := s.wards.(domain.WardAgentSetup)
	if !ok {
		return true, fmt.Errorf("ward setup is unavailable")
	}
	state, err := setup.InspectWardSetup(r.Context(), req.SetupLocation.Name, derefStr(req.SetupLocation.Path))
	if err != nil {
		return true, err
	}
	if state.Fingerprint == "" || state.Fingerprint != derefStr(req.SetupFingerprint) ||
		len(state.Actions) == 0 {
		return true, fmt.Errorf("check the selected ward location before drafting")
	}
	return state.LocalOnly || state.LocalityUnknown, nil
}

// wardSetupPrompt is what a ward's SYSTEM_INSTRUCTIONS.md is born with for an
// authored agent: the agent's compiled definition — its persona and operating
// instructions, rendered — not a placeholder. (Until 2026-12-22 it was "Use
// the selected agent's operating instructions", and nothing replaced it: the
// daemon's legacy migration is for file-backed agents only, so a ward set up
// next to a 2.5 KB definition carried that sentence, and every run's prompt
// handed it to the model as ward rules.) The daemon recompiles the file at
// boot and on every agent change; an operator-edited file always wins.
func wardSetupPrompt(spec registry.AgentSpec) string {
	return domain.CompiledWardInstructions(spec.Name, spec.AuthoredPrompt())
}
