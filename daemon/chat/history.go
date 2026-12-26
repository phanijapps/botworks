package chat

import (
	"encoding/json"
	"strings"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
)

// windowToChatMessages maps a HistoryWindow to provider messages; the
// summary becomes a system message.
func windowToChatMessages(hw store.HistoryWindow) []providers.ChatMessage {
	var out []providers.ChatMessage
	if hw.Summary != nil {
		out = append(out, providers.ChatMessage{Role: "system", Content: hw.Summary.Content})
	}
	// call id → the wire name the model called (a facade tool's rows record
	// the capability that ran; the replayed tool message must answer the
	// call under the name the call used, or a provider may refuse the pair)
	wire := map[string]string{}
	for _, m := range hw.Rows {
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
	for _, m := range hw.Rows {
		if m.Role == "tool" && strings.HasPrefix(m.ToolCallID, "script:") {
			continue // a call a script made through a run's bridge (20): the person's record, never the model's message
		}
		name := m.ToolName
		if w, ok := wire[m.ToolCallID]; ok {
			name = w
		}
		cm := providers.ChatMessage{Role: m.Role, Content: m.ModelText(), ToolCallID: m.ToolCallID, Name: name, Replay: providers.DecodeReplay(m.ResponseReplay)}
		if m.ToolCalls != "" {
			_ = json.Unmarshal([]byte(m.ToolCalls), &cm.ToolCalls)
		}
		out = append(out, cm)
	}
	return out
}
