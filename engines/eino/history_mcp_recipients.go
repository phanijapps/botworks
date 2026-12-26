package eino

import (
	"encoding/json"
	"fmt"
	"slices"
	"zbot/zh/domain"

	"zbot/shard/engine/store"
)

// captureChildMCP retains every historical source and conservatively tracks
// children from the same or a later attempt as possible recipients.
func (p *historyPolicy) captureChildMCP(rootRefs []store.MCPHistoryReference, childRefs []store.ChildMCPHistoryReference, coverage store.ChildMCPCoverage, start int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.childMCPRefs = p.childMCPRefs[:0]
	p.mcpRecipients = p.mcpRecipients[:0]
	var sources []store.MCPHistoryReference
	for _, ref := range rootRefs {
		if ref.Seq < start {
			sources = append(sources, ref)
		}
	}
	for _, item := range childRefs {
		ref := item.Reference
		if ref.Seq >= start {
			continue
		}
		sources = append(sources, ref)
		p.childMCPRefs = append(p.childMCPRefs, item)
		if p.mcpOrigins == nil {
			p.mcpOrigins = make(map[domain.MCPOrigin]struct{})
		}
		p.mcpOrigins[domain.MCPOrigin{Server: ref.Server, Tool: ref.Tool, ExternalName: ref.ExternalName, Generation: ref.Generation}] = struct{}{}
		if p.names == nil {
			p.names = make(map[string]struct{})
		}
		p.names[ref.ExternalName] = struct{}{}
	}
	for _, ref := range p.currentChildMCP {
		p.childMCPRefs = append(p.childMCPRefs, ref)
	}
	p.verifyMCPCoverage = len(sources) != 0
	for _, recipient := range coverage.Recipients {
		if recipient.AttemptStart >= start {
			continue
		}
		names := make(map[string]struct{})
		for _, source := range sources {
			if source.AttemptID == recipient.AttemptID || source.Seq < recipient.AttemptStart {
				names[source.ExternalName] = struct{}{}
			}
		}
		if len(names) == 0 {
			continue
		}
		if len(p.mcpRecipients) >= 128 {
			return fmt.Errorf("MCP recipient history exceeds safety limits")
		}
		p.mcpRecipients = append(p.mcpRecipients, recipient)
		for _, origin := range recipient.Origins {
			actor := historyActor{name: origin.Agent, executionID: origin.ExecutionID, parentID: origin.ParentID, depth: origin.Depth}
			if !slices.Contains(p.originActors, actor) {
				p.originActors = append(p.originActors, actor)
			}
			p.addOriginNames(actor, names)
		}
	}
	for _, recipient := range p.currentMCPRecipients {
		p.mcpRecipients = append(p.mcpRecipients, recipient)
	}
	if len(p.mcpRecipients) > 128 || len(p.mcpRefs)+len(p.childMCPRefs) > 128 || len(p.originActors) > 128 {
		return fmt.Errorf("MCP dependency history exceeds safety limits")
	}
	return nil
}

// stageMCPRecipientLocked prepares a recipient without changing policy.
// The caller commits it only after every admission check has succeeded.
func (p *historyPolicy) stageMCPRecipientLocked(actors []historyActor) (*store.ChildMCPRecipient, map[string]struct{}, error) {
	if len(actors) == 0 || (len(p.mcpOrigins) == 0 && len(p.nativeRoots) == 0 && len(p.nativeChildren) == 0 && !p.hasWardReadSourcesLocked() && len(p.controlRoots) == 0 && len(p.controlChildren) == 0) {
		return nil, nil, nil
	}
	if p.attemptID == "" || p.attemptStart <= 0 || len(actors) > 15 {
		return nil, nil, fmt.Errorf("MCP recipient identity is unavailable")
	}
	origins := make([]store.FeedOriginActor, 0, len(actors))
	extra := 0
	for i := len(actors) - 1; i >= 0; i-- {
		a := actors[i]
		origins = append(origins, store.FeedOriginActor{ExecutionID: a.executionID, ParentID: a.parentID, Agent: a.name, Depth: a.depth})
		if !slices.Contains(p.originActors, a) {
			extra++
		}
	}
	if len(p.originActors)+extra > 128 {
		return nil, nil, fmt.Errorf("MCP recipient history exceeds safety limits")
	}
	recipient := store.ChildMCPRecipient{Origins: origins, AttemptID: p.attemptID, AttemptStart: p.attemptStart}
	leaf := actors[len(actors)-1].executionID
	if old, exists := p.currentMCPRecipients[leaf]; exists {
		if old.AttemptID != recipient.AttemptID || old.AttemptStart != recipient.AttemptStart || !slices.Equal(old.Origins, recipient.Origins) {
			return nil, nil, fmt.Errorf("MCP recipient chain changed")
		}
	} else if len(p.mcpRecipients) >= 128 {
		return nil, nil, fmt.Errorf("MCP recipient history exceeds safety limits")
	}
	names := make(map[string]struct{}, len(p.mcpOrigins))
	for origin := range p.mcpOrigins {
		names[origin.ExternalName] = struct{}{}
	}
	if len(p.nativeRoots)+len(p.nativeChildren) != 0 {
		names["karta_fetch_url"] = struct{}{}
	}
	if p.hasWardReadSourcesLocked() {
		names["read"] = struct{}{}
	}
	for _, ref := range p.controlRoots {
		if name := builtinControlTool(ref.Class); name != "" {
			names[name] = struct{}{}
		}
	}
	for _, item := range p.controlChildren {
		if name := builtinControlTool(item.Reference.Class); name != "" {
			names[name] = struct{}{}
		}
	}
	return &recipient, names, nil
}

// commitMCPRecipientLocked runs immediately before the immutable model bind.
func (p *historyPolicy) commitMCPRecipientLocked(recipient *store.ChildMCPRecipient, actors []historyActor, names map[string]struct{}) {
	if recipient == nil {
		return
	}
	if p.currentMCPRecipients == nil {
		p.currentMCPRecipients = make(map[string]store.ChildMCPRecipient)
	}
	leaf := actors[len(actors)-1].executionID
	if _, exists := p.currentMCPRecipients[leaf]; !exists {
		p.currentMCPRecipients[leaf] = *recipient
		p.mcpRecipients = append(p.mcpRecipients, *recipient)
	}
	for _, actor := range actors {
		if !slices.Contains(p.originActors, actor) {
			p.originActors = append(p.originActors, actor)
		}
		p.addOriginNames(actor, names)
	}
}

// historicalFeedUsed includes both saved results and tool intents so a denied
// or incomplete private feed cannot silently bypass the mixed-source guard.
func historicalFeedUsed(rows []store.Message, snapshot store.ExactRootHistory, start int64) (bool, error) {
	if snapshot.FirstChildFeedSeq > 0 && snapshot.FirstChildFeedSeq < start {
		return true, nil
	}
	for _, item := range snapshot.ChildFeeds {
		if item.Seq < start {
			return true, nil
		}
	}
	for _, row := range rows {
		if row.Seq >= start {
			continue
		}
		if row.Role == "tool" && row.ToolName == readFeedToolName {
			return true, nil
		}
		if row.Role != "assistant" || row.ToolCalls == "" {
			continue
		}
		var calls []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		}
		if err := json.Unmarshal([]byte(row.ToolCalls), &calls); err != nil {
			return false, fmt.Errorf("saved tool exchange is malformed")
		}
		for _, call := range calls {
			if call.Function.Name == readFeedToolName {
				return true, nil
			}
		}
	}
	return false, nil
}

// captureMCP restores only host-recorded root sources from previous attempts.
func (p *historyPolicy) captureMCP(rows []store.Message, refs []store.MCPHistoryReference, start int64, attemptID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.attemptID = attemptID
	p.attemptStart = start
	p.mcpRefs = p.mcpRefs[:0]
	for _, ref := range refs {
		if ref.Seq >= start {
			continue
		}
		p.mcpRefs = append(p.mcpRefs, ref)
		if p.mcpOrigins == nil {
			p.mcpOrigins = make(map[domain.MCPOrigin]struct{})
		}
		p.mcpOrigins[domain.MCPOrigin{Server: ref.Server, Tool: ref.Tool, ExternalName: ref.ExternalName, Generation: ref.Generation}] = struct{}{}
		if ref.SourceNamed {
			actor := historyActor{name: ref.Agent, executionID: ref.ExecutionID, depth: 0}
			if !slices.Contains(p.originActors, actor) {
				p.originActors = append(p.originActors, actor)
			}
			p.addOriginNames(actor, actorToolNames(rows, ref.Seq, ref.ExternalName))
		}
	}
	for _, ref := range p.currentMCP {
		p.mcpRefs = append(p.mcpRefs, ref)
	}
}

func (p *historyPolicy) addCurrentMCP(ref store.MCPHistoryReference) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.currentMCP == nil {
		p.currentMCP = make(map[string]store.MCPHistoryReference)
	}
	if _, exists := p.currentMCP[ref.MessageID]; !exists {
		p.currentMCP[ref.MessageID] = ref
		p.mcpRefs = append(p.mcpRefs, ref)
	}
}

func (p *historyPolicy) addCurrentChildMCP(ref store.ChildMCPHistoryReference) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.currentChildMCP == nil {
		p.currentChildMCP = make(map[string]store.ChildMCPHistoryReference)
	}
	if _, exists := p.currentChildMCP[ref.Reference.MessageID]; !exists {
		p.currentChildMCP[ref.Reference.MessageID] = ref
		p.childMCPRefs = append(p.childMCPRefs, ref)
	}
}

// recordMCPOrigin stores host-only identities before a source reaches a model.
func (p *historyPolicy) recordMCPOrigin(origin domain.MCPOrigin) error {
	if p == nil {
		return fmt.Errorf("MCP source identity cannot be tracked")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mcpOrigins == nil {
		p.mcpOrigins = make(map[domain.MCPOrigin]struct{})
	}
	if _, exists := p.mcpOrigins[origin]; !exists && len(p.mcpOrigins) >= 128 {
		return fmt.Errorf("MCP source dependency limit exceeded")
	}
	p.mcpOrigins[origin] = struct{}{}
	return nil
}
