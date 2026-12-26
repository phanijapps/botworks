package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/modelrouting"
	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

type agentDraftRule struct {
	direction string
	maxWords  int
	maxLines  int
}

var agentDraftRules = map[string]agentDraftRule{
	"name":             {"Give a distinctive display name in 2–4 words on one line.", 8, 1},
	"identity":         {"Use one sentence naming the role and its remit.", 35, 1},
	"goal":             {"Use one sentence stating the outcome and what success looks like.", 40, 1},
	"soul":             {"Use at most two sentences about voice, values, and judgment.", 55, 3},
	"procedure":        {"Give up to three short bullets for standing practices.", 85, 5},
	"workflow":         {"Give up to four short numbered steps, each starting with a verb.", 95, 6},
	"tools_and_memory": {"Give up to two short bullets on when to use applicable tools or memory.", 60, 4},
	"guardrails":       {"Give up to three short bullets for when to ask, stop, or escalate.", 75, 5},
	"verification":     {"Give up to three brief checks that can be performed before finishing.", 70, 5},
}

const legacyAgentDraftPrompt = `Draft brief instructions from the goal and notes. Return JSON with three nonempty strings:
- procedures: up to three standing rules
- workflow: up to four short ordered steps
- error_handling: up to two recovery or escalation rules
Use only relevant details and avoid repetition. Use only the supplied tools and permissions.`

func (rule agentDraftRule) accepts(body string) bool {
	// Leave room for longer words and languages that do not separate words
	// with spaces. Reject the whole draft instead of cutting instructions.
	if body == "" || len(strings.Fields(body)) > rule.maxWords || utf8.RuneCountInString(body) > rule.maxWords*8 {
		return false
	}
	lines := 0
	for _, line := range strings.FieldsFunc(body, func(r rune) bool {
		return strings.ContainsRune("\r\n\u0085\u2028\u2029", r)
	}) {
		if strings.TrimSpace(line) != "" {
			lines++
		}
	}
	return lines <= rule.maxLines
}

func completeAgentDraft(reason string) bool {
	switch reason {
	case "length", "content_filter", "tool_calls", "function_call":
		return false
	default:
		return true
	}
}

// DraftAgentInstructions asks the default model for editable sections, without saving anything.
func (s *Server) DraftAgentInstructions(w http.ResponseWriter, r *http.Request) {
	var req apigen.AgentDraftRequest
	if !decodeBoundedJSON(w, r, 64<<10, &req) {
		return
	}
	req.Goal = strings.TrimSpace(req.Goal)
	section := derefStr((*string)(req.Section))
	rule, knownSection := agentDraftRules[section]
	if req.Section != nil && !knownSection {
		writeError(w, http.StatusBadRequest, "invalid_draft_input", "Choose a valid agent section.")
		return
	}
	if req.Goal == "" || len(req.Goal) > 2048 || len(derefStr(req.Notes)) > 8192 {
		writeError(w, http.StatusBadRequest, "invalid_draft_input", "Enter a goal of up to 2,048 bytes and notes of up to 8,192 bytes.")
		return
	}
	if s.db == nil || s.store == nil {
		writeError(w, http.StatusConflict, "default_model_unavailable", "Choose a default model or write the instructions yourself.")
		return
	}
	ref, err := s.db.DefaultModel()
	provider, model, found := strings.Cut(ref, "/")
	if err != nil || !found || provider == "" || model == "" {
		writeError(w, http.StatusConflict, "default_model_unavailable", "Choose a default model or write the instructions yourself.")
		return
	}
	localRequired, err := s.setupDraftLocality(r, req)
	if err != nil {
		writeError(w, http.StatusConflict, "ward_model_policy", err.Error())
		return
	}
	if ward := derefStr(req.Ward); ward != "" {
		if s.wards == nil {
			writeError(w, http.StatusBadRequest, "ward_unavailable", "Ward storage is unavailable.")
			return
		}
		detail, err := s.wards.Detail(r.Context(), ward)
		if err != nil || (detail.Info.Location != nil && detail.Info.Location.Orphaned) {
			writeError(w, http.StatusConflict, "ward_unavailable", "Link this ward before drafting instructions.")
			return
		}
		local, err := s.wards.LocalOnlyWard(ward)
		if err != nil {
			writeError(w, http.StatusConflict, "ward_model_policy", "Karta could not read this ward’s model policy.")
			return
		}
		localRequired = localRequired || local
	}
	if path := derefStr(req.AdoptPath); path != "" {
		policy, ok := s.wards.(domain.WardLinkPolicy)
		if !ok || len(path) > 4096 {
			writeError(w, http.StatusBadRequest, "ward_unavailable", "Enter an existing folder to check its model policy.")
			return
		}
		local, err := policy.LocalOnlyFolder(path)
		if err != nil {
			writeError(w, http.StatusConflict, "ward_model_policy", "Karta could not read the folder’s model policy.")
			return
		}
		localRequired = localRequired || local
	}
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	if s.store.IsAccountName(provider) {
		writeError(w, http.StatusConflict, "default_model_unavailable", "Choose an API provider for instruction drafting.")
		return
	}
	cfg, token, err := s.store.ResolvedLookup(ctx, provider)
	if err != nil {
		writeError(w, http.StatusConflict, "default_model_unavailable", "The default model is unavailable. You can write the instructions yourself.")
		return
	}
	if cfg.IsAccountBacked() {
		writeError(w, http.StatusConflict, "default_model_unavailable", "Choose an API provider for instruction drafting.")
		return
	}
	if localRequired && modelrouting.ResolvedModelTier(s.catalog, cfg, model) != "local" {
		writeError(w, http.StatusConflict, "ward_model_policy", "This ward requires a local model to draft instructions.")
		return
	}
	input, _ := json.Marshal(struct {
		Goal  string `json:"goal"`
		Notes string `json:"notes"`
	}{req.Goal, derefStr(req.Notes)})
	prompt := legacyAgentDraftPrompt
	if knownSection {
		prompt = "Draft only the agent's " + section + ". " + rule.direction +
			" Output the draft alone. Keep each point specific. Avoid repeating other sections or inventing tools or permissions."
	}
	msgs := []providers.ChatMessage{
		{Role: "system", Content: prompt},
		{Role: "user", Content: string(input)},
	}
	client := providers.NewChatClient()
	if localRequired {
		client.HTTP.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	}
	res, err := client.ChatCompletion(ctx, cfg, model, token, msgs, nil)
	if err == nil && knownSection {
		body := strings.TrimSpace(res.Message.Content)
		if completeAgentDraft(res.FinishReason) && rule.accepts(body) {
			writeJSON(w, http.StatusOK, apigen.AgentDraft{SectionText: &body})
			return
		}
		writeError(w, http.StatusBadGateway, "draft_unavailable", "The model did not return a complete, concise draft. Retry or continue writing manually.")
		return
	}
	var draft apigen.AgentDraft
	if err != nil || !completeAgentDraft(res.FinishReason) || !parseAgentDraft(res.Message.Content, &draft) {
		writeError(w, http.StatusBadGateway, "draft_unavailable", "The model did not return a usable draft. Retry or continue writing manually.")
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func parseAgentDraft(content string, draft *apigen.AgentDraft) bool {
	content = strings.TrimSpace(content)
	if strings.HasSuffix(content, "```") {
		for _, prefix := range []string{"```json", "```"} {
			if rest, ok := strings.CutPrefix(content, prefix); ok {
				content = strings.TrimSpace(strings.TrimSuffix(rest, "```"))
				break
			}
		}
	}
	if json.Unmarshal([]byte(content), draft) != nil {
		return false
	}
	for _, section := range []struct {
		body *string
		rule agentDraftRule
	}{
		{&draft.Procedures, agentDraftRules["procedure"]},
		{&draft.Workflow, agentDraftRules["workflow"]},
		{&draft.ErrorHandling, agentDraftRules["guardrails"]},
	} {
		*section.body = strings.TrimSpace(*section.body)
		if !section.rule.accepts(*section.body) {
			return false
		}
	}
	return true
}
