package server

import (
	"encoding/json"
	"errors"

	"zbot/daemon/chat"
	apigen "zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func chatViews(rows []store.Message) []apigen.ChatMessage {
	out := make([]apigen.ChatMessage, 0, len(rows))
	for _, m := range rows {
		out = append(out, chatView(m))
	}
	return out
}

func chatView(m store.Message) apigen.ChatMessage {
	agent := m.Agent
	if agent == "" {
		agent = domain.AgentRoot // rows that predate attribution read as root
	}
	view := apigen.ChatMessage{
		Id: m.ID, Seq: int(m.Seq), Role: apigen.ChatMessageRole(m.Role),
		Content: m.Content, CreatedAt: m.CreatedAt,
		ToolCallId: nilStrPtr(m.ToolCallID), ToolName: nilStrPtr(m.ToolName),
		Provider: nilStrPtr(m.Provider), Model: nilStrPtr(m.Model),
		Agent: &agent, ExecutionId: (*apigen.Id)(nilStrPtr(m.ExecutionID)),
	}
	if len(m.Attachments) > 0 {
		files := attachmentViews(m.Attachments)
		view.Attachments = &files
		view.SubmissionId = &m.SubmissionID
	}
	if m.Surface != "" {
		var surface apigen.AgentSurface
		if json.Unmarshal([]byte(m.Surface), &surface) == nil {
			view.Surface = &surface
		}
	}
	if m.Reasoning != "" {
		view.Reasoning = &m.Reasoning
	}
	if m.ToolCalls != "" {
		view.ToolCalls = &m.ToolCalls
	}
	if m.PromptTokens.Valid {
		v := int(m.PromptTokens.Int64)
		view.PromptTokens = &v
	}
	if m.CompletionTokens.Valid {
		v := int(m.CompletionTokens.Int64)
		view.CompletionTokens = &v
	}
	if m.ReasoningTokens.Valid {
		v := int(m.ReasoningTokens.Int64)
		view.ReasoningTokens = &v
	}
	if m.CachedTokens.Valid {
		v := int(m.CachedTokens.Int64)
		view.CachedTokens = &v
	}
	if m.Skills != "" { // what the turn started with (U1); a row that remembers nothing omits it
		var skills apigen.TurnSkills
		if json.Unmarshal([]byte(m.Skills), &skills) == nil && (skills.Picked != nil || skills.Offered != nil) {
			view.Skills = &skills
		}
	}
	return view
}

func chatErrorView(err error) *apigen.ProviderError {
	if attachment := attachmentChatError(err); attachment != nil {
		return attachment
	}
	var refusal *chat.SkillRefusal
	if errors.As(err, &refusal) { // a picked skill refused inside the exchange (S2a: the headroom, known only there)
		return &apigen.ProviderError{Code: "skill_refused", Message: refusal.Reason}
	}
	if errors.Is(err, chat.ErrIncomplete) {
		return &apigen.ProviderError{Code: "chat_incomplete", Message: err.Error(), Reason: apigen.ProviderFailureReasonIncomplete}
	}
	reason := apigen.ProviderFailureReason(providers.ReasonOf(err))
	if reason == "" {
		if errors.Is(err, providers.ErrKeyringUnavailable) {
			reason = apigen.ProviderFailureReason("credential_unavailable")
		} else {
			reason = apigen.ProviderFailureReason("unreachable")
		}
	}
	return &apigen.ProviderError{Code: "provider_failure", Message: err.Error(), Reason: reason}
}

func nilStrPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
