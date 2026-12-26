// Package compaction bridges Eino message slices onto Karta's framework-free
// `shards/engine/compaction` context policies (clearing + input guard).
package compaction

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"

	shardcomp "zbot/engine/einohand/lib/compaction"
	"zbot/zh/domain"
)

// ClearedPrefix starts every cleared tool-result stub.
const ClearedPrefix = shardcomp.ClearedPrefix

// ResolvePolicy delegates compaction mode selection to shards/engine/compaction.
func ResolvePolicy(mode string, fallback shardcomp.ContextPolicy) shardcomp.ContextPolicy {
	return shardcomp.ResolveMode(mode, fallback)
}

// RequestBytes measures the serialized request + bound tool definitions.
func RequestBytes(msgs []*schema.Message, tools []*schema.ToolInfo) int {
	n := 0
	for _, m := range msgs {
		b, _ := json.Marshal(m)
		n += len(b)
	}
	for _, t := range tools {
		b, _ := json.Marshal(t)
		n += len(b)
	}
	return n
}

// Check runs policy.Check over the measured request.
func Check(policy shardcomp.ContextPolicy, modelID string, limit int, msgs []*schema.Message, tools []*schema.ToolInfo) error {
	if policy == nil {
		policy = shardcomp.One{}
	}
	return policy.Check(shardcomp.Request{Model: modelID, Limit: limit, Bytes: RequestBytes(msgs, tools)})
}

// Clear applies a Cleaner policy to msgs in place (request-only; stored rows
// remain intact) and returns compaction stats + summary text when anything was
// cleared.
func Clear(policy shardcomp.ContextPolicy, limit int, msgs []*schema.Message, tools []*schema.ToolInfo) (*domain.CompactionStats, string) {
	if limit <= 0 || len(msgs) == 0 || policy == nil {
		return nil, ""
	}
	c, ok := policy.(shardcomp.Cleaner)
	if !ok {
		return nil, ""
	}
	desc := make([]shardcomp.Message, 0, len(msgs)+1)
	for _, m := range msgs {
		desc = append(desc, Described(m))
	}
	if len(tools) > 0 {
		desc = append(desc, shardcomp.Message{Role: shardcomp.RoleDef, Bytes: RequestBytes(nil, tools)})
	}
	plan := c.Plan(limit, desc)
	if len(plan.Clear) == 0 {
		return nil, ""
	}
	for _, i := range plan.Clear {
		msgs[i].Content = shardcomp.Stub(len(msgs[i].Content))
	}
	stats := &domain.CompactionStats{
		Strategy:       "clear",
		TokensBefore:   plan.Before,
		TokensAfter:    plan.After,
		MessagesBefore: len(msgs),
		MessagesAfter:  len(msgs),
	}
	text := fmt.Sprintf("context: cleared %d tool results (about %d → %d tokens of the model's %d) — the oldest first; the stored rows keep their text",
		len(plan.Clear), plan.Before, plan.After, limit)
	return stats, text
}

// Described measures one Eino message and its cleared-stub size.
func Described(m *schema.Message) shardcomp.Message {
	b, _ := json.Marshal(m)
	d := shardcomp.Message{Role: string(m.Role), Bytes: len(b), Cleared: strings.HasPrefix(m.Content, ClearedPrefix)}
	if m.Role == schema.Tool && !d.Cleared {
		cp := *m
		cp.Content = shardcomp.Stub(len(m.Content))
		if sb, err := json.Marshal(&cp); err == nil {
			d.StubBytes = len(sb)
		}
	}
	return d
}
