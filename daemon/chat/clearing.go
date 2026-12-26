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
	"zbot/engine/einohand/skills"
	"zbot/zh/domain"
)

// ContextPolicy selects the model's guard and optional clearing policy.
type ContextPolicy func(provider, model string) compaction.ContextPolicy

// ClearingPolicy adapts the shared policy registry to Quick Chat.
func ClearingPolicy(forModel func(provider, model string) compaction.ContextPolicy) ContextPolicy {
	if forModel == nil {
		forModel = (*compaction.Policies)(nil).For
	}
	return func(provider, model string) compaction.ContextPolicy {
		policy := forModel(provider, model)
		if policy == nil {
			policy = compaction.One{}
		}
		return compaction.WithWorkingTarget(policy, compaction.ChatWorkingTokens)
	}
}

func describeChat(msgs []providers.ChatMessage, toolBytes int, references map[int]string) ([]compaction.Message, int) {
	bytes := toolBytes
	desc := make([]compaction.Message, 0, len(msgs)+1)
	for i, msg := range msgs {
		b, _ := json.Marshal(msg)
		d := compaction.Message{Role: msg.Role, Bytes: len(b) + providers.ReplayBytes(msg.Replay), Cleared: strings.HasPrefix(msg.Content, compaction.ClearedPrefix), Protected: compaction.ProtectedTool(msg.Capability) || compaction.ProtectedTool(msg.Name) || msg.Replay != nil}
		if msg.FocusedSource != nil {
			d.SourceSeq = *msg.FocusedSource
			d.RequiredSource = d.SourceSeq == 0
		}
		if msg.Role == "tool" && !d.Cleared && !d.Protected {
			ref := references[i]
			if excerpt := compaction.EvidenceExcerpt(msg.Capability, msg.Content, ref); excerpt != "" {
				cp := msg
				cp.Content = excerpt
				if b, err := json.Marshal(cp); err == nil {
					d.Excerpt = excerpt
					d.ExcerptBytes = len(b)
					d.Evidence = compaction.RepeatableEvidence(msg.Capability, msg.Content, ref)
				}
			}
			cp := msg
			cp.Content = compaction.Stub(len(cp.Content))
			if sb, err := json.Marshal(cp); err == nil {
				d.StubBytes = len(sb)
			}
		}
		desc = append(desc, d)
		bytes += d.Bytes
	}
	if toolBytes > 0 {
		desc = append(desc, compaction.Message{Role: compaction.RoleDef, Bytes: toolBytes})
	}
	return desc, bytes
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

// prepareRound checks the final shape, including any tool-free note or
// refused call pair. Only the original message prefix carries stubs onward.
func (s *Service) prepareRound(ctx context.Context, sessionID, root, provider, model string, request []providers.ChatMessage, toolBytes int, clear bool) ([]providers.ChatMessage, int, error) {
	limit := 0
	if s.inputBudget != nil {
		limit = s.inputBudget(provider, model)
	}
	var references map[int]string
	for i, msg := range request {
		if msg.Role != "tool" {
			continue
		}
		var ref string
		if msg.Recovery != nil {
			ref = msg.Recovery()
		}
		if ref != "" {
			if references == nil {
				references = make(map[int]string)
			}
			references[i] = ref
		}
		safe := compaction.AuthorizeLocations(msg.Capability, msg.Content, ref)
		if safe != msg.Content {
			request = slices.Clone(request)
			request[i].Content = safe
		}
	}
	var policy compaction.ContextPolicy = compaction.InputGuard{}
	if s.contextPolicy != nil {
		policy = s.contextPolicy(provider, model)
	}
	bytes := 0
	if cleaner, ok := policy.(compaction.Cleaner); ok && clear && limit > 0 {
		phase := domain.StartPhase(ctx, domain.Compaction)
		described, measured := describeChat(request, toolBytes, references)
		bytes = measured
		plan := cleaner.Plan(limit, described)
		if len(plan.Clear) > 0 {
			bytes = 0 // the final shape must be measured again after replacement
			request = slices.Clone(request)
			for _, i := range plan.Clear {
				request[i].Content = plan.Replacement(i, len(request[i].Content))
			}
			s.emitCompaction(ctx, sessionID, root, plan, limit, len(request))
		}
		phase.End(nil)
	}
	if bytes == 0 {
		bytes = chatRequestBytes(request, toolBytes)
	}
	if err := policy.Check(compaction.Request{Model: model, Limit: limit, Bytes: bytes}); err != nil {
		return nil, 0, err
	}
	return request, bytes, nil
}

func chatRequestBytes(msgs []providers.ChatMessage, toolBytes int) int {
	bytes := toolBytes
	for _, msg := range msgs {
		b, _ := json.Marshal(msg)
		bytes += len(b) + providers.ReplayBytes(msg.Replay)
	}
	return bytes
}

// emitCompaction records the clearing on the Timeline, durable first;
// the live frame carries the text and the stats.
func (s *Service) emitCompaction(ctx context.Context, sessionID, execID string, plan compaction.ClearingPlan, limit, messages int) {
	stats := domain.CompactionStats{Strategy: "clear", TokensBefore: plan.Before, TokensAfter: plan.After, MessagesBefore: messages, MessagesAfter: messages}
	text := plan.Description(limit)
	payload, _ := json.Marshal(map[string]any{"text": text, "agent": "root", "compaction": stats})
	evt := store.Event{ID: s.idGen(), SessionID: sessionID, ExecutionID: execID, Kind: string(domain.EventCompactionTriggered), Payload: string(payload)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		_ = s.bus.Publish(context.WithoutCancel(ctx), domain.TimelineEvent{ID: evt.ID, SessionID: sessionID, ExecutionID: execID, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.EventCompactionTriggered, Text: text, Compaction: &stats}) // the caller's, detached: a durable row's publish outlives the request
	}
}

// emitContextEstimate records the estimated input of the actual prepared request.
func (s *Service) emitContextEstimate(ctx context.Context, sessionID, execID, provider, model string, bytes int) {
	text := fmt.Sprintf("engine: thinking · context %d est", compaction.EstimateTokens(bytes))
	if s.inputBudget != nil {
		if limit := s.inputBudget(provider, model); limit > 0 {
			text += fmt.Sprintf(" · budget %d", limit)
		}
	}
	text += " · model " + provider + "/" + model + providers.ReasoningLabel(ctx, provider, model)
	s.emitStep(ctx, sessionID, execID, text)
}

// toolContext is the context a tool of this exchange runs under: the run's
// identity, and — when the model's input limit is known — the round's
// headroom, so a capability that adds to the context can refuse what would
// not fit (a skill load, S1).
func (s *Service) toolContext(ctx context.Context, sessionID, root, provider, model string, bytes int) context.Context {
	ctx = domain.WithRunScope(ctx, domain.RunScope{SessionID: sessionID, ExecutionID: root, Agent: "root", Realm: domain.RealmUser})
	if s.inputBudget == nil {
		return ctx
	}
	limit := s.inputBudget(provider, model)
	if limit <= 0 {
		return ctx
	}
	return skills.WithHeadroom(ctx, skills.Headroom{Limit: limit, Used: compaction.EstimateTokens(bytes)})
}
