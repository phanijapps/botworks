package einohand

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

// A streaming capability is explicit. A generic Stream implementation may
// just wrap Generate, or be unsupported. Never retry a dispatched request.
type answerGenerator interface {
	generateAnswer(context.Context, []*schema.Message, func(providers.ChatStreamDelta)) (*schema.Message, error)
}

type answerModel struct {
	model.ToolCallingChatModel
	stream *responsesModel
}

func (m *answerModel) generateAnswer(ctx context.Context, input []*schema.Message, delta func(providers.ChatStreamDelta)) (*schema.Message, error) {
	return m.stream.generateAnswer(ctx, input, delta)
}

// Only the final tool-free request has an unambiguous answer channel.
// Checkpoints, tool-bearing rounds, delegated work and structured surfaces
// stay behind their existing validation and commit boundaries.
func (e *Engine) finalAnswer(ctx context.Context, in driveInput, rc runScope, msgs []*schema.Message, bytes int, staged bool) (*schema.Message, error) {
	stream, ok := in.chatFree.(answerGenerator)
	if !ok || in.req.child || staged || in.req.wantSurface || rc.goalMessageID == "" || e.deps.Bus == nil {
		return observedGenerate(ctx, in.chatFree, msgs, bytes)
	}
	var prefix strings.Builder
	var last time.Time
	var sent int
	return observeRequest(ctx, bytes, func(ctx context.Context) (*schema.Message, error) {
		resp, err := stream.generateAnswer(ctx, msgs, func(d providers.ChatStreamDelta) {
			if ctx.Err() != nil || d.Fallback || d.Kind != providers.DeltaContent || d.Text == "" || sent >= 32 {
				return
			}
			// Bound both the number of frames and the total bytes copied.
			// A later snapshot repairs any dropped intermediate delivery.
			if prefix.Len()+len(d.Text) > 8192 {
				sent = 32
				return
			}
			prefix.WriteString(d.Text)
			now := time.Now()
			if now.Sub(last) < 50*time.Millisecond {
				return
			}
			last = now
			sent++
			err := e.publish(ctx, domain.TimelineEvent{
				ID: newEventID(), SessionID: rc.sessionID, ExecutionID: rc.execID,
				Agent: rc.agent, Kind: domain.EventChatDelta, Timestamp: now.UTC(),
				AgentAnswer: &domain.AgentAnswerPreview{GoalMessageID: rc.goalMessageID, Content: prefix.String()},
			})
			if err != nil {
				// A closed bus ends previews. The durable answer is independent.
				sent = 32
			}
		})
		if err != nil {
			return nil, err
		}
		return resp, nil
	})
}

func validateAnswer(resp *schema.Message) error {
	if resp == nil || len(resp.ToolCalls) != 0 || strings.TrimSpace(resp.Content) == "" ||
		(resp.ResponseMeta != nil && resp.ResponseMeta.FinishReason != "" && resp.ResponseMeta.FinishReason != "stop") {
		return errors.New("incomplete final answer")
	}
	return nil
}

func observedTurn(ctx context.Context, chat model.ToolCallingChatModel, msgs []*schema.Message, bytes int) (*schema.Message, error) {
	resp, err := observedGenerate(ctx, chat, msgs, bytes)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, errors.New("missing model response")
	}
	if resp.ResponseMeta != nil && resp.ResponseMeta.FinishReason != "" {
		want := "stop"
		if len(resp.ToolCalls) > 0 {
			want = "tool_calls"
		}
		if resp.ResponseMeta.FinishReason != want {
			return nil, errors.New("incomplete model response")
		}
	}
	return resp, validateCalls(resp.ToolCalls)
}

// Reject ambiguous identities before dispatch. Complete calls with invalid
// arguments still receive the existing per-call refusal for model recovery.
func validateCalls(calls []schema.ToolCall) error {
	seen := make(map[string]bool, len(calls))
	for _, call := range calls {
		if strings.TrimSpace(call.ID) == "" || seen[call.ID] || strings.TrimSpace(call.Function.Name) == "" ||
			(call.Type != "" && call.Type != "function") {
			return errors.New("invalid or incomplete tool call")
		}
		seen[call.ID] = true
	}
	return nil
}
