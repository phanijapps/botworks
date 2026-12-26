package server

import (
	"net/http"

	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/config"
)

func (s *Server) sharedSkillStatus(r *http.Request) apigen.SharedSkillSource {
	root, enabled := s.reg.SharedSkillSource()
	status := apigen.SharedSkillSource{Enabled: enabled, Directory: root, Operator: onboardingOperator(r)}
	for _, skill := range s.reg.Snapshot().Skills {
		if skill.Shared {
			status.Count++
		}
	}
	return status
}

// GetSharedSkillSource reports the effective external source.
func (s *Server) GetSharedSkillSource(w http.ResponseWriter, r *http.Request) {
	if s.reg == nil {
		writeError(w, 503, "unavailable", "Skill registry unavailable")
		return
	}
	s.sharedSkillMu.Lock()
	defer s.sharedSkillMu.Unlock()
	s.reg.RefreshSharedSkills()
	writeJSON(w, 200, s.sharedSkillStatus(r))
}

// PutSharedSkillSource persists a host operator choice before publishing it.
func (s *Server) PutSharedSkillSource(w http.ResponseWriter, r *http.Request) {
	if !onboardingOperator(r) {
		writeError(w, 403, "loopback_required", "Change shared skills on the host computer")
		return
	}
	if s.reg == nil {
		writeError(w, 503, "unavailable", "Skill registry unavailable")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeBoundedJSON(w, r, 1024, &req) {
		return
	}
	if req.Enabled == nil {
		writeError(w, 400, "invalid_request", "Choose whether shared skills are enabled")
		return
	}
	s.sharedSkillMu.Lock()
	defer s.sharedSkillMu.Unlock()
	root, _ := s.reg.SharedSkillSource()
	if root == "" {
		writeError(w, 503, "unavailable", "Shared skill directory unavailable")
		return
	}
	if err := config.SaveSharedSkillSource(s.homeDir(), *req.Enabled); err != nil {
		writeError(w, 503, "unavailable", "Could not save shared skill settings")
		return
	}
	s.reg.EnableSharedSkills(*req.Enabled)
	writeJSON(w, 200, s.sharedSkillStatus(r))
}
