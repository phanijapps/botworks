package eino

import "github.com/cloudwego/eino/schema"

// beginBatch records the exact model-produced intent before tools execute.
func (mi *messageIDs) beginBatch(intent *schema.Message) {
	if mi == nil || intent == nil {
		return
	}
	mi.mu.Lock()
	defer mi.mu.Unlock()
	mi.batchIntent = intent
	mi.batchResults = make(map[string]string)
}

// bindCompletedBatch binds results only next to that same intent object and
// only when the complete exchange matches the host-recorded results. A cloned
// or removed intent is not proof of a new occurrence.
func (mi *messageIDs) bindCompletedBatch(msgs []*schema.Message) {
	if mi == nil {
		return
	}
	mi.mu.Lock()
	defer mi.mu.Unlock()
	intent := mi.batchIntent
	if intent == nil {
		return
	}
	index := -1
	for i, msg := range msgs {
		if msg == intent {
			if index >= 0 {
				return
			}
			index = i
		}
	}
	if index < 0 {
		return
	}
	end := index + 1
	for end < len(msgs) && msgs[end] != nil && msgs[end].Role == schema.Tool {
		end++
	}
	results := msgs[index+1 : end]
	if !pairedToolExchange(intent.ToolCalls, results) || len(mi.batchResults) != len(results) {
		return
	}
	for _, msg := range results {
		row := mi.batchResults[msg.ToolCallID]
		if row == "" || row == "\x00" || (mi.byReplay[msg] != "" && mi.byReplay[msg] != row) {
			return
		}
	}
	if mi.byReplay == nil {
		mi.byReplay = make(map[*schema.Message]string)
	}
	for _, msg := range results {
		mi.byReplay[msg] = mi.batchResults[msg.ToolCallID]
	}
	mi.batchIntent = nil
	mi.batchResults = nil
}
