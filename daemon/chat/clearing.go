package chat

// The context policy on the chat plane (39): the same `compaction.Clearing`
// the engine applies, over the chat's messages — when a request's
// estimate reaches half the model's input limit, the OLDEST read tool
// results are cleared (stubs in the request), the newest and the unread
// kept, an event on the Timeline. Asked before every round of a send, so
// junk a round produces is cleared before the next request. The stored
// rows keep every byte.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// ContextPolicy clears a request's junk for the given model: it returns
// the indexes to clear and the estimate before and after; nil = no policy.
type ContextPolicy func(provider, model string, limit int, msgs []providers.ChatMessage, toolDefs []providers.ChatToolDef) (cleared []int, before, after int)

// ClearingPolicy is the registry's policy over chat messages: a model
// mapped to a policy that clears (`compaction.Cleaner`) clears; one
// mapped to the bare guard does not.
func ClearingPolicy(forModel func(provider, model string) compaction.ContextPolicy) ContextPolicy {
	if forModel == nil {
		forModel = (*compaction.Policies)(nil).For // the standard policy
	}
	return func(providerName, model string, limit int, msgs []providers.ChatMessage, toolDefs []providers.ChatToolDef) ([]int, int, int) {
		pol := forModel(providerName, model)
		c, ok := pol.(compaction.Cleaner)
		if !ok {
			return nil, 0, 0 // a model mapped to the bare guard clears nothing
		}
		desc := make([]compaction.Message, 0, len(msgs)+1)
		for i := range msgs {
			b, _ := json.Marshal(msgs[i])
			d := compaction.Message{Role: msgs[i].Role, Bytes: len(b) + providers.ReplayBytes(msgs[i].Replay), Cleared: strings.HasPrefix(msgs[i].Content, compaction.ClearedPrefix)}
			if msgs[i].Role == "tool" && !d.Cleared {
				cp := msgs[i]
				cp.Content = compaction.Stub(len(cp.Content))
				if sb, err := json.Marshal(cp); err == nil {
					d.StubBytes = len(sb)
				}
			}
			desc = append(desc, d)
		}
		if n := toolDefBytes(toolDefs); n > 0 {
			desc = append(desc, compaction.Message{Role: compaction.RoleDef, Bytes: n})
		}
		plan := c.Plan(limit, desc)
		return plan.Clear, plan.Before, plan.After
	}
}

// toolDefBytes measures the offered tool definitions as the guard would.
func toolDefBytes(defs []providers.ChatToolDef) int {
	n := 0
	for i := range defs {
		b, _ := json.Marshal(defs[i])
		n += len(b)
	}
	return n
}

// SetContextPolicy installs the policy (39).
func (s *Service) SetContextPolicy(fn ContextPolicy) { s.contextPolicy = fn }

// SetInputBudget names the model's input ceiling in tokens (0 or nil =
// unknown: nothing is cleared).
func (s *Service) SetInputBudget(fn func(provider, model string) int) { s.inputBudget = fn }

// clearContext applies the policy to a request before it is sent; the
// stubs stay in the send's messages, so a later round never clears them
// twice.
func (s *Service) clearContext(ctx context.Context, sessionID, execID, provider, model string, msgs []providers.ChatMessage, toolDefs []providers.ChatToolDef) []providers.ChatMessage {
	if s.contextPolicy == nil || s.inputBudget == nil || len(msgs) == 0 {
		return msgs
	}
	limit := s.inputBudget(provider, model)
	if limit <= 0 {
		return msgs
	}
	cleared, before, after := s.contextPolicy(provider, model, limit, msgs, toolDefs)
	if len(cleared) == 0 {
		return msgs
	}
	msgs = slices.Clone(msgs) // an earlier round's request keeps its own rows
	for _, i := range cleared {
		msgs[i].Content = compaction.Stub(len(msgs[i].Content))
	}
	s.emitCompaction(ctx, sessionID, execID, cleared, before, after, limit, len(msgs))
	return msgs
}

// emitCompaction records the clearing on the Timeline, durable first;
// the live frame carries the text and the stats.
func (s *Service) emitCompaction(ctx context.Context, sessionID, execID string, cleared []int, before, after, limit, messages int) {
	stats := domain.CompactionStats{Strategy: "clear", TokensBefore: before, TokensAfter: after, MessagesBefore: messages, MessagesAfter: messages}
	text := fmt.Sprintf("context: cleared %d tool results (about %d → %d tokens of the model's %d) — the oldest first; the stored rows keep their text", len(cleared), before, after, limit)
	payload, _ := json.Marshal(map[string]any{"text": text, "agent": "root", "compaction": stats})
	evt := store.Event{ID: s.idGen(), SessionID: sessionID, ExecutionID: execID, Kind: string(domain.EventCompactionTriggered), Payload: string(payload)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		_ = s.bus.Publish(context.WithoutCancel(ctx), domain.TimelineEvent{ID: evt.ID, SessionID: sessionID, ExecutionID: execID, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.EventCompactionTriggered, Text: text, Compaction: &stats}) // the caller's, detached: a durable row's publish outlives the request
	}
}

// emitContextEstimate records the estimated input of the actual prepared request.
func (s *Service) emitContextEstimate(ctx context.Context, sessionID, execID, provider, model string, msgs []providers.ChatMessage, tools []providers.ChatToolDef) {
	bytes := toolDefBytes(tools)
	for _, msg := range msgs {
		b, _ := json.Marshal(msg)
		bytes += len(b) + providers.ReplayBytes(msg.Replay)
	}
	text := fmt.Sprintf("engine: thinking · context %d est", compaction.EstimateTokens(bytes))
	if s.inputBudget != nil {
		if limit := s.inputBudget(provider, model); limit > 0 {
			text += fmt.Sprintf(" · budget %d", limit)
		}
	}
	text += " · model " + provider + "/" + model + providers.ReasoningLabel(ctx, provider, model)
	payload, _ := json.Marshal(map[string]any{"text": text, "agent": "root"})
	evt := store.Event{ID: s.idGen(), SessionID: sessionID, ExecutionID: execID, Kind: string(domain.EventAgentStep), Payload: string(payload)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		_ = s.bus.Publish(context.WithoutCancel(ctx), domain.TimelineEvent{ID: evt.ID, SessionID: sessionID, ExecutionID: execID, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.EventAgentStep, Text: text})
	}
}
