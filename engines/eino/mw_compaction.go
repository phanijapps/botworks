// Message converters shared by the ADK middlewares and the reclaim pass
// (mw_reclaim.go): model-facing schema messages to the domain messages the
// kernel policy (shards/engine/compaction behind domain.Compactor) reads. The
// pass itself lives in mw_reclaim.go.

package eino

import (
	"github.com/cloudwego/eino/schema"
	"sync"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// SetCompactorFactory wires the in-run compaction policy.
func (a *Adapter) SetCompactorFactory(f func(providerName, modelID string) domain.Compactor) {
	a.compactorFor = f
}

// toDomainMessages converts the model-facing messages for the policy:
// roles map through; an assistant message's tool calls are rendered into
// its content so the transcript the summarizer reads names them; every
// message carries its token estimate (the policy's own unit).
// toDomainMessages converts model-facing messages for the policy, carrying
// each message's stable store ID (so a summary can cite it for
// get_message_by_id) and its provenance (so a peer's post body that arrived
// through a feed read is excluded from the summarizer's input). IDs come
// from the run's id map: tool results by call ID, intents by their first
// call, user/assistant rows by pointer identity when the bridge recorded one.
func toDomainMessages(msgs []*schema.Message, ids *messageIDs) []domain.Message {
	out := make([]domain.Message, 0, len(msgs))
	for _, m := range msgs {
		dm := domain.Message{Content: m.Content, Tokens: estimateTokens([]*schema.Message{m}), ID: ids.resolve(m), Provenance: provenanceOf(m)}
		switch m.Role {
		case schema.System:
			dm.Role = domain.RoleSystem
		case schema.User:
			dm.Role = domain.RoleUser
		case schema.Tool:
			dm.Role = domain.RoleTool
			if m.ToolName != "" {
				dm.Content = m.ToolName + ": " + m.Content
			}
		default:
			dm.Role = domain.RoleAssistant
			for _, tc := range m.ToolCalls {
				dm.Content += "\n[tool call " + tc.Function.Name + " " + tc.Function.Arguments + "]"
			}
		}
		out = append(out, dm)
	}
	return out
}

// estimateTokens is the characters / 4 heuristic the middlewares share.
func estimateTokens(msgs []*schema.Message) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Content) + len(m.ReasoningContent)
		for _, tc := range m.ToolCalls {
			n += len(tc.Function.Arguments)
		}
	}
	return n / 4
}

// messageIDs maps model-facing messages to the store row IDs the reader
// resolves. Tool results are keyed by their call ID (the row emitToolCall
// wrote); intent rows by their first call; a peer post body (from read_feed)
// is marked by provenance rather than given a readable ID of its own.
type messageIDs struct {
	mu           sync.RWMutex
	byCallID     map[string]string          // tool call ID → row ID (result row, or intent row)
	byReplay     map[*schema.Message]string // exact restored occurrence → saved row ID
	oldReplay    map[*schema.Message]bool
	batchIntent  *schema.Message
	batchResults map[string]string
}

func newMessageIDs() *messageIDs { return &messageIDs{byCallID: map[string]string{}} }

func (mi *messageIDs) recordResult(callID, rowID string) {
	if mi == nil || callID == "" || rowID == "" {
		return
	}
	mi.mu.Lock()
	defer mi.mu.Unlock()
	mi.byCallID["result:"+callID] = rowID
	if mi.batchIntent != nil {
		if previous := mi.batchResults[callID]; previous == "" {
			mi.batchResults[callID] = rowID
		} else if previous != rowID {
			mi.batchResults[callID] = "\x00"
		}
	}
}

func (mi *messageIDs) recordIntent(callID, rowID string) {
	if mi == nil || callID == "" || rowID == "" {
		return
	}
	mi.mu.Lock()
	defer mi.mu.Unlock()
	mi.byCallID["intent:"+callID] = rowID
}

func (mi *messageIDs) resolve(m *schema.Message) string {
	if mi == nil {
		return ""
	}
	mi.mu.RLock()
	defer mi.mu.RUnlock()
	if id := mi.byReplay[m]; id != "" {
		return id
	}
	switch {
	case m.Role == schema.Tool && m.ToolCallID != "":
		return mi.byCallID["result:"+m.ToolCallID]
	case m.Role == schema.Assistant && len(m.ToolCalls) > 0:
		return mi.byCallID["intent:"+m.ToolCalls[0].ID]
	}
	return ""
}

// bindReplay associates each reconstructed message with its own row rather
// than a call ID which another saved exchange may legitimately reuse.
func (mi *messageIDs) bindReplay(rows []store.Message, msgs []*schema.Message, attemptStart *int64) {
	if mi == nil {
		return
	}
	bound := make(map[*schema.Message]string)
	old := make(map[*schema.Message]bool)
	index := 0
	for _, row := range rows {
		if row.Role != "user" && row.Role != "assistant" && row.Role != "tool" {
			continue
		}
		if index >= len(msgs) || msgs[index] == nil || string(msgs[index].Role) != row.Role {
			return
		}
		bound[msgs[index]] = row.ID
		old[msgs[index]] = attemptStart != nil && row.Seq < *attemptStart
		index++
	}
	if index != len(msgs) {
		return
	}
	mi.mu.Lock()
	mi.byReplay = bound
	mi.oldReplay = old
	mi.mu.Unlock()
}

func (mi *messageIDs) isReplay(m *schema.Message) bool {
	if mi == nil {
		return false
	}
	mi.mu.RLock()
	defer mi.mu.RUnlock()
	return mi.oldReplay[m]
}

func (mi *messageIDs) replayRowID(m *schema.Message) string {
	if mi == nil {
		return ""
	}
	mi.mu.RLock()
	defer mi.mu.RUnlock()
	return mi.byReplay[m]
}

func (mi *messageIDs) hasOldReplay() bool {
	if mi == nil {
		return false
	}
	mi.mu.RLock()
	defer mi.mu.RUnlock()
	for _, old := range mi.oldReplay {
		if old {
			return true
		}
	}
	return false
}

// provenanceOf marks a tool message that is a read_feed page as a peer-post
// carrier: its body is another agent's post, citable but never summarized
// as this agent's own material.
func provenanceOf(m *schema.Message) domain.Provenance {
	if m.Role == schema.Tool && m.ToolName == readFeedToolName {
		return domain.ProvenancePeerPost
	}
	return domain.ProvenanceOwn
}
