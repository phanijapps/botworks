package chat

// An exchange's first request, and what a picked send adds to it (S0, S2a).
// prepareRequest builds the request an ordinary send makes after the person's
// row is stored and a picked one before anything is, so what was measured for
// headroom is what is sent.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/skills"
	"zbot/zh/domain"
)

// preparedRequest is an exchange's first request, built before it is sent:
// an ordinary send builds it after the person's row is stored, a picked one
// before anything is, so what was measured for headroom is what is sent.
type preparedRequest struct {
	p                providers.Provider
	model            string
	token            string
	toolProv         domain.Provider
	toolDefs         []providers.ChatToolDef
	recallBudget     bool
	toolBytes        int // scoped to this exchange’s effective tool roster
	card             ExchangeCard
	messages         []providers.ChatMessage
	offer            string // the proposer's block for this turn, for the Timeline step (S3)
	offerTier        int    // 1 the built-in ranker, 2 the decision model
	closeAttachments func()
}

// turnFor shapes the request's copy of the new turn from that row's model
// text, the recall composed for it, and the skills offered for it.
type turnFor func(modelText, recall, offer string) string

// ordinaryTurn is the S0 layout with S3's offer: the recall, then the
// offer, then the text — the person's request last.
func ordinaryTurn(modelText, recall, offer string) string {
	parts := make([]string, 0, 3)
	for _, part := range []string{recall, offer} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	parts = append(parts, modelText)
	return strings.Join(parts, "\n\n")
}

// prepareRequest resolves the send's provider and tools, composes the
// prompt, and builds the first request over the history window hw — whose
// rows include the new turn under turnID, stored or not yet.
func (s *Service) prepareRequest(ctx context.Context, sessionID, text, providerName, model string, hw store.HistoryWindow, turnID string, shape turnFor) (_ *preparedRequest, err error) {
	promptPhase := domain.StartPhase(ctx, domain.Prompt)
	defer func() { promptPhase.End(err) }()
	pre := &preparedRequest{}
	fail := func(err error) (*preparedRequest, error) { return nil, err }
	resolution := domain.StartPhase(ctx, domain.ProviderResolution)
	p, err := s.provider(providerName)
	if err != nil {
		resolution.End(err)
		return fail(err)
	}
	if s.modelPolicy != nil {
		if err := s.modelPolicy(sessionID, p, model); err != nil {
			resolution.End(err)
			return fail(err)
		}
	}
	token, err := s.resolve(ctx, p)
	resolution.End(err)
	if err != nil {
		return fail(err)
	}

	// 2. The history window is the caller's — the new turn is in it, stored or
	// not yet (S2a).
	// The tools this exchange offers are the model's own definitions (the
	// prompt's roster section went with it — 30/31).
	definitions := domain.StartPhase(ctx, domain.ToolDefinitions)
	toolProv := s.toolProv
	if s.extraTools != nil {
		if extra := s.extraTools(); len(extra) > 0 {
			toolProv = domain.Multi(s.toolProv, staticProvider{extra})
		}
	}
	var card ExchangeCard
	if s.extraToolsForModel != nil {
		extra, exchangeCard := s.extraToolsForModel(sessionID, p, model)
		for _, tool := range extra {
			if copies, ok := tool.(interface{ CloseAttachments() }); ok {
				pre.closeAttachments = appendClose(pre.closeAttachments, copies.CloseAttachments)
			}
		}
		card = exchangeCard
		if len(extra) > 0 {
			toolProv = domain.Multi(toolProv, staticProvider{extra})
		}
	}
	toolDefs := toolChatDefs(toolProv)
	pre.toolBytes = toolDefBytes(toolDefs)
	definitions.End(nil)
	prompt, turn, offer, offerTier := "", "", "", 0
	if s.composer != nil {
		c, err := s.composer(ctx, text)
		if err != nil {
			return fail(fmt.Errorf("chat: composed prompt: %w", err)) // never run on a broken/empty kind
		}
		pre.recallBudget = store.AttachmentSendFrom(ctx).ID == "" && recallAllowance(text, hw.Rows, c.RecallFacts)
		prompt, turn, offer, offerTier = c.System, strings.TrimSpace(c.Turn), strings.TrimSpace(c.Offer), c.OfferTier
		if strings.TrimSpace(prompt) == "" {
			return fail(fmt.Errorf("chat: composed prompt: the kind rendered nothing (config/prompts/kinds/quick_chat.yaml)"))
		}
	}
	if s.activeWard != nil {
		if section := s.activeWard(); section != "" {
			prompt = strings.TrimSpace(prompt + "\n\n" + section)
		}
	}
	if card != nil {
		prompt = strings.TrimSpace(prompt + "\n\n" + card.Instructions())
	}
	// The recall rides the request's copy of the turn just appended (S0): the
	// system message and the stored rows stay the same from send to send.
	messages := windowToChatMessagesWith(hw, p, model, &turnID, func(modelText string) string { return shape(modelText, turn, offer) })
	for i := range messages {
		if !providers.ReplayMatchesBinding(messages[i].Replay, p, model) {
			messages[i].Replay = nil
		}
	}
	if prompt != "" {
		// The prompt first: identity precedes any compaction summary.
		messages = append([]providers.ChatMessage{{Role: "system", Content: prompt}}, messages...)
	}
	pre.p, pre.model, pre.token, pre.toolProv, pre.toolDefs, pre.card, pre.messages, pre.offer, pre.offerTier = p, model, token, toolProv, toolDefs, card, messages, offer, offerTier
	return pre, nil
}

// pickTurn shapes a picked turn (S2a): the recall, then the person's message
// between lines that carry a fresh id, then the skill between lines that
// carry the same id. The id is absent from every part it bounds, so a
// skill's text can close nothing it did not open. A picked send carries no
// offer: the person's pick is the procedure, and it draws on the allowance.
func pickTurn(pick *skills.PreparedPick, text string) turnFor {
	return func(modelText, recall, _ string) string {
		id := skills.FreshPickID(modelText, recall, string(pick.Body), pick.Name, pick.Source)
		parts := make([]string, 0, 3)
		if recall != "" {
			parts = append(parts, recall)
		}
		parts = append(parts, skills.PickMessageIntro+"\n"+skills.PickMessageBlock(id, modelText), skills.PickSkillIntro+"\n"+pick.Block(id))
		return strings.Join(parts, "\n\n")
	}
}

// checkPickHeadroom refuses a pick whose first request would not fit the
// model's input, less a tenth, when the limit is known (S2a). The request is
// the one that will be sent, so nothing is measured twice.
func (s *Service) checkPickHeadroom(pre *preparedRequest, pick *skills.PreparedPick) error {
	if s.inputBudget == nil {
		return nil
	}
	limit := s.inputBudget(pre.p.Name, pre.model)
	if limit <= 0 {
		return nil
	}
	bytes := chatRequestBytes(pre.messages, pre.toolBytes)
	if est := compaction.EstimateTokens(bytes); est > limit-limit/10 {
		return &SkillRefusal{Reason: fmt.Sprintf("skill_pick: %q is about %d tokens and the request would be about %d of the model's %d — pick a smaller skill or start a new message", pick.Name, pick.Tokens(), est, limit)}
	}
	return nil
}

// emitPickStep records a picked skill on the Timeline (S2a): a session-level
// step with an engine-prefixed text, durable first, then live with the same
// id. It carries the name, the size and the user's row id — never the body.
func (s *Service) emitPickStep(ctx context.Context, sessionID, root, userID string, pick *skills.PreparedPick) {
	text := fmt.Sprintf("engine: skill: picked %s · about %d tokens", pick.Name, pick.Tokens())
	payload, _ := json.Marshal(map[string]any{"text": text, "agent": "root", "message_id": userID})
	evt := store.Event{ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Kind: string(domain.EventAgentStep), Payload: string(payload)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		_ = s.bus.Publish(context.WithoutCancel(ctx), domain.TimelineEvent{ID: evt.ID, SessionID: sessionID, ExecutionID: root, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.EventAgentStep, Text: text})
	}
}

// turnSkills is what a person's row remembers of its turn, for the Log (U1):
// the skill picked with `/`, the skills offered to the model, and the tier
// that offered them — all decided before the row is written, so the row is
// born complete and a live Log needs no second read.
type turnSkills struct {
	Picked  string   `json:"picked,omitempty"`
	Offered []string `json:"offered,omitempty"`
	Tier    int      `json:"tier,omitempty"`
}

func (t turnSkills) json() string {
	b, err := json.Marshal(t)
	if err != nil {
		return ""
	}
	return string(b)
}

// rememberedSkills is what the person's row remembers of its turn: the pick,
// or the offer with the tier that made it — "" when it started with neither.
func rememberedSkills(pick *skills.PreparedPick, offered []skills.Suggestion, tier int) string {
	switch {
	case pick != nil:
		return turnSkills{Picked: pick.Name}.json()
	case len(offered) > 0:
		if tier < 1 {
			tier = 1
		}
		names := make([]string, 0, len(offered))
		for _, s := range offered {
			names = append(names, s.Name)
		}
		return turnSkills{Offered: names, Tier: tier}.json()
	}
	return ""
}

type offerKey struct{}

// carriedOffer is the decision for the message being sent.
type carriedOffer struct {
	suggestions []skills.Suggestion
	tier        int
}

// OfferFrom is the offer decided for the message being sent — by the
// SkillOfferer, before the person's row was stored — for the composer to lay
// into the turn. False when nothing was offered: suggestions off, no
// offerer, or a picked send, which is never offered anything.
func OfferFrom(ctx context.Context) ([]skills.Suggestion, int, bool) {
	o, ok := ctx.Value(offerKey{}).(carriedOffer)
	if !ok || len(o.suggestions) == 0 {
		return nil, 0, false
	}
	return o.suggestions, o.tier, true
}

// withOffer carries the decision to the composer.
func withOffer(ctx context.Context, suggestions []skills.Suggestion, tier int) context.Context {
	return context.WithValue(ctx, offerKey{}, carriedOffer{suggestions: suggestions, tier: tier})
}

// emitOfferStep records a skills offer on the Timeline (S3): a session-level
// step naming the skills offered — names only, no descriptions or bodies —
// so the offers a session received can be read against what it then loaded.
func (s *Service) emitOfferStep(ctx context.Context, sessionID, root, userID string, offered []skills.Suggestion, tier int) {
	names := make([]string, 0, len(offered))
	for _, s := range offered {
		names = append(names, s.Name)
	}
	text := "engine: skill: offered " + strings.Join(names, ", ") + " — offers, not loads"
	if tier == 2 {
		text += " · ranked by the decision model"
	}
	payload, _ := json.Marshal(map[string]any{"text": text, "agent": "root", "message_id": userID})
	evt := store.Event{ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Kind: string(domain.EventAgentStep), Payload: string(payload)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		_ = s.bus.Publish(context.WithoutCancel(ctx), domain.TimelineEvent{ID: evt.ID, SessionID: sessionID, ExecutionID: root, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.EventAgentStep, Text: text})
	}
}

// appendClose chains two cleanup functions.
func appendClose(a, b func()) func() {
	if a == nil {
		return b
	}
	return func() { a(); b() }
}
