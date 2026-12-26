package einohand

// Context clearing bridged through einohand/compaction (39).

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"

	handcomp "zbot/engine/einohand/compaction"
	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

const clearedPrefix = handcomp.ClearedPrefix

// requestMeter is request-only. Its suffix is measured with the model's
// actual framing and updated after any reduction, never written to history.
type requestMeter struct {
	step, budget int
	totals       *schemaUsage
	elapsed      time.Duration
	instruction  string
}

func (m requestMeter) apply(msgs []*schema.Message, toolBytes int, last *schema.Message) {
	if m.step == 0 {
		return
	}
	cp := *last
	base := strings.TrimRight(cp.Content, "\n") + "\n\n"
	suffix := ""
	if m.instruction != "" {
		suffix = "\n" + m.instruction
	}
	bytes := requestBytes(msgs, nil) + toolBytes
	original, _ := json.Marshal(msgs[len(msgs)-1])
	// Only the final message changes during meter convergence.
	fixed := bytes - len(original)
	msgs[len(msgs)-1] = &cp
	for range 3 {
		cp.Content = base + meterLine(m.step, m.budget, bytes, m.totals, m.elapsed) + suffix
		encoded, _ := json.Marshal(&cp)
		next := fixed + len(encoded)
		if compaction.EstimateTokens(next) == compaction.EstimateTokens(bytes) {
			return
		}
		bytes = next
	}
}

func (e *Engine) clearContext(ctx context.Context, in driveInput, rc runScope, limit int, msgs []*schema.Message, toolBytes int, history, live []*schema.Message, meter requestMeter) []*schema.Message {
	phase := domain.StartPhase(ctx, domain.Compaction)
	defer phase.End(nil)
	pol := e.contextPolicyForRun(in.provider.Name, in.req.modelID, in.req.compaction)
	var references map[*schema.Message]string
	for i, msg := range msgs {
		if msg.Role != schema.Tool {
			continue
		}
		var ref string
		if verify := rc.recovery[msg]; verify != nil {
			ref = verify()
		}
		safe := compaction.AuthorizeLocations(msg.ToolName, msg.Content, ref)
		if msg.ToolName == managedJobName && rc.recovery[msg] != nil && ref == "" {
			safe = "Managed job result unavailable after access changed."
		}
		if safe != msg.Content {
			cp := *msg
			cp.Content = safe
			msgs[i] = &cp
		}
		if ref != "" {
			if references == nil {
				references = make(map[*schema.Message]string)
			}
			references[msgs[i]] = ref
		}
	}
	last := msgs[len(msgs)-1]
	meter.apply(msgs, toolBytes, last)
	focus := in.focus
	if len(live) > 0 {
		focus = nil
	}
	stats, text := handcomp.ClearMeasured(pol, limit, msgs, toolBytes, references, focus)
	if stats == nil {
		return msgs
	}
	if meter.step > 0 {
		meter.apply(msgs, toolBytes, last)
		after := compaction.EstimateTokens(requestBytes(msgs, nil) + toolBytes)
		if stats.TokensAfter != after {
			text = strings.Replace(text, fmt.Sprintf("→ %d tokens", stats.TokensAfter), fmt.Sprintf("→ %d tokens", after), 1)
			stats.TokensAfter = after
		}
	}
	// Carry only the changed tool bodies into later rounds. The provider may
	// retain earlier request pointers, and the final note belongs to this send.
	offset := len(msgs) - len(history) - len(live)
	if in.req.goal != "" {
		offset--
	}
	for i := range history {
		if msgs[offset+i].Role == schema.Tool && strings.HasPrefix(msgs[offset+i].Content, clearedPrefix) {
			history[i] = msgs[offset+i]
		}
	}
	for i := range live {
		m := msgs[len(msgs)-len(live)+i]
		if m.Role == schema.Tool && strings.HasPrefix(m.Content, clearedPrefix) {
			live[i] = m
		}
	}
	e.emitEvent(ctx, rc, domain.EventCompactionTriggered, text,
		&domain.TimelineEvent{Kind: domain.EventCompactionTriggered, Compaction: stats},
		map[string]any{"text": text, "agent": rc.agent, "compaction": stats})
	return msgs
}

// emitContextEstimate reports the prepared request with the same estimate used by the input guard.
func (e *Engine) emitContextEstimate(ctx context.Context, rc runScope, provider, model string, limit, bytes int) {
	text := fmt.Sprintf("engine: thinking · context %d est", compaction.EstimateTokens(bytes))
	if limit > 0 {
		text += fmt.Sprintf(" · budget %d", limit)
	}
	text += " · model " + provider + "/" + model + providers.ReasoningLabel(ctx, provider, model)
	e.emit(ctx, rc, domain.EventAgentStep, text)
}
