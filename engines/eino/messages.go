package eino

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/schema"
)

// buildMessages assembles the model's message list for one step. Root:
// compaction-aware session history. Child: a FRESH context — system
// prompt + the delegated task only (the parent embeds needed context
// in the task; inheriting the whole session transcript pollutes the
// child and bills the parent's history twice).
func (a *Adapter) buildMessages(ctx context.Context, in runInput, childMsgs []*schema.Message, modelFacing map[string][]string) ([]*schema.Message, []*schema.Message, error) {
	var msgs []*schema.Message
	if in.isChild && childMsgs != nil {
		msgs = childMsgs // retained child conversation (tool rounds feed back)
	} else {
		msgs = append(msgs, schema.SystemMessage(in.systemPrompt))
	}
	if in.isChild {
		if childMsgs == nil {
			if notice := in.historyPolicy.nativeNotice(); notice != "" {
				msgs = append(msgs, schema.SystemMessage(notice))
			}
			msgs = append(msgs, schema.UserMessage(in.goal))
			childMsgs = msgs // fresh child context (first step)
		}
	} else {
		hw, err := a.exactRootWindow(ctx, in)
		if err != nil {
			return nil, nil, fmt.Errorf("engine: history: %w", err)
		}
		if hw.Summary != nil {
			msgs = append(msgs, schema.SystemMessage(hw.Summary.Content))
		}
		if hw.HistoricalNotice != "" {
			msgs = append(msgs, schema.SystemMessage(hw.HistoricalNotice))
		}
		if err := a.replayDelegations(ctx, in, hw.Rows); err != nil {
			return nil, nil, fmt.Errorf("engine: project delegation history: %w", err)
		}
		restored := rowsToMessagesOverlay(hw.Rows, modelFacing)
		in.ids.bindReplay(hw.Rows, restored, in.attemptStartSeq)
		history, err := exactToolExchanges(hw.Rows, restored)
		if err != nil {
			return nil, nil, err
		}
		msgs = append(msgs, history...)
	}

	return msgs, childMsgs, nil
}

// completeToolExchanges drops incomplete batches from the model view, not
// the transcript. A crash can leave only the intent and a prefix of results.
func completeToolExchanges(msgs []*schema.Message) []*schema.Message {
	out := make([]*schema.Message, 0, len(msgs))
	for i := 0; i < len(msgs); {
		msg := msgs[i]
		if msg.Role == schema.Tool {
			i++ // orphan
			continue
		}
		if msg.Role != schema.Assistant || len(msg.ToolCalls) == 0 {
			out = append(out, msg)
			i++
			continue
		}
		end := i + 1
		for end < len(msgs) && msgs[end].Role == schema.Tool {
			end++
		}
		if pairedToolExchange(msg.ToolCalls, msgs[i+1:end]) {
			out = append(out, msg)
			byID := make(map[string]*schema.Message, end-i-1)
			for _, result := range msgs[i+1 : end] {
				byID[result.ToolCallID] = result
			}
			for _, call := range msg.ToolCalls {
				out = append(out, byID[call.ID])
			}
		}
		i = end
	}
	return out
}

func pairedToolExchange(calls []schema.ToolCall, results []*schema.Message) bool {
	if len(calls) != len(results) {
		return false
	}
	names := make(map[string]string, len(calls))
	for _, call := range calls {
		if _, duplicate := names[call.ID]; duplicate || call.ID == "" {
			return false
		}
		names[call.ID] = call.Function.Name
	}
	for _, res := range results {
		name, ok := names[res.ToolCallID]
		if !ok || (res.ToolName != "" && res.ToolName != name) {
			return false
		}
		delete(names, res.ToolCallID)
	}
	return true
}
