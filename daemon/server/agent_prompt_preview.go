package server

import (
	"errors"
	"net/http"

	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// SetAgentPromptCompiler wires the local compiler shared with named runs.
func (s *Server) SetAgentPromptCompiler(compile func(registry.AgentSpec, bool) (registry.AgentSpec, error)) {
	s.agentPromptCompiler = compile
}

func nestedSoul(body *apigen.AgentOperatingInstructions) *string {
	if body == nil {
		return nil
	}
	return body.Soul
}

func chooseAgentSoul(top *string, body *apigen.AgentOperatingInstructions) *string {
	if nested := nestedSoul(body); nested != nil {
		return nested
	}
	return top
}

func agentSoulInputOK(w http.ResponseWriter, top *string, body *apigen.AgentOperatingInstructions) bool {
	if top != nil && nestedSoul(body) != nil {
		writeError(w, http.StatusBadRequest, "ambiguous_soul", "Supply Soul in only one field.")
		return false
	}
	return true
}

func registryPromptPatch(body apigen.AgentPromptPatch) registry.AgentPromptPatch {
	return registry.AgentPromptPatch{
		PromptKind: body.PromptKind, Soul: nestedSoul(body.OperatingInstructions),
		SystemPrompt: body.SystemPrompt, Instructions: agentInstructionsPatch(body.OperatingInstructions),
	}
}

// PreviewAgentPrompt compiles local draft inputs without publishing configuration.
func (s *Server) PreviewAgentPrompt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req apigen.AgentPromptPreviewRequest
	if !decodeBoundedJSON(w, r, maxAgentRequestBytes, &req) {
		return
	}
	if s.agentPromptCompiler == nil || s.reg == nil {
		writeError(w, http.StatusConflict, "prompt_source_unavailable", "The local prompt compiler is unavailable.")
		return
	}
	spec, ok := s.previewAgentBase(w, req)
	if !ok {
		return
	}
	var legacyKind string
	if spec.WardPrompt {
		source, err := s.legacyPromptSource(spec)
		if err != nil {
			writeError(w, http.StatusConflict, "ward_prompt_unavailable", "Check the ward location and its system instructions.")
			return
		}
		if req.Draft.SystemPrompt != nil && derefStr(req.Draft.LegacySourceRevision) != source.Revision {
			writeLegacyPromptConflict(w)
			return
		}
		legacyKind = source.Kind
		if legacyKind == "dedicated" {
			spec.SystemPrompt = source.Text
		}
	}
	spec = registryPromptPatch(req.Draft).Apply(spec)
	if err := registry.ValidatePromptFields(spec); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_prompt_draft", err.Error())
		return
	}
	if legacyKind == "shared" {
		spec.SystemPrompt = ""
	} else if legacyKind == "" && spec.SystemPrompt != "" {
		legacyKind = "inline"
	}
	if req.Draft.OperatingInstructions != nil && req.Draft.OperatingInstructions.Soul != nil && spec.Soul != "" {
		// An edit previews the effective inline value. An omitted legacy Soul
		// keeps its source label until the definition is actually saved.
		spec.SoulRevision = ""
	}
	compiled, err := s.agentPromptCompiler(spec, spec.EffectiveType() == registry.AgentWard)
	if err != nil {
		writeError(w, http.StatusConflict, "prompt_source_unavailable", "Check the selected prompt kind and its local files.")
		return
	}
	out := apigen.AgentPromptPreview{
		CompiledPrompt: compiled.AuthoredPrompt(), Scope: "authored", SoulSource: promptSoulSource(compiled),
	}
	if legacyKind != "" {
		source := apigen.AgentPromptPreviewLegacySource(legacyKind)
		out.LegacySource = &source
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) previewAgentBase(w http.ResponseWriter, req apigen.AgentPromptPreviewRequest) (registry.AgentSpec, bool) {
	switch req.Mode {
	case "create":
		if req.Name == nil && req.Revision == nil && req.Draft.LegacySourceRevision == nil {
			return registry.AgentSpec{Type: registry.AgentWard, OperatingInstructions: &registry.OperatingInstructions{}}, true
		}
	case "configure":
		if derefStr(req.Name) != "" && derefStr(req.Revision) != "" {
			spec, err := s.reg.AgentForPreview(*req.Name, *req.Revision)
			switch {
			case err == nil:
				return spec, true
			case errors.Is(err, registry.ErrAgentRevision):
				writeError(w, http.StatusConflict, "agent_revision_conflict", err.Error())
			default:
				writeRegistryError(w, err, registry.KindAgent)
			}
			return registry.AgentSpec{}, false
		}
	}
	writeError(w, http.StatusBadRequest, "invalid_prompt_draft", "Choose Create or supply the saved agent and its revision.")
	return registry.AgentSpec{}, false
}

func promptSoulSource(spec registry.AgentSpec) apigen.AgentPromptPreviewSoulSource {
	switch {
	case spec.Soul != "" && spec.SoulRevision != "":
		return "legacy_file"
	case spec.Soul != "":
		return "inline"
	case spec.InheritedSoul != "":
		return "inherited"
	default:
		return "absent"
	}
}

func writeLegacyPromptConflict(w http.ResponseWriter) {
	writeError(w, http.StatusConflict, "legacy_prompt_conflict", domain.ErrWardPromptRevision.Error())
}

func (s *Server) legacyPromptSource(spec registry.AgentSpec) (domain.WardPromptSource, error) {
	files, ok := s.wards.(domain.WardPromptSources)
	if !ok {
		return domain.WardPromptSource{}, domain.ErrWardPromptRevision
	}
	return files.ReadAgentPromptSource(spec.Ward, spec.Name)
}

func (s *Server) guardedWardPromptWriter(revision string) registry.AgentPromptWriter {
	return func(spec registry.AgentSpec) (func() error, error) {
		files, ok := s.wards.(domain.WardPromptSources)
		if !ok || revision == "" {
			return nil, domain.ErrWardPromptRevision
		}
		return files.SaveAgentPromptIfCurrent(spec.Ward, spec.Name, spec.SystemPrompt, revision)
	}
}

func (s *Server) agentDetailWithSource(spec registry.AgentSpec) apigen.AgentDetail {
	view := s.agentDetailView(spec)
	if spec.WardPrompt {
		source, err := s.legacyPromptSource(spec)
		if err == nil {
			kind := apigen.AgentDetailLegacySource(source.Kind)
			view.LegacySource = &kind
			view.LegacySourceRevision = &source.Revision
			view.SystemPrompt = source.Text
		}
	} else if spec.SystemPrompt != "" {
		kind := apigen.AgentDetailLegacySource("inline")
		view.LegacySource = &kind
	}
	return view
}
