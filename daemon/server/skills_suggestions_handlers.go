package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"zbot/daemon/chat"
	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/skills"
)

// Skill suggestions: the daemon-owned ~/.zbot/config/skills.json — whether
// skills are offered to the model, and whether a decision model served on
// this device re-ranks them (U2). The chat reads it on every send, so a
// change applies at once; written only here.

// SkillSuggester is what the route needs: the decisions as they stand, how
// they are saved, a decision model resolved to a ranker served on this
// device, and the model's status. Boot passes the chat's.
type SkillSuggester interface {
	Current() (chat.SkillSuggestionsSettings, error)
	Save(settings chat.SkillSuggestionsSettings) error
	Resolve(decisionModel string) (skills.Ranker, error)
	Status(ctx context.Context, settings chat.SkillSuggestionsSettings) string
}

// skillWarmer loads a ranker's model ahead of the first suggestion.
type skillWarmer interface {
	Warm(ctx context.Context) error
}

// GetSkillSuggestions — GET /api/skills/suggestions: the decisions, and the
// decision model's status, probed here and never on the send path.
func (s *Server) GetSkillSuggestions(w http.ResponseWriter, r *http.Request) {
	if s.skillSuggest == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "skill suggestions are not wired on this build")
		return
	}
	settings, err := s.skillSuggest.Current()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, suggestionsView(settings, s.skillSuggest.Status(r.Context(), settings)))
}

// PutSkillSuggestions — PUT /api/skills/suggestions: both decisions,
// validated, written atomically; a decision model is warmed in the
// background so the first suggestion does not wait on its load.
func (s *Server) PutSkillSuggestions(w http.ResponseWriter, r *http.Request) {
	if s.skillSuggest == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "skill suggestions are not wired on this build")
		return
	}
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if remoteMutation(r) && s.apiToken == "" {
		writeError(w, http.StatusForbidden, "token_required", "an exposed daemon needs server.api_token before skill suggestions can be changed remotely")
		return
	}
	// Both fields are one document. A missing `enabled` must not read as
	// false — which would silence suggestions nobody turned off.
	var body struct {
		Enabled       *bool   `json:"enabled"`
		DecisionModel *string `json:"decision_model"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return
	}
	if body.Enabled == nil || body.DecisionModel == nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "enabled and decision_model are one document: send both")
		return
	}
	decisionModel := strings.TrimSpace(*body.DecisionModel)
	if len(decisionModel) > 512 {
		writeError(w, http.StatusBadRequest, "invalid_input", "decision_model is too long")
		return
	}
	var ranker skills.Ranker
	if decisionModel != "" {
		var err error
		if ranker, err = s.skillSuggest.Resolve(decisionModel); err != nil {
			code := "invalid_input"
			if errors.Is(err, chat.ErrNotLocal) {
				code = "not_local"
			}
			writeError(w, http.StatusBadRequest, code, err.Error())
			return
		}
	}
	settings := chat.SkillSuggestionsSettings{Enabled: *body.Enabled, DecisionModel: decisionModel}
	if err := s.skillSuggest.Save(settings); err != nil {
		writeError(w, http.StatusInternalServerError, "write", err.Error())
		return
	}
	status := s.skillSuggest.Status(r.Context(), settings)
	if ranker != nil && status == chat.SuggestionStatusReady {
		// the load is the slow part (5.7 s warm here, about 40 s cold): paid
		// now, in the background, rather than by the first message's fallback
		if warmer, ok := ranker.(skillWarmer); ok {
			go func(w skillWarmer) {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), skills.WarmTimeout)
				defer cancel()
				if err := w.Warm(ctx); err != nil { // said, not silent: the first suggestion falls back until the model loads
					log.Printf("skill suggestions: the decision model could not be warmed: %v", err)
				}
			}(warmer)
		}
	}
	writeJSON(w, http.StatusOK, suggestionsView(settings, status))
}

func suggestionsView(settings chat.SkillSuggestionsSettings, status string) apigen.SkillSuggestions {
	return apigen.SkillSuggestions{
		Enabled:             settings.Enabled,
		DecisionModel:       settings.DecisionModel,
		DecisionModelStatus: apigen.SkillSuggestionsDecisionModelStatus(status),
	}
}
