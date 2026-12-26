package eino

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/schema"
)

// seedMessages supplies exact root history or the child's fresh task.
func (a *Adapter) seedMessages(ctx context.Context, in runInput) (seed []*schema.Message, summary string, err error) {
	if in.isChild {
		seed := []*schema.Message{}
		if notice := in.historyPolicy.nativeNotice(); notice != "" {
			seed = append(seed, schema.SystemMessage(notice))
		}
		return append(seed, schema.UserMessage(in.goal)), "", nil
	}
	hw, err := a.exactRootWindow(ctx, in)
	if err != nil {
		return nil, "", fmt.Errorf("engine: history: %w", err)
	}
	if hw.Summary != nil {
		summary = hw.Summary.Content
	}
	if err := a.replayDelegations(ctx, in, hw.Rows); err != nil {
		return nil, "", fmt.Errorf("engine: project delegation history: %w", err)
	}
	restored := rowsToMessages(hw.Rows)
	in.ids.bindReplay(hw.Rows, restored, in.attemptStartSeq)
	history, err := exactToolExchanges(hw.Rows, restored)
	if err != nil {
		return nil, "", err
	}
	if hw.HistoricalNotice != "" {
		history = append([]*schema.Message{schema.SystemMessage(hw.HistoricalNotice)}, history...)
	}
	return history, summary, nil
}
