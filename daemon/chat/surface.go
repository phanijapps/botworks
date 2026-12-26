package chat

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// ExchangeCard is the engine's exchange-scoped result publisher.
type ExchangeCard interface {
	Instructions() string
	Ready() bool
	RedactCall(name, arguments string) (string, bool)
	Complete(context.Context, store.Message, string) (store.Message, domain.TimelineEvent, error)
}

func redactCardIntent(message providers.ChatMessage, card ExchangeCard) providers.ChatMessage {
	if card == nil {
		return message
	}
	history := message
	changed := false
	for i, call := range message.ToolCalls {
		args, redacted := card.RedactCall(call.Function.Name, call.Function.Arguments)
		if !redacted {
			continue
		}
		if !changed {
			history.ToolCalls = slices.Clone(message.ToolCalls)
			history.Reasoning = ""
			history.Replay = nil
			changed = true
		}
		history.ToolCalls[i].Function.Arguments = args
	}
	return history
}

func (s *Service) saveAnswer(ctx context.Context, answer store.Message, card ExchangeCard) (store.Message, error) {
	if card == nil {
		return s.store.CompleteChatExchange(context.WithoutCancel(ctx), answer)
	}
	if strings.TrimSpace(answer.Content) == "" {
		return store.Message{}, errors.New("chat: the result card did not receive a written answer")
	}
	row, event, err := card.Complete(ctx, answer, s.idGen())
	if err != nil {
		return store.Message{}, err
	}
	if s.bus != nil {
		if err := s.bus.Publish(ctx, event); err != nil && ctx.Err() == nil {
			log.Printf("chat: a result card was saved and is available on replay: %v", err)
		}
	}
	return row, nil
}
