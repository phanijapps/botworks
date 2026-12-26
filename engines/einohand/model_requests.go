package einohand

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/shellroute"

	handcomp "zbot/engine/einohand/compaction"
	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// Generate is completion-only. A missing usage object is unknown, and
// the generic model adapter cannot distinguish absent cache details from zero.
func observedGenerate(ctx context.Context, chat model.ToolCallingChatModel, msgs []*schema.Message, bytes int) (*schema.Message, error) {
	return observeRequest(ctx, bytes, func(ctx context.Context) (*schema.Message, error) {
		return chat.Generate(ctx, msgs)
	})
}

func observeRequest(ctx context.Context, bytes int, generate func(context.Context) (*schema.Message, error)) (*schema.Message, error) {
	if domain.TurnFrom(ctx) == nil {
		return generate(ctx)
	}
	phase := domain.StartPhase(ctx, domain.ProviderCall)
	wire := &wireUsage{}
	ctx = context.WithValue(ctx, usageKey{}, wire)
	resp, err := generate(ctx)
	var usage domain.Usage
	if resp != nil && resp.ResponseMeta != nil && resp.ResponseMeta.Usage != nil {
		u := resp.ResponseMeta.Usage
		cached := u.PromptTokenDetails.CachedTokens
		usage = domain.Usage{Input: domain.Count(int64(u.PromptTokens), u.PromptTokens != 0), Output: domain.Count(int64(u.CompletionTokens), u.CompletionTokens != 0), Cached: domain.Count(int64(cached), cached != 0)}
	}
	usage = wire.get(usage)
	phase.EndProvider(err, bytes, compaction.EstimateTokens(bytes), usage)
	return resp, err
}

type schemaUsage struct{ prompt, completion, reasoning int64 }

func usageOf(m *schema.Message) *schemaUsage {
	if m == nil || m.ResponseMeta == nil || m.ResponseMeta.Usage == nil {
		return nil
	}
	return &schemaUsage{prompt: int64(m.ResponseMeta.Usage.PromptTokens), completion: int64(m.ResponseMeta.Usage.CompletionTokens),
		reasoning: int64(m.ResponseMeta.Usage.CompletionTokensDetails.ReasoningTokens)}
}

// rowToMessage rebuilds a stored row for a request. An assistant row's
// reasoning goes back only when the model's maker expects it (keepReasoning
// = providers.SendsReasoningBack): so a new user turn and a resume keep the
// train of thought where there is one to keep, as the live run does.
func rowToMessage(r store.Message, keepReasoning bool) *schema.Message {
	switch r.Role {
	case "user":
		return schema.UserMessage(r.ModelText())
	case "assistant":
		m := &schema.Message{Role: schema.Assistant, Content: r.Content, ReasoningContent: reasoningIf(r.Reasoning, keepReasoning)}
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

func historyMessages(rows []store.Message, keepReasoning bool) []*schema.Message {
	var out []*schema.Message
	for _, r := range rows {
		if r.Role == "tool" && strings.HasPrefix(r.ToolCallID, "script:") {
			continue
		}
		if m := rowToMessage(r, keepReasoning); m != nil {
			out = append(out, m)
		}
	}
	return out
}

func (e *Engine) history(ctx context.Context, rc runScope, goalSeq int64) (store.HistoryWindow, error) {
	read := domain.StartPhase(ctx, domain.History)
	window, err := e.deps.Store.ContinuityWindow(ctx, rc.sessionID, rc.execID, goalSeq, historyTail)
	read.End(err)
	return window, err
}

// rebuiltHistory is the conversation a new run starts from: the session's
// rows, each earlier reply's reasoning kept where the model's maker takes it
// back (the gate — Freehand's list) and, where it does not, left out with a
// note on the timeline (Freehand's "earlier reasoning could not be carried
// over").
func (e *Engine) rebuiltHistory(ctx context.Context, rc runScope, rows []store.Message, in driveInput) []*schema.Message {
	keep := providers.SendsReasoningBack(in.provider, in.req.modelID)
	if !keep {
		if thought := countReasoning(rows); thought > 0 {
			e.emit(ctx, rc, domain.EventAgentStep, fmt.Sprintf("engine: earlier reasoning not carried over — %s/%s does not take it back (%d replies)", in.provider.Name, in.req.modelID, thought))
		}
	}
	return historyMessages(rows, keep)
}

// countReasoning is how many of the stored replies carried thinking.
func countReasoning(rows []store.Message) int {
	n := 0
	for _, r := range rows {
		if r.Role == "assistant" && r.Reasoning != "" {
			n++
		}
	}
	return n
}

func reasoningIf(reasoning string, keep bool) string {
	if !keep {
		return ""
	}
	return reasoning
}

// requestMessages is what goes on the wire: the conversation as it stands
// for a model whose maker takes earlier reasoning back, and a copy with every
// assistant reply's reasoning removed for one that does not — generic
// servers often reject the field. The live conversation keeps its own.
func requestMessages(msgs []*schema.Message, keepReasoning bool) []*schema.Message {
	if keepReasoning {
		return msgs
	}
	out := make([]*schema.Message, 0, len(msgs))
	for _, m := range msgs {
		if m.Role == schema.Assistant && m.ReasoningContent != "" {
			clone := *m
			clone.ReasoningContent = ""
			m = &clone
		}
		out = append(out, m)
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

func (e *Engine) checkRequestFor(provider, modelID, mode string, limit, bytes int) error {
	return e.contextPolicyForRun(provider, modelID, mode).Check(compaction.Request{Model: modelID, Limit: limit, Bytes: bytes})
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
	return compaction.WithWorkingTarget(handcomp.ResolvePolicy(mode, e.contextPolicyFor(provider, modelID)), compaction.AgentWorkingTokens)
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
