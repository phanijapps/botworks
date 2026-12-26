package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"zbot/daemon/chat"
	apigen "zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

const (
	maxAgentListItems    = 256
	maxAgentRequestBytes = 512 << 10
)

// ListAgents lists the configured agent roster (bounded to AgentList.maxItems)
// plus per-file load errors from ~/.zbot/agents/.
func (s *Server) ListAgents(w http.ResponseWriter, _ *http.Request) {
	snap := s.reg.Snapshot()
	names := make([]string, 0, len(snap.Agents))
	for name := range snap.Agents {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) > maxAgentListItems {
		names = names[:maxAgentListItems]
	}
	agents := make([]apigen.Agent, 0, len(names))
	for _, name := range names {
		spec := snap.Agents[name]
		agent := apigen.Agent{
			Name: spec.Name, Type: apigen.AgentType(spec.EffectiveType()), WardDefault: &spec.WardDefault, DisplayName: nilStrPtr(spec.DisplayName),
			Description: nilStrPtr(spec.Description), Model: nilStrPtr(spec.Model), ReasoningEffort: nilStrPtr(spec.ReasoningEffort),
			MaxDepth: &spec.MaxDepth, Source: nilStrPtr(spec.Path),
			Ward: nilStrPtr(spec.Ward), Folder: nilStrPtr(spec.Folder),
			PromptKind: nilStrPtr(spec.PromptKind), Compaction: nilStrPtr(spec.Compaction),
		}
		if spec.MaxSteps > 0 {
			ms := spec.MaxSteps
			agent.MaxSteps = &ms
		}
		if spec.Tools != nil {
			tools := cloneNonNilSlice(spec.Tools)
			agent.Tools = &tools
		}
		agents = append(agents, agent)
	}
	writeJSON(w, http.StatusOK, apigen.AgentList{
		Agents:     agents,
		LoadErrors: loadErrorsView(s.reg, registry.KindAgent),
	})
}

// CreateAgent writes ~/.zbot/agents/<name>.yaml atomically and returns 201 AgentDetail.
func (s *Server) CreateAgent(w http.ResponseWriter, r *http.Request) {
	var req apigen.AgentCreate
	if !decodeBoundedJSON(w, r, maxAgentRequestBytes, &req) {
		return
	}
	if !agentSoulInputOK(w, req.Soul, req.OperatingInstructions) {
		return
	}
	spec := agentSpecFromCreate(req)
	if err := s.validateAgentEffort(spec.Model, spec.ReasoningEffort); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_reasoning_effort", err.Error())
		return
	}
	if !s.validateAgentWard(w, r, spec) {
		return
	}
	if spec.WardPrompt {
		_, release := s.wardMutation(w)
		if release == nil {
			return
		}
		defer release()
	}
	var created registry.AgentSpec
	var err error
	if spec.WardPrompt {
		created, err = s.reg.CreateAgentWithPrompt(spec, s.wardPromptWriter(true))
	} else {
		created, err = s.reg.CreateAgent(spec)
	}
	if err != nil {
		writeRegistryError(w, err, registry.KindAgent)
		return
	}
	created.SystemPrompt = spec.SystemPrompt
	writeJSON(w, http.StatusCreated, s.agentDetailView(created))
}

// GetAgent returns one loaded agent's full configuration and system_prompt body.
func (s *Server) GetAgent(w http.ResponseWriter, _ *http.Request, name apigen.AgentName) {
	key := strings.TrimSpace(string(name))
	if key == "" {
		writeError(w, http.StatusBadRequest, "invalid_name", "agent name is required")
		return
	}
	spec, ok := s.reg.Snapshot().Agents[key]
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "agent "+key+" does not exist")
		return
	}
	if spec.WardPrompt {
		files, ok := s.wards.(domain.WardRuntimeFiles)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "wards_unavailable", "Ward prompt storage is unavailable.")
			return
		}
		prompt, err := files.ReadAgentPrompt(spec.Ward, key)
		if err != nil {
			writeError(w, http.StatusConflict, "ward_prompt_unavailable", "Check the ward location and its system instructions.")
			return
		}
		spec.SystemPrompt = prompt
	}
	writeJSON(w, http.StatusOK, s.agentDetailWithSource(spec))
}

// UpdateAgent replaces the named agent's runtime-enforced fields wholesale
// (PUT-over-PATCH semantics, immutable name, preserving legacy keys on disk).
func (s *Server) UpdateAgent(w http.ResponseWriter, r *http.Request, name apigen.AgentName) {
	key := strings.TrimSpace(string(name))
	if key == "" {
		writeError(w, http.StatusBadRequest, "invalid_name", "agent name is required")
		return
	}
	var req apigen.AgentUpdate
	if !decodeBoundedJSON(w, r, maxAgentRequestBytes, &req) {
		return
	}
	if !agentSoulInputOK(w, req.Soul, req.OperatingInstructions) {
		return
	}
	var patch *registry.AgentPromptPatch
	writer := s.wardPromptWriter(false)
	keepPrompt := req.SystemPrompt == nil
	if req.PromptPatch != nil {
		if req.PromptKind != nil || req.SystemPrompt != nil || req.Soul != nil || req.OperatingInstructions != nil || derefStr(req.Revision) == "" {
			writeError(w, http.StatusBadRequest, "invalid_prompt_patch", "Provide a revision and put all prompt edits inside prompt_patch.")
			return
		}
		merged := registryPromptPatch(*req.PromptPatch)
		patch = &merged
		keepPrompt = merged.SystemPrompt == nil
		writer = s.guardedWardPromptWriter(derefStr(req.PromptPatch.LegacySourceRevision))
	}
	spec := agentSpecFromUpdate(key, req)
	if current, ok := s.reg.Snapshot().Agents[key]; ok && current.WardPrompt {
		_, release := s.wardMutation(w)
		if release == nil {
			return
		}
		defer release()
	}
	updated, err := s.reg.UpdateAgent(key, spec, registry.AgentUpdateOptions{
		OperatingInstructions: agentInstructionsPatch(req.OperatingInstructions),
		PromptPatch:           patch,
		Soul:                  chooseAgentSoul(req.Soul, req.OperatingInstructions),
		Revision:              derefStr(req.Revision),
		WardDefault:           req.WardDefault,
		GenerativeUI:          req.GenerativeUi,
		ReasoningEffort:       req.ReasoningEffort,
		WritePrompt:           writer,
		KeepPrompt:            keepPrompt,
		ValidateAssignment: func(merged registry.AgentSpec) error {
			if req.ReasoningEffort != nil {
				if err := s.validateAgentEffort(merged.Model, merged.ReasoningEffort); err != nil {
					return fmt.Errorf("%w: %w", registry.ErrAgentAssignment, err)
				}
			}
			if merged.Type == registry.AgentWard {
				return s.checkWardAssignment(r.Context(), merged.Ward)
			}
			return nil
		},
	})
	if err != nil {
		if errors.Is(err, domain.ErrWardPromptRevision) {
			writeLegacyPromptConflict(w)
			return
		}
		if errors.Is(err, registry.ErrAgentRevision) {
			writeError(w, http.StatusConflict, "agent_revision_conflict", err.Error())
			return
		}
		if errors.Is(err, registry.ErrAgentAssignment) {
			writeError(w, http.StatusBadRequest, "agent_assignment", err.Error())
			return
		}
		writeRegistryError(w, err, registry.KindAgent)
		return
	}
	if req.SystemPrompt != nil {
		updated.SystemPrompt = spec.SystemPrompt
	}
	if updated.WardPrompt && req.SystemPrompt == nil {
		if files, ok := s.wards.(domain.WardRuntimeFiles); ok {
			// The metadata update succeeded. Include the prompt when its
			// file is available, without rewriting or recreating it.
			if prompt, err := files.ReadAgentPrompt(updated.Ward, key); err == nil {
				updated.SystemPrompt = prompt
			}
		}
	}
	writeJSON(w, http.StatusOK, s.agentDetailWithSource(updated))
}

// DeleteAgent removes the named agent's YAML file on disk and returns 204.
func (s *Server) DeleteAgent(w http.ResponseWriter, _ *http.Request, name apigen.AgentName) {
	key := strings.TrimSpace(string(name))
	if key == "" {
		writeError(w, http.StatusBadRequest, "invalid_name", "agent name is required")
		return
	}
	if err := s.reg.DeleteAgent(key); err != nil {
		writeRegistryError(w, err, registry.KindAgent)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeBoundedJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeError(w, http.StatusBadRequest, "invalid_request", "request body exceeds maximum size")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON: "+err.Error())
		return false
	}
	var trailing struct{}
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON: trailing data after request body")
		return false
	}
	return true
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func cloneNonNilSlice(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneStrSlicePtr(p *[]string) []string {
	if p == nil {
		return nil
	}
	return cloneNonNilSlice(*p)
}

func agentSpecFromCreate(req apigen.AgentCreate) registry.AgentSpec {
	return registry.AgentSpec{
		Name:       req.Name,
		WardPrompt: req.WardPrompt != nil && *req.WardPrompt,
		Type:       agentType(req.Type), WardDefault: req.WardDefault != nil && *req.WardDefault,
		DisplayName:           derefStr(req.DisplayName),
		Description:           derefStr(req.Description),
		SystemPrompt:          derefStr(req.SystemPrompt),
		Soul:                  derefStr(chooseAgentSoul(req.Soul, req.OperatingInstructions)),
		OperatingInstructions: agentOperatingInstructions(req.OperatingInstructions),
		Model:                 derefStr(req.Model),
		ReasoningEffort:       derefStr(req.ReasoningEffort),
		Ward:                  derefStr(req.Ward),
		Folder:                derefStr(req.Folder),
		PromptKind:            derefStr(req.PromptKind),
		Tools:                 cloneStrSlicePtr(req.Tools),
		MCPs:                  cloneStrSlicePtr(req.Mcps),
		Skills:                req.Skills,
		GenerativeUI:          req.GenerativeUi != nil && *req.GenerativeUi,
		AlayaEnabled:          req.AlayaEnabled,
		MemoryRecall:          req.MemoryRecall,
		MemoryRecallLimit:     derefInt(req.MemoryRecallLimit),
		Compaction:            derefStr(req.Compaction),
		MaxSteps:              derefInt(req.MaxSteps),
		MaxParallel:           derefInt(req.MaxParallel),
		AllowedSubagents:      cloneStrSlicePtr(req.AllowedSubagents),
	}
}

func agentSpecFromUpdate(name string, req apigen.AgentUpdate) registry.AgentSpec {
	return registry.AgentSpec{
		Name:              name,
		Type:              agentType(req.Type),
		DisplayName:       derefStr(req.DisplayName),
		Description:       derefStr(req.Description),
		SystemPrompt:      derefStr(req.SystemPrompt),
		Model:             derefStr(req.Model),
		ReasoningEffort:   derefStr(req.ReasoningEffort),
		Ward:              derefStr(req.Ward),
		Folder:            derefStr(req.Folder),
		PromptKind:        derefStr(req.PromptKind),
		Tools:             cloneStrSlicePtr(req.Tools),
		MCPs:              cloneStrSlicePtr(req.Mcps),
		Skills:            req.Skills,
		GenerativeUI:      req.GenerativeUi != nil && *req.GenerativeUi,
		AlayaEnabled:      req.AlayaEnabled,
		MemoryRecall:      req.MemoryRecall,
		MemoryRecallLimit: derefInt(req.MemoryRecallLimit),
		Compaction:        derefStr(req.Compaction),
		MaxSteps:          derefInt(req.MaxSteps),
		MaxParallel:       derefInt(req.MaxParallel),
		AllowedSubagents:  cloneStrSlicePtr(req.AllowedSubagents),
	}
}

func (s *Server) inheritedAgentSoul(kind string) *string {
	if s.agentSoul == nil {
		return nil
	}
	text, err := s.agentSoul(kind)
	if err != nil {
		return nil
	}
	return nilStrPtr(text)
}

func (s *Server) agentDetailView(spec registry.AgentSpec) apigen.AgentDetail {
	alayaEnabled, wardPrompt := spec.WantAlaya(), spec.WardPrompt
	d := apigen.AgentDetail{
		Name: spec.Name,
		Type: apigen.AgentType(spec.EffectiveType()), WardDefault: &spec.WardDefault,
		DisplayName:       nilStrPtr(spec.DisplayName),
		Description:       nilStrPtr(spec.Description),
		SystemPrompt:      spec.SystemPrompt,
		Soul:              nilStrPtr(spec.Soul),
		Revision:          nilStrPtr(registry.AgentRevision(spec)),
		InheritedSoul:     s.inheritedAgentSoul(spec.PromptKind),
		Model:             nilStrPtr(spec.Model),
		ReasoningEffort:   nilStrPtr(spec.ReasoningEffort),
		Ward:              nilStrPtr(spec.Ward),
		Folder:            nilStrPtr(spec.Folder),
		PromptKind:        nilStrPtr(spec.PromptKind),
		Skills:            spec.WantSkills(),
		MemoryRecall:      spec.MemoryRecall == nil || *spec.MemoryRecall,
		AlayaEnabled:      &alayaEnabled,
		WardPrompt:        &wardPrompt,
		GenerativeUi:      &spec.GenerativeUI,
		MemoryRecallLimit: spec.EffectiveMemoryRecallLimit(),
		Compaction:        nilStrPtr(spec.Compaction),
		Source:            nilStrPtr(spec.Path),
	}
	if body := spec.OperatingInstructions; body != nil {
		d.OperatingInstructions = &apigen.AgentOperatingInstructions{
			Goal: nilStrPtr(body.Goal), Workflow: nilStrPtr(body.Workflow), Guardrails: nilStrPtr(body.Guardrails),
			Verification: nilStrPtr(body.Verification), Identity: nilStrPtr(body.Identity),
			Procedure: nilStrPtr(body.Procedure), ToolsAndMemory: nilStrPtr(body.ToolsAndMemory),
		}
	}
	if spec.MaxSteps > 0 {
		v := spec.MaxSteps
		d.MaxSteps = &v
	}
	if spec.MaxParallel > 0 {
		v := spec.MaxParallel
		d.MaxParallel = &v
	}
	if spec.Tools != nil {
		v := cloneNonNilSlice(spec.Tools)
		d.Tools = &v
	}
	if spec.MCPs != nil {
		v := cloneNonNilSlice(spec.MCPs)
		d.Mcps = &v
	}
	if len(spec.AllowedSubagents) > 0 {
		v := cloneNonNilSlice(spec.AllowedSubagents)
		d.AllowedSubagents = &v
	}
	return d
}

func agentOperatingInstructions(body *apigen.AgentOperatingInstructions) *registry.OperatingInstructions {
	if body == nil {
		return nil
	}
	return &registry.OperatingInstructions{
		Goal: derefStr(body.Goal), Workflow: derefStr(body.Workflow), Guardrails: derefStr(body.Guardrails),
		Verification: derefStr(body.Verification), Identity: derefStr(body.Identity),
		Procedure: derefStr(body.Procedure), ToolsAndMemory: derefStr(body.ToolsAndMemory),
	}
}

func agentInstructionsPatch(body *apigen.AgentOperatingInstructions) *registry.OperatingInstructionsPatch {
	if body == nil {
		return nil
	}
	return &registry.OperatingInstructionsPatch{
		Goal: body.Goal, Workflow: body.Workflow, Guardrails: body.Guardrails,
		Verification: body.Verification, Identity: body.Identity,
		Procedure: body.Procedure, ToolsAndMemory: body.ToolsAndMemory,
	}
}

func agentType(value *apigen.AgentType) registry.AgentType {
	if value == nil {
		return ""
	}
	return registry.AgentType(*value)
}

func (s *Server) validateAgentWard(w http.ResponseWriter, r *http.Request, spec registry.AgentSpec) bool {
	if spec.Type != registry.AgentWard || registry.IsSystemAgent(spec.Name) {
		return true
	}
	return s.validateWardAssignment(w, r, strings.TrimSpace(spec.Ward))
}

func (s *Server) validateWardAssignment(w http.ResponseWriter, r *http.Request, ward string) bool {
	if err := s.checkWardAssignment(r.Context(), ward); err != nil {
		writeError(w, http.StatusBadRequest, "agent_assignment", err.Error())
		return false
	}
	return true
}

func (s *Server) checkWardAssignment(ctx context.Context, ward string) error {
	if ward != "" && s.wards != nil {
		if detail, err := s.wards.Detail(ctx, ward); err == nil && (detail.Info.Location == nil || !detail.Info.Location.Orphaned) {
			return nil
		}
	}
	return fmt.Errorf("%w: choose an existing ward for this agent or session", registry.ErrAgentAssignment)
}

// Check explicit commands before Quick Chat can lazily create a session.
func (s *Server) validateChatAgent(w http.ResponseWriter, sessionID, text string) bool {
	name, _, command, err := registry.ParseAgentCommand(text)
	if !command || s.reg == nil {
		return true
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent_assignment", err.Error())
		return false
	}
	if sessionID == chat.DefaultSessionID {
		writeError(w, http.StatusBadRequest, "agent_assignment", "Start a ward chat to address an agent.")
		return false
	}
	// The engine checks the pinned ward and any stored agent under the run lease.
	if _, err := s.reg.Snapshot().RootAgent(name, ""); err != nil {
		writeError(w, http.StatusBadRequest, "agent_assignment", err.Error())
		return false
	}
	return true
}

func (s *Server) wardPromptWriter(create bool) registry.AgentPromptWriter {
	files, ok := s.wards.(domain.WardRuntimeFiles)
	if !ok {
		return nil
	}
	return func(spec registry.AgentSpec) (func() error, error) {
		return files.SaveAgentPrompt(spec.Ward, spec.Name, spec.SystemPrompt, create)
	}
}
