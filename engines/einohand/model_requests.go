package einohand

import (
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/compaction"
	"zbot/shard/engine/store"
)

// modelRequests assembles what the model sees (design D2/D3/D6): the
// system prompt, the session's earlier rows, this run's goal, and this
// run's own assistant/tool messages — plus ONE tool definition.

type schemaUsage struct{ prompt, completion int64 }

func usageOf(m *schema.Message) *schemaUsage {
	if m == nil || m.ResponseMeta == nil || m.ResponseMeta.Usage == nil {
		return nil
	}
	return &schemaUsage{prompt: int64(m.ResponseMeta.Usage.PromptTokens), completion: int64(m.ResponseMeta.Usage.CompletionTokens)}
}

// rowToMessage maps one durable row to the framework's message; the wire
// name ("bash") stays on the assistant row's tool calls, the inner name on
// the tool row (design D6).
func rowToMessage(r store.Message) *schema.Message {
	switch r.Role {
	case "user":
		return schema.UserMessage(r.Content)
	case "assistant":
		m := &schema.Message{Role: schema.Assistant, Content: r.Content}
		if r.ToolCalls != "" {
			var calls []schema.ToolCall
			if json.Unmarshal([]byte(r.ToolCalls), &calls) == nil {
				m.ToolCalls = calls
			}
		}
		return m
	case "tool":
		return &schema.Message{Role: schema.Tool, Content: r.Content, ToolCallID: r.ToolCallID, ToolName: r.ToolName}
	}
	return nil
}

// compose builds the request: system, history, the goal, the live tail.
func compose(system string, history []store.Message, goal string, live []*schema.Message) []*schema.Message {
	var out []*schema.Message
	if strings.TrimSpace(system) != "" {
		out = append(out, schema.SystemMessage(system))
	}
	for _, r := range history {
		if m := rowToMessage(r); m != nil {
			out = append(out, m)
		}
	}
	if goal != "" {
		out = append(out, schema.UserMessage(goal))
	}
	return append(out, live...)
}

// requestBytes is the guard's measure (design D6): the serialized request
// plus the tool definitions, never a token guess.
func requestBytes(msgs []*schema.Message, tools []*schema.ToolInfo) int {
	n := 0
	for _, m := range msgs {
		b, _ := json.Marshal(m)
		n += len(b)
	}
	for _, t := range tools {
		b, _ := json.Marshal(t)
		n += len(b)
	}
	return n
}

// checkRequest applies the input guard when a budget is known; an
// oversized request fails BEFORE the provider is called.
func checkRequest(modelID string, limit int, msgs []*schema.Message, tools []*schema.ToolInfo) error {
	return compaction.CheckRequest(modelID, limit, requestBytes(msgs, tools))
}

// bindTools is the one WithTools call: exactly one definition, ever.
func bindTools(chat model.ToolCallingChatModel, info *schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return chat.WithTools([]*schema.ToolInfo{info})
}
