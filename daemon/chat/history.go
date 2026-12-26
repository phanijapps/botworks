package chat

import (
	"encoding/json"
	"strings"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
)

// windowToChatMessages rebuilds the stored history for a request. An earlier
// reply's reasoning goes back only for a model whose maker takes it
// (providers.SendsReasoningBack — Freehand's list): the continuity the
// interleaved-thinking vendors design for, and a field other servers may
// reject.
func windowToChatMessages(hw store.HistoryWindow, prov providers.Provider, model string) []providers.ChatMessage {
	return windowToChatMessagesWithTurn(hw, prov, model, nil, "")
}

// windowToChatMessagesWithTurn is windowToChatMessages with a prefix for one
// row — the turn just appended, matched by ID (S0). The prefix rides the
// request alone (the row keeps the person's text) and goes before that row's
// ModelText(), so attachment instructions stay with their message.
func windowToChatMessagesWithTurn(hw store.HistoryWindow, prov providers.Provider, model string, turnID *string, turnPrefix string) []providers.ChatMessage {
	return windowToChatMessagesWith(hw, prov, model, turnID, func(modelText string) string {
		if turnPrefix == "" {
			return modelText
		}
		return turnPrefix + "\n\n" + modelText
	})
}

// windowToChatMessagesWith is windowToChatMessages with the new turn shaped
// by a function of its model text — the recall and, for a picked send, the
// skill (S0, S2a). The row is matched by id; the stored row is never changed.
func windowToChatMessagesWith(hw store.HistoryWindow, prov providers.Provider, model string, turnID *string, shape func(modelText string) string) []providers.ChatMessage {
	var out []providers.ChatMessage
	if hw.Summary != nil {
		out = append(out, providers.ChatMessage{Role: "assistant", Content: hw.SummaryReference()})
	}
	// call id → the wire name the model called (a facade tool's rows record
	// the capability that ran; the replayed tool message must answer the
	// call under the name the call used, or a provider may refuse the pair)
	rows := hw.ProviderRows()
	var focus map[string]int64
	if turnID != nil && len(rows) > 0 {
		last := rows[len(rows)-1]
		// A pending skill pick has no durable sequence yet.
		if last.ID == *turnID && last.Seq > 0 && len(last.Attachments) == 0 && last.Skills == "" {
			focus = store.FocusedReads(last.Content, rows[:len(rows)-1])
		}
	}
	wire := map[string]string{}
	for _, m := range rows {
		if m.ToolCalls == "" {
			continue
		}
		var calls []struct {
			ID       string                `json:"id"`
			Function struct{ Name string } `json:"function"`
		}
		if json.Unmarshal([]byte(m.ToolCalls), &calls) == nil {
			for _, c := range calls {
				if c.ID != "" && c.Function.Name != "" {
					wire[c.ID] = c.Function.Name
				}
			}
		}
	}
	for _, m := range rows {
		if m.Role == "tool" && strings.HasPrefix(m.ToolCallID, "script:") {
			continue // a call a script made through a run's bridge (20): the person's record, never the model's message
		}
		name := m.ToolName
		if w, ok := wire[m.ToolCallID]; ok {
			name = w
		}
		content := m.ModelText()
		if turnID != nil && m.ID == *turnID {
			content = shape(content)
		}
		cm := providers.ChatMessage{Role: m.Role, Content: content, ToolCallID: m.ToolCallID, Name: name, Capability: m.ToolName, Replay: providers.DecodeReplay(m.ResponseReplay)}
		if seq, ok := focus[m.ToolCallID]; ok && m.Role == "tool" {
			cm.FocusedSource = &seq
		}
		if m.Role == "assistant" && providers.SendsReasoningBack(prov, model) {
			cm.Reasoning = m.Reasoning
		}
		if m.ToolCalls != "" {
			_ = json.Unmarshal([]byte(m.ToolCalls), &cm.ToolCalls)
		}
		out = append(out, cm)
	}
	return out
}
