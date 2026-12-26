package einohand

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/shellroute"

	handcomp "zbot/engine/einohand/compaction"
	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
)

type schemaUsage struct{ prompt, completion int64 }

func usageOf(m *schema.Message) *schemaUsage {
	if m == nil || m.ResponseMeta == nil || m.ResponseMeta.Usage == nil {
		return nil
	}
	return &schemaUsage{prompt: int64(m.ResponseMeta.Usage.PromptTokens), completion: int64(m.ResponseMeta.Usage.CompletionTokens)}
}

func rowToMessage(r store.Message) *schema.Message {
	switch r.Role {
	case "user":
		return schema.UserMessage(r.ModelText())
	case "assistant":
		m := &schema.Message{Role: schema.Assistant, Content: r.Content}
		if replay := providers.DecodeReplay(r.ResponseReplay); replay != nil {
			m.Extra = map[string]any{replayExtra: replay}
		}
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

func historyMessages(rows []store.Message) []*schema.Message {
	var out []*schema.Message
	for _, r := range rows {
		if r.Role == "tool" && strings.HasPrefix(r.ToolCallID, "script:") {
			continue
		}
		if m := rowToMessage(r); m != nil {
			out = append(out, m)
		}
	}
	return out
}

func compose(system string, history []*schema.Message, goal string, live []*schema.Message) []*schema.Message {
	var out []*schema.Message
	if strings.TrimSpace(system) != "" {
		out = append(out, schema.SystemMessage(system))
	}
	out = append(out, history...)
	if goal != "" {
		out = append(out, schema.UserMessage(goal))
	}
	return append(out, live...)
}

func requestBytes(msgs []*schema.Message, tools []*schema.ToolInfo) int {
	return handcomp.RequestBytes(msgs, tools)
}

func (e *Engine) checkRequestFor(provider, modelID, mode string, limit int, msgs []*schema.Message, tools []*schema.ToolInfo) error {
	return handcomp.Check(e.contextPolicyForRun(provider, modelID, mode), modelID, limit, msgs, tools)
}

func (e *Engine) contextPolicyFor(provider, modelID string) compaction.ContextPolicy {
	if e.deps.ContextPolicyFor != nil {
		if pol := e.deps.ContextPolicyFor(provider, modelID); pol != nil {
			return pol
		}
	}
	return compaction.One{}
}

func (e *Engine) contextPolicyForRun(provider, modelID, mode string) compaction.ContextPolicy {
	return handcomp.ResolvePolicy(mode, e.contextPolicyFor(provider, modelID))
}

func bindTools(chat model.ToolCallingChatModel, infos ...*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return chat.WithTools(infos)
}

func shellToolInfos(ctx context.Context) ([]*schema.ToolInfo, error) {
	names := shellroute.Names()
	infos := make([]*schema.ToolInfo, 0, len(names))
	for _, name := range names {
		info, err := (bashTool{Name: name}).Info(ctx)
		if err != nil {
			return nil, err
		}
		infos = append(infos, info)
	}
	return infos, nil
}
