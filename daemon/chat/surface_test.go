package chat

import (
	"testing"

	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

type redactingTestCard struct{ ExchangeCard }

func (redactingTestCard) Ready() bool          { return false }
func (redactingTestCard) Instructions() string { return "Publish a result card when useful." }
func (redactingTestCard) RedactCall(name, arguments string) (string, bool) {
	if name == "bash" && arguments == "private draft" {
		return "card withheld", true
	}
	return arguments, false
}

func TestExhaustedQuickChatRedactsRefusedCardDraft(t *testing.T) {
	stray := toolCallResp("card-call", "bash", "private draft")
	stray.Message.Reasoning = "private reasoning"
	model := &fakeCompleter{responses: append(sixToolRounds(), stray, plainResp("complete"))}
	svc, _ := newService(t, model)
	svc.SetExchangeTools(func(string, providers.Provider, string) ([]domain.Tool, ExchangeCard) {
		return nil, redactingTestCard{}
	})
	out := svc.SendIn(t.Context(), DefaultSessionID, "dig", "ollama", "m1")
	if out.Err != nil {
		t.Fatal(out.Err)
	}
	if model.calls != MaxToolRounds+2 || model.seenTools[MaxToolRounds] != 0 || model.seenTools[MaxToolRounds+1] != 0 {
		t.Fatalf("expected two tool-free requests at the round limit, got %v", model.seenTools)
	}
	for i, message := range model.lastMessages {
		for _, call := range message.ToolCalls {
			if call.ID != "card-call" {
				continue
			}
			if call.Function.Arguments != "card withheld" || message.Reasoning != "" {
				t.Fatal("retry retained private card arguments or reasoning")
			}
			if i+1 >= len(model.lastMessages) || model.lastMessages[i+1].ToolCallID != call.ID {
				t.Fatal("retry dropped the matching tool result")
			}
			return
		}
	}
	t.Fatal("retry dropped the refused call")
}
