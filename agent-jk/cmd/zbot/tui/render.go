package tui

import (
	"encoding/json"
	"strings"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

// Frames → thread lines (D-T3/D-T4): one function per stream's frame, the
// composer's pending line, and the text helpers. Pure: they touch only the
// model's line slice.

// applyFrame renders one events-stream frame (D-T3).
func (m *Model) applyFrame(f sse.Frame) {
	if f.Event == "replay_done" {
		if !m.live {
			m.live = true
			m.lines = append(m.lines, line{mark: "──", text: "live ──", dim: true})
			m.trim()
		}
		return
	}
	var ev struct {
		ID         string                   `json:"id"`
		Kind       string                   `json:"kind"`
		Text       string                   `json:"text"`
		Agent      string                   `json:"agent"`
		Intent     *c.IntentAnalysisPayload `json:"intent_analysis"`
		Delegation *json.RawMessage         `json:"delegation"`
		Tool       string                   `json:"tool"`
		ToolCall   *struct {
			Tool string `json:"tool"`
		} `json:"tool_call"`
	}
	_ = json.Unmarshal([]byte(f.Data), &ev)
	// The SSE event name IS the kind for timeline frames (and chat_delta /
	// chat_exchange for the composer's stream); the data's `kind` is the
	// sub-kind (reasoning | content for a delta).
	kind := f.Event
	if kind == "" || kind == "message" {
		kind = ev.Kind
	}
	if kind == "chat_delta" {
		var d struct {
			Kind string `json:"kind"`
			Text string `json:"text"`
		}
		_ = json.Unmarshal([]byte(f.Data), &d)
		m.appendAssistant(d.Text, d.Kind == "reasoning")
		return
	}
	if kind == "chat_exchange" {
		m.finishAssistant(f.Data)
		return
	}
	// Only timeline frames are deduped: they carry ids; a delta has none,
	// and identical consecutive fragments are legit.
	if ev.ID == "" {
		ev.ID = kind + "|" + f.Data
	}
	if !m.seen.Add(ev.ID) {
		return
	}
	l := line{mark: "·", text: firstLine(ev.Text)}
	switch kind {
	case "agent_step", "session":
		l.mark = "›"
	case "tool_call":
		l.mark = "⚙"
		// replayed frames carry the text; stored ones the payload
		switch {
		case ev.Text == "" && ev.ToolCall != nil && ev.ToolCall.Tool != "":
			l.text = ev.ToolCall.Tool
		case ev.Text == "" && ev.Tool != "":
			l.text = ev.Tool
		case l.text == "":
			l.text = "tool_call"
		}
	case "delegation", "delegation_started", "delegation_completed":
		l.mark = "↳"
		l.dim = true
	case "hook_decision":
		l.mark = "!"
		l.dim = true
	case "compaction_triggered":
		l.mark = "✂"
		l.dim = true
	case "analysis_started", "analysis_completed", "analysis_bypassed", "analysis_failed":
		l.mark = "✦"
		if ev.Intent != nil {
			l.text = "analysis: " + string(ev.Intent.Status) + intentOf(ev.Intent)
		}
	case "alaya_tool_invoked":
		l.mark = "◈"
	case "ward_entered", "ward_created":
		l.mark = "📁"
	}
	if l.text == "" && kind != "" {
		l.text = kind
	}
	if ev.Agent != "" && ev.Agent != "root" {
		l.text = "[" + ev.Agent + "] " + l.text
	}
	m.lines = append(m.lines, l)
	m.trim()
}

func intentOf(p *c.IntentAnalysisPayload) string {
	if p.PrimaryIntent != nil && *p.PrimaryIntent != "" {
		return " · " + *p.PrimaryIntent
	}
	return ""
}

// appendAssistant streams a delta into the pending assistant line.
func (m *Model) appendAssistant(text string, reasoning bool) {
	if m.pending < 0 || m.pending >= len(m.lines) {
		m.pending = len(m.lines)
		m.lines = append(m.lines, line{mark: "▸"})
	}
	l := &m.lines[m.pending]
	l.text += strings.ReplaceAll(text, "\n", " ⏎ ") // one row per line (View budgets by rows)
	l.text = firstLine(l.text)
	l.dim = l.dim || reasoning
}

// finishAssistant settles the pending line from the terminal exchange: an
// error renders typed; otherwise the exchange's rows are the truth.
func (m *Model) finishAssistant(data string) {
	var ex c.ChatExchange
	if err := json.Unmarshal([]byte(data), &ex); err != nil {
		return
	}
	// The exchange replaces the streamed draft IN PLACE: live frames that
	// landed after it (the events stream runs alongside) keep their order.
	var settled []line
	if ex.Error != nil {
		settled = append(settled, line{mark: "✗", text: ex.Error.Code + ": " + ex.Error.Message, dim: true})
	} else {
		// The exchange is the durable truth for the ASSISTANT rows; the user's
		// row already stands above (its own line, written at send time).
		for _, msg := range ex.Messages {
			switch msg.Role {
			case "assistant":
				settled = append(settled, line{mark: "▸", text: firstLine(msg.Content)})
			case "tool":
				settled = append(settled, line{mark: "⚙", text: firstLine(msg.Content), dim: true})
			}
		}
	}
	if m.pending >= 0 && m.pending < len(m.lines) {
		rest := append([]line(nil), m.lines[m.pending+1:]...)
		m.lines = append(m.lines[:m.pending], settled...)
		m.lines = append(m.lines, rest...)
	} else {
		m.lines = append(m.lines, settled...)
	}
	m.pending = -1
	m.trim()
}

// applySendFrame handles the composer send's frames.
func (m *Model) applySendFrame(f sse.Frame) {
	switch f.Event {
	case "chat_delta":
		m.applyFrame(f)
	case "chat_exchange":
		m.finishAssistant(f.Data)
	case "error":
		var e c.Error
		_ = json.Unmarshal([]byte(f.Data), &e)
		m.lines = append(m.lines, line{mark: "✗", text: e.Code + ": " + e.Message, dim: true})
		m.trim()
	}
}
