package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"zbot/daemon/server/apigen"
	"zbot/daemon/skillhub"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

var onboardingName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
var onboardingFingerprint = regexp.MustCompile(`^[a-f0-9]{64}$`)
var onboardingOperation = regexp.MustCompile(`^[a-f0-9-]{36}$`)

func (s *Server) onboardingPath() string {
	return filepath.Join(s.homeDir(), "ui", "onboarding.json")
}

func (s *Server) onboardingState() (apigen.OnboardingState, error) {
	state := apigen.OnboardingState{Status: "available"}
	raw, err := os.ReadFile(s.onboardingPath())
	if err == nil {
		var stored apigen.OnboardingUpdate
		if err := json.Unmarshal(raw, &stored); err != nil {
			return state, err
		}
		state.Status, state.Revision = apigen.OnboardingStateStatus(stored.Status), stored.Revision
		state.Agent, state.Model, state.OperationId, state.Fingerprint = stored.Agent, stored.Model, stored.OperationId, stored.Fingerprint
	} else if !errors.Is(err, os.ErrNotExist) {
		return state, err
	} else {
		if s.store != nil && (len(s.store.List()) > 0 || len(s.store.HistoricalAccountNames()) > 0) {
			state.Status = "existing"
		}
		for _, agent := range s.reg.Snapshot().Agents {
			if agent.Type == registry.AgentWard || filepath.Base(agent.Path) != agent.Name+".example.yaml" {
				state.Status = "existing"
				break
			}
		}
		if s.db != nil {
			sessions, err := s.db.ListSessions(200)
			if err != nil {
				return state, err
			}
			for _, session := range sessions {
				if session.ID != "default" || session.HasMessages {
					state.Status = "existing"
					break
				}
			}
		}
	}
	catalog, err := skillhub.StarterCollections()
	if err != nil {
		return state, err
	}
	s.reg.RefreshSharedSkills()
	installed := s.reg.Snapshot().Skills
	state.Collections = make([]apigen.OnboardingCollection, 0, len(catalog))
	for _, collection := range catalog {
		view := apigen.OnboardingCollection{Name: collection.Name, Description: collection.Description, Icon: collection.Icon, Recommended: collection.Recommended}
		for _, skill := range collection.Skills {
			_, exists := installed[skill.Name]
			view.Skills = append(view.Skills, apigen.OnboardingSkill{Name: skill.Name, Label: skill.Label, Description: skill.Description,
				Source: skill.Source, RuntimeNote: skill.RuntimeNote, Installed: exists})
		}
		state.Collections = append(state.Collections, view)
	}
	return state, nil
}

func onboardingOperator(r *http.Request) bool {
	for _, header := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP"} {
		if len(r.Header.Values(header)) != 0 {
			return false
		}
	}
	return connectorLocalRequest(r) && (r.Header.Get("Origin") == "" || connectorSameOrigin(r))
}

func (s *Server) onboardingAvailable(w http.ResponseWriter) bool {
	w.Header().Set("Cache-Control", "no-store")
	if s.reg == nil || s.wards == nil {
		writeError(w, 503, "unavailable", "Assistant setup unavailable")
		return false
	}
	return true
}

// GetOnboarding reads the first-run progress and embedded skill catalog.
func (s *Server) GetOnboarding(w http.ResponseWriter, r *http.Request) {
	if !s.onboardingAvailable(w) {
		return
	}
	s.onboardingMu.Lock()
	defer s.onboardingMu.Unlock()
	state, err := s.onboardingState()
	if err != nil {
		writeError(w, 503, "unavailable", "Could not read assistant setup")
		return
	}
	state.Operator = onboardingOperator(r)
	if !state.Operator {
		state.Agent = nil
		state.Model = nil
		state.OperationId = nil
		state.Fingerprint = nil
	}
	writeJSON(w, 200, state)
}

// PutOnboarding updates a small durable progress record using compare-and-swap.
// Personal profile content belongs only to the committed agent instructions.
func (s *Server) PutOnboarding(w http.ResponseWriter, r *http.Request) {
	if !s.onboardingAvailable(w) {
		return
	}
	if !onboardingOperator(r) {
		writeError(w, 403, "loopback_required", "Finish setup on the host computer")
		return
	}
	var req apigen.OnboardingUpdate
	if !decodeBoundedJSON(w, r, 4096, &req) {
		return
	}
	if !req.Status.Valid() || req.Revision < 0 || len(derefStr(req.Model)) > 384 ||
		(req.Agent != nil && !onboardingName.MatchString(*req.Agent)) ||
		(req.OperationId != nil && !onboardingOperation.MatchString(*req.OperationId)) ||
		(req.Agent == nil) != (req.OperationId == nil) || (req.Agent == nil) != (req.Fingerprint == nil) ||
		(req.Fingerprint != nil && !onboardingFingerprint.MatchString(*req.Fingerprint)) {
		writeError(w, 400, "invalid_setup", "Invalid setup progress")
		return
	}
	s.onboardingMu.Lock()
	defer s.onboardingMu.Unlock()
	state, err := s.onboardingState()
	if err != nil {
		writeError(w, 503, "unavailable", "Could not read assistant setup")
		return
	}
	if req.Revision != state.Revision {
		writeError(w, 409, "setup_changed", "Setup changed in another window. Reload and resume.")
		return
	}
	if req.Status == "skipped" && (state.Status == "in_progress" || state.Status == "skipped") && state.Agent != nil {
		req.Agent, req.Model, req.OperationId, req.Fingerprint = state.Agent, state.Model, state.OperationId, state.Fingerprint
	}
	if req.Status == "in_progress" && state.Status == "skipped" && state.Agent != nil && req.Agent == nil && (req.ResetPending == nil || !*req.ResetPending) {
		req.Agent, req.Model, req.OperationId, req.Fingerprint = state.Agent, state.Model, state.OperationId, state.Fingerprint
	}
	sameOperation := derefStr(req.Agent) == derefStr(state.Agent) &&
		derefStr(req.OperationId) == derefStr(state.OperationId) && derefStr(req.Fingerprint) == derefStr(state.Fingerprint) &&
		derefStr(req.Model) == derefStr(state.Model)
	if (state.Status == "in_progress" || state.Status == "skipped") && state.Agent != nil && req.Status == "in_progress" && !sameOperation {
		if req.ResetPending == nil || !*req.ResetPending || req.Agent != nil {
			writeError(w, 409, "setup_changed", "Resume the pending assistant setup before choosing another")
			return
		}
		// A committed operation must be recovered, not abandoned.
		setup, ok := s.wards.(domain.WardAgentSetup)
		if !ok {
			writeError(w, 503, "unavailable", "Ward setup unavailable")
			return
		}
		_, release := s.wardMutation(w)
		if release == nil {
			return
		}
		defer release()
		done, err := setup.ConfirmWardSetup(r.Context(), domain.WardSetupRequest{Ward: derefStr(state.Agent), Agent: derefStr(state.Agent), Action: "create", Fingerprint: derefStr(state.Fingerprint), OperationID: derefStr(state.OperationId)})
		_, exists := s.reg.Snapshot().Agents[derefStr(state.Agent)]
		if err != nil || (done && exists) {
			writeError(w, 409, "setup_unconfirmed", "Finish the saved assistant before starting over.")
			return
		}
	}
	if req.Status == "in_progress" && req.Model != nil && !sameOperation && !s.onboardingModelAvailable(*req.Model) {
		writeError(w, 400, "invalid_model", "Choose an available chat model before continuing.")
		return
	}
	req.ResetPending = nil
	if req.Status == "completed" {
		agent, exists := s.reg.Snapshot().Agents[derefStr(req.Agent)]
		setup, supported := s.wards.(domain.WardAgentSetup)
		if !supported || !exists || agent.Type != registry.AgentWard || agent.Ward != derefStr(req.Agent) ||
			!sameOperation || req.Fingerprint == nil {
			writeError(w, 400, "invalid_setup", "Complete the assistant before finishing setup")
			return
		}
		_, release := s.wardMutation(w)
		if release == nil {
			return
		}
		defer release()
		done, err := setup.ConfirmWardSetup(r.Context(), domain.WardSetupRequest{
			Ward: agent.Ward, Agent: agent.Name, Action: "create", Fingerprint: derefStr(req.Fingerprint), OperationID: derefStr(req.OperationId),
		})
		if err != nil || !done {
			writeError(w, 409, "setup_unconfirmed", "Could not confirm the original assistant setup. Retry before continuing.")
			return
		}
	}

	req.Revision++
	if err := saveOnboarding(s.onboardingPath(), req); err != nil {
		writeError(w, 503, "unavailable", "Could not save assistant setup")
		return
	}
	state.Status, state.Revision, state.Agent, state.Model, state.OperationId, state.Fingerprint = apigen.OnboardingStateStatus(req.Status), req.Revision, req.Agent, req.Model, req.OperationId, req.Fingerprint
	state.Operator = true
	writeJSON(w, 200, state)
}

func (s *Server) onboardingModelAvailable(model string) bool {
	provider, id, ok := strings.Cut(model, "/")
	if !ok || s.store == nil || s.catalog == nil {
		return false
	}
	configured, err := s.store.Lookup(provider)
	if err != nil {
		return false
	}
	for _, candidate := range s.catalog.Snapshot().Models {
		if candidate.Provider == provider && candidate.ID == id &&
			(!configured.IsAccountBacked() || candidate.ProviderFingerprint == providers.Fingerprint(configured)) {
			return candidate.ChatEligibility(configured) != providers.NonChatModel
		}
	}
	return false
}

func saveOnboarding(path string, state apigen.OnboardingUpdate) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".onboarding-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.Sync()
}

// InstallOnboardingSkills installs exactly the selected embedded workflows.
// Existing user skill names are kept, and a retry can safely resume a partial install.
func (s *Server) InstallOnboardingSkills(w http.ResponseWriter, r *http.Request) {
	if !s.onboardingAvailable(w) {
		return
	}
	if !onboardingOperator(r) {
		writeError(w, 403, "loopback_required", "Install starter skills on the host computer")
		return
	}
	var req apigen.InstallOnboardingSkillsJSONBody
	if !decodeBoundedJSON(w, r, 8192, &req) {
		return
	}
	catalog, err := skillhub.StarterCollections()
	if err != nil {
		writeError(w, 503, "unavailable", "Starter catalog unavailable")
		return
	}
	available := map[string]skillhub.StarterSkill{}
	for _, collection := range catalog {
		for _, skill := range collection.Skills {
			available[skill.Name] = skill
		}
	}
	seen := map[string]bool{}
	for _, name := range req.Skills {
		if _, ok := available[name]; !ok || seen[name] {
			writeError(w, 400, "invalid_skill", "Select skills from the bundled catalog")
			return
		}
		seen[name] = true
	}
	s.onboardingMu.Lock()
	defer s.onboardingMu.Unlock()
	s.reg.RefreshSharedSkills()
	out := apigen.SkillInstallResult{Results: make([]apigen.SkillInstallOutcome, 0, len(req.Skills))}
	for _, name := range req.Skills {
		if _, exists := s.reg.Snapshot().Skills[name]; exists {
			message := "Existing skill kept"
			out.Results = append(out.Results, apigen.SkillInstallOutcome{Name: name, Status: statusSkipped, Message: &message})
			continue
		}
		item := available[name]
		out.Results = append(out.Results, s.installSkillBundle(name, skillhub.StarterFiles(item), &registry.ProvenanceInput{
			Origin: registry.OriginImport, Source: fmt.Sprintf("botworks-starter/v1/%s", strings.TrimSpace(name)),
		}))
	}
	writeJSON(w, 200, out)
}
