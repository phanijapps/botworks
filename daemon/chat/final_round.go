package chat

// The final round (29): a send's last completion offers no tools, so the
// model must answer. A model that has just made six tool calls in a row
// keeps asking for a seventh anyway (glm-5.3 did), and the send used to
// fail there — six rounds of the person's rows already on the Timeline,
// an error in the UI, nothing answered. Everything here is request-only
// or the closing row; the transcript never gains a note or an unpaired
// call.

import (
	"context"
	"database/sql"
	"strings"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// finalRoundNote is told to the model on the final round (29) — in the
// request only, never a transcript row: a model that has just made six
// tool calls in a row keeps asking for a seventh even with no tool
// offered (glm-5.3 did), and the send used to fail there. It rides the
// leading system message, where every request carries its instructions.
const stagedCardNote = "The result card is staged. Write the complete standalone answer now in text, including essential findings or caveats."

const finalRoundNote = "Tool rounds for this message are used up: no tool can run now. Answer the person from what you have, in text."

// noToolNow answers the dropped call in the retry's request: a
// well-formed pair the model can read (its call, refused) — request-only.
const noToolNow = "No tool can run now — answer in text."

// withNote adds the final round's note to a request: the system prompt's
// last lines, or a leading system message when the request has none.
func withNote(request []providers.ChatMessage, note string) []providers.ChatMessage {
	if len(request) > 0 && request[0].Role == "system" {
		head := request[0]
		head.Content = strings.TrimSpace(head.Content + "\n\n" + note)
		return append([]providers.ChatMessage{head}, request[1:]...)
	}
	return append([]providers.ChatMessage{{Role: "system", Content: note}}, request...)
}

// roundsSpentAnswer is the row the person gets when the model still
// will not answer after the note: an honest close, not a failed send —
// the rounds' rows are already theirs.
const roundsSpentAnswer = "I used up this message's tool rounds without reaching an answer. Send another message and I will continue from what I found."

// answerRow closes the exchange with the model's text (the usage of
// every call behind it).
func (s *Service) answerRow(ctx context.Context, sessionID, root, providerName, model string, res providers.ChatResponse, ledger *turnLedger, outcome *SendOutcome, fail func(error) SendOutcome, card ExchangeCard) SendOutcome {
	turn := ledger.snapshot()
	usage := turn.Usage
	answer := store.Message{
		ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Role: "assistant",
		Content: res.Message.Content, Reasoning: res.Message.Reasoning, ResponseReplay: providers.EncodeReplay(res.Message.Replay),
		Provider: providerName, Model: model,
		PromptTokens:     sql.NullInt64{Int64: usage.Input.Value, Valid: usage.Input.Reports > 0},
		CompletionTokens: sql.NullInt64{Int64: usage.Output.Value, Valid: usage.Output.Reports > 0},
		CachedTokens:     sql.NullInt64{Int64: ledger.answerCache.Value, Valid: ledger.answerCache.Reports > 0},
	}
	save := domain.StartPhase(ctx, domain.Persistence)
	assistant, err := s.saveAnswer(store.WithChatUsage(ctx, turn), answer, card)
	save.End(err)
	if err != nil {
		return fail(err)
	}
	delivery := domain.StartPhase(ctx, domain.Delivery)
	s.emitEvent(assistant, root, "")
	delivery.End(nil)
	outcome.Rows = append(outcome.Rows, assistant)
	outcome.EndCursor = assistant.Seq
	return *outcome
}
