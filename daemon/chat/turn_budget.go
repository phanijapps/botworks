package chat

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

const (
	recallLimit   = 12000
	answerReserve = 1000
	toolReserve   = 1500
	budgetNote    = "Recall allowance reached. No tools are available. Give a grounded final answer from the evidence already available, with dates and limitations. If a reliable answer is impossible, explain what remains unknown."
)

// ErrIncomplete means the turn ended without a usable synthesis.
var ErrIncomplete = errors.New("chat: incomplete recall: the turn allowance was reached without a final answer")

// The ledger belongs to one accepted exchange. Provider observations retain
// missing counters, while estimates are used solely for the soft allowance.
type turnLedger struct {
	started                                time.Time
	reported                               domain.Usage
	answerCache                            domain.Counter // transcript keeps the provider report even if its breakdown is inconsistent
	requests, tools, retries, finals       int
	estimatedInput, estimatedOutput, spent int64
	bounded, synthesis                     bool
}

// Keep individual reports and their sums exactly representable in the
// generated browser client. Invalid reports count as missing, never zero.
func validCounter(c domain.Counter, total domain.Counter) domain.Counter {
	const maxSafeInteger = 1<<53 - 1
	if c.Value < 0 || c.Value > maxSafeInteger-total.Value {
		return domain.Counter{}
	}
	return c
}

func (l *turnLedger) record(res providers.ChatResponse, estimate int, final, retry bool) domain.Usage {
	l.requests++
	if final {
		l.finals++
	}
	if retry {
		l.retries++
	}
	got := res.Usage.ObservedUsage()
	got.Input = validCounter(got.Input, l.reported.Input)
	got.Output = validCounter(got.Output, l.reported.Output)
	transcriptCache := validCounter(got.Cached, l.answerCache)
	l.answerCache.Value += transcriptCache.Value
	l.answerCache.Reports += transcriptCache.Reports
	got.Cached = validCounter(got.Cached, l.reported.Cached)
	if got.Input.Reports == 0 || got.Cached.Value > got.Input.Value {
		got.Cached = domain.Counter{}
	}
	l.reported.Input.Value += got.Input.Value
	l.reported.Input.Reports += got.Input.Reports
	l.reported.Output.Value += got.Output.Value
	l.reported.Output.Reports += got.Output.Reports
	l.reported.Cached.Value += got.Cached.Value
	l.reported.Cached.Reports += got.Cached.Reports
	l.estimatedInput += int64(estimate)
	body, _ := json.Marshal(res.Message)
	output := int64((len(body) + 2) / 3)
	l.estimatedOutput += output
	if got.Input.Reports == 0 {
		l.spent += int64(estimate)
	} else {
		l.spent += got.Input.Value
	}
	if got.Output.Reports == 0 {
		l.spent += output
	} else {
		l.spent += got.Output.Value
	}
	return got
}

func (l *turnLedger) snapshot() store.ChatResponseUsage {
	return store.ChatResponseUsage{ChatTotals: store.ChatTotals{Usage: l.reported, Requests: l.requests}, DurationMS: time.Since(l.started).Milliseconds(), Tools: l.tools}
}

// Account for the next request's existing context, outstanding intent,
// a conservative result allowance per call and a separate final synthesis.
func (l *turnLedger) stopExpansion(bytes int, message providers.ChatMessage) bool {
	if !l.bounded || l.synthesis {
		return false
	}
	intent, _ := json.Marshal(message)
	next := compaction.EstimateTokens(bytes+len(intent)) + len(message.ToolCalls)*toolReserve
	reserve := compaction.EstimateTokens(bytes) + answerReserve
	return l.spent+int64(next+reserve) > recallLimit
}

// A larger-than-projected tool result can consume the allowance. Recheck
// before dispatch and before offering anything on the legacy final retry.
func (l *turnLedger) mustSynthesize(messages []providers.ChatMessage, toolBytes int) bool {
	if !l.bounded || l.synthesis || l.requests == 0 {
		return false
	}
	next := compaction.EstimateTokens(chatRequestBytes(messages, toolBytes))
	return l.spent+int64(2*next+answerReserve) > recallLimit
}

func (l *turnLedger) incomplete(res providers.ChatResponse) bool {
	return l.synthesis && (len(res.Message.ToolCalls) > 0 || res.FinishReason == "tool_calls" || res.FinishReason == "length" || strings.TrimSpace(res.Message.Content) == "")
}
