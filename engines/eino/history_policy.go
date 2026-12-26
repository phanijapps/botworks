package eino

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// historyPolicy remembers only tool names, never result contents. All prior
// model-visible output is conservatively treated as depending on these tools.
type historyPolicy struct {
	mu                   sync.RWMutex
	names                map[string]struct{}
	agent                string
	root                 domain.Actor
	feeds                []store.FeedHistoryReference
	delegations          map[string]store.ExactDelegationReference
	fullHandoffs         map[string]store.HandoffManifestReference
	handoffProofs        map[string]store.HandoffManifestReference
	hookFreeHandoffs     map[string]bool
	currentFeeds         map[string]store.FeedHistoryReference
	currentTools         map[string]struct{}
	unprovenChildren     map[string]struct{}
	mcpOrigins           map[domain.MCPOrigin]struct{}
	mcpRefs              []store.MCPHistoryReference
	currentMCP           map[string]store.MCPHistoryReference
	childMCPRefs         []store.ChildMCPHistoryReference
	currentChildMCP      map[string]store.ChildMCPHistoryReference
	controlRefusals      map[string]store.ControlRefusalReference
	controlRoots         map[string]store.ControlHistoryReference
	controlChildren      map[string]store.ChildControlHistoryReference
	verifyChildControls  bool
	nativeRoots          map[string]store.NativeFetchHistoryReference
	nativeChildren       map[string]store.ChildNativeFetchHistoryReference
	wardReads            map[string]store.WardReadHistoryReference
	verifyWardReads      bool
	attemptID            string
	attemptStart         int64
	mcpRecipients        []store.ChildMCPRecipient
	currentMCPRecipients map[string]store.ChildMCPRecipient
	verifyMCPCoverage    bool
	originActors         []historyActor
	wardFailureOrigins   []historyActor
	originNames          map[historyActor]map[string]struct{}
	restoredDelegations  map[string]struct{} // recovered from recorded history (restoreDelegation), not tracked live
	feedInspected        bool
	nativeHistoryNotice  string
	wardHost             domain.WardHost
}

type historyActor struct {
	name, executionID, parentID string
	depth                       int
}

// bindHistoryGenerator admits a nested provider call, such as a fallback,
// independently of the outer model call that may have failed earlier.
func (a *Adapter) bindHistoryGenerator(ctx context.Context, in runInput, candidate chatGenerator, messages []*schema.Message, opts []model.Option) (func(context.Context) (*schema.Message, error), error) {
	var invoke func(context.Context) (*schema.Message, error)
	err := a.admitHistoryHooks(ctx, in.historyPolicy, in.historyActors, func() {
		boundModel, boundMessages, boundOpts := candidate, messages, opts
		invoke = func(ctx context.Context) (*schema.Message, error) {
			return boundModel.Generate(ctx, boundMessages, boundOpts...)
		}
	})
	return invoke, err
}

func (p *historyPolicy) capture(rows []store.Message, childFeeds []store.ChildFeedOccurrence, start int64, agent, sessionID, executionID string) {
	// A delegation row in the session history is the delegating parent's
	// act, never this policy's own tool use -- root or child (actorToolNames).
	names := actorToolNames(rows, start)
	var feeds []store.FeedHistoryReference
	for _, row := range rows {
		if row.Seq < start && row.Role == "tool" {
			if row.ToolName == readFeedToolName && row.FeedHistoryRowID != 0 {
				feeds = append(feeds, store.FeedHistoryReference{MessageID: row.ID, SessionID: row.SessionID, ExecutionID: row.ExecutionID, RowID: row.FeedHistoryRowID, Bytes: row.FeedHistoryBytes, Digest: row.FeedHistoryDigest})
			}
		}
	}
	var restoredOrigins []historyActor
	restoredNames := make(map[historyActor]map[string]struct{})
	for _, item := range childFeeds {
		if item.Seq >= start {
			continue
		}
		names[readFeedToolName] = struct{}{}
		feeds = append(feeds, item.Reference)
		for _, origin := range item.Origins {
			actor := historyActor{name: origin.Agent, executionID: origin.ExecutionID, parentID: origin.ParentID, depth: origin.Depth}
			if !slices.Contains(restoredOrigins, actor) {
				restoredOrigins = append(restoredOrigins, actor)
			}
			if restoredNames[actor] == nil {
				restoredNames[actor] = make(map[string]struct{})
			}
			for name := range actorToolNames(rows, item.Seq, readFeedToolName) {
				restoredNames[actor][name] = struct{}{}
			}
		}
	}
	p.mu.Lock()
	for _, ref := range p.currentFeeds {
		feeds = append(feeds, ref)
	}
	for name := range p.currentTools {
		names[name] = struct{}{}
	}
	if len(p.currentFeeds) != 0 {
		names[readFeedToolName] = struct{}{}
	}
	p.names = names
	p.agent = agent
	p.root = domain.Actor{SessionID: sessionID, ExecutionID: executionID, Agent: agent, Orchestrator: true}
	p.feeds = feeds
	for _, actor := range restoredOrigins {
		if !slices.Contains(p.originActors, actor) {
			p.originActors = append(p.originActors, actor)
		}
		p.addOriginNames(actor, restoredNames[actor])
	}
	p.mu.Unlock()
}

// addCurrentTool retains a live source dependency across context rebuilds.
// The shared policy conservatively covers sibling handoffs as well as root output.
func (p *historyPolicy) addCurrentTool(name string, actors []historyActor) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.currentTools == nil {
		p.currentTools = make(map[string]struct{})
	}
	if p.names == nil {
		p.names = make(map[string]struct{})
	}
	p.currentTools[name] = struct{}{}
	p.names[name] = struct{}{}
	for _, actor := range actors {
		if !slices.Contains(p.originActors, actor) {
			p.originActors = append(p.originActors, actor)
		}
		p.addOriginNames(actor, p.names)
	}
}

func (p *historyPolicy) addCurrentFeed(ref store.FeedHistoryReference, actors []historyActor) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.currentFeeds == nil {
		p.currentFeeds = make(map[string]store.FeedHistoryReference)
	}
	if _, exists := p.currentFeeds[ref.MessageID]; !exists {
		p.currentFeeds[ref.MessageID] = ref
		p.feeds = append(p.feeds, ref)
	}
	if p.names == nil {
		p.names = make(map[string]struct{})
	}
	p.names[readFeedToolName] = struct{}{}
	for _, actor := range actors {
		if !slices.Contains(p.originActors, actor) {
			p.originActors = append(p.originActors, actor)
		}
		p.addOriginNames(actor, p.names)
	}
}

// addOriginNames is called with p.mu held and conservatively unions sources.
// admitHistoryBound binds a prepared operation under current source policy.
func (a *Adapter) admitHistoryBound(ctx context.Context, p *historyPolicy, actors []historyActor, handoffs []store.HandoffManifestReference, requireLease bool, bind func(registry.Snapshot)) error {
	if requireLease && a.historyAdmission == nil {
		return fmt.Errorf("source policy cannot be leased")
	}
	if p == nil {
		if len(handoffs) != 0 || requireLease {
			return fmt.Errorf("delegation source policy is unavailable")
		}
		bind(registry.Snapshot{})
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var mergeErr error
	handoffs, mergeErr = p.mergeFullHandoffsLocked(handoffs)
	if mergeErr != nil {
		return mergeErr
	}
	selected := handoffs
	handoffs, mergeErr = p.mergeHandoffProofsLocked(handoffs)
	if mergeErr != nil {
		return mergeErr
	}
	if len(handoffs) != 0 && a.historyAdmission == nil {
		return fmt.Errorf("delegation source policy cannot be leased")
	}
	for _, ref := range p.controlRoots {
		if !domain.HasStableBuiltin(a.toolProv, ref.Class) {
			return fmt.Errorf("earlier builtin capability is no longer available")
		}
	}
	for _, item := range p.controlChildren {
		if !childControlRefusal(item.Reference.Class) && !domain.HasStableBuiltin(a.toolProv, item.Reference.Class) {
			return fmt.Errorf("earlier builtin capability is no longer available")
		}
	}
	staged, stagedNames, err := p.stageMCPRecipientLocked(actors)
	if err != nil {
		return err
	}
	recipients := p.mcpRecipients
	if staged != nil {
		leaf := actors[len(actors)-1].executionID
		if _, exists := p.currentMCPRecipients[leaf]; !exists {
			recipients = append(append([]store.ChildMCPRecipient(nil), recipients...), *staged)
		}
	}
	if !requireLease && len(handoffs) == 0 && len(p.names) == 0 && len(p.feeds) == 0 && len(p.delegations) == 0 && len(p.mcpOrigins) == 0 && len(p.mcpRefs) == 0 && len(p.childMCPRefs) == 0 && len(p.nativeRoots) == 0 && len(p.nativeChildren) == 0 && len(p.wardReads) == 0 && !p.verifyWardReads && len(p.controlRoots) == 0 && len(p.controlRefusals) == 0 && len(p.controlChildren) == 0 && !p.verifyChildControls {
		bind(registry.Snapshot{})
		return nil
	}
	bound := false
	var bindingSnapshot registry.Snapshot
	bindFinal := func() error {
		bind(bindingSnapshot)
		bound = true
		return nil
	}
	bindChecked := func(final func() error) error {
		if len(handoffs) == 0 && len(p.feeds) == 0 && len(p.delegations) == 0 && len(p.mcpRefs) == 0 && len(p.childMCPRefs) == 0 && len(p.nativeRoots) == 0 && len(p.nativeChildren) == 0 && len(p.wardReads) == 0 && !p.verifyWardReads && len(p.controlRoots) == 0 && len(p.controlRefusals) == 0 && len(p.controlChildren) == 0 && !p.verifyChildControls && len(recipients) == 0 && !p.verifyMCPCoverage {
			return final()
		}
		if a.st == nil {
			return fmt.Errorf("earlier feed history cannot be reauthorized")
		}
		readers := []domain.Actor{p.root}
		for _, actor := range actors {
			readers = append(readers, domain.Actor{SessionID: p.root.SessionID, ExecutionID: actor.executionID, Agent: actor.name})
		}
		origins := make([]store.FeedOriginActor, 0, len(p.originActors)+len(p.wardFailureOrigins))
		for _, actor := range p.originActors {
			origins = append(origins, store.FeedOriginActor{ExecutionID: actor.executionID, ParentID: actor.parentID, Agent: actor.name, Depth: actor.depth})
		}
		for _, actor := range p.wardFailureOrigins {
			if !slices.Contains(p.originActors, actor) {
				origins = append(origins, store.FeedOriginActor{ExecutionID: actor.executionID, ParentID: actor.parentID, Agent: actor.name, Depth: actor.depth})
			}
		}
		native := store.NativeSourceHistory{VerifyRoot: len(p.nativeRoots)+len(p.nativeChildren) != 0, VerifyChildren: len(p.nativeRoots)+len(p.nativeChildren) != 0, VerifyChildControls: p.verifyChildControls, VerifyWardReads: p.verifyWardReads, VerifyWardReadRecipients: p.hasWardReadSourcesLocked()}
		native.HandoffManifests = handoffs
		native.SelectedHandoffs = selected
		native.RequireHandoffCheckpoints = len(handoffs) != 0
		native.RequireFinalizedHandoffs = len(handoffs) != 0
		if len(handoffs) != 0 {
			native.VerifyRoot, native.VerifyChildren = true, true
			native.VerifyChildControls = true
			native.VerifyWardReads, native.VerifyWardReadRecipients = true, true
		}
		for _, ref := range p.delegations {
			native.Delegations = append(native.Delegations, ref)
		}
		for _, ref := range p.controlRoots {
			native.Controls = append(native.Controls, ref)
		}
		for _, ref := range p.controlRefusals {
			native.ControlRefusals = append(native.ControlRefusals, ref)
		}
		for _, item := range p.controlChildren {
			native.ChildControls = append(native.ChildControls, item)
		}
		for _, ref := range p.nativeRoots {
			native.Roots = append(native.Roots, ref)
		}
		for _, ref := range p.nativeChildren {
			native.Children = append(native.Children, ref)
		}
		for _, ref := range p.wardReads {
			native.WardReads = append(native.WardReads, ref)
		}
		admit := func() error {
			return a.st.WithNativeSourceHistoryAdmission(ctx, p.feeds, p.mcpRefs, p.childMCPRefs, native, recipients, p.verifyMCPCoverage || len(handoffs) != 0, p.attemptID, readers, origins, final)
		}
		var err error
		if len(native.Roots)+len(native.Children) != 0 || p.hasWardReadSourcesLocked() {
			expected, identityErr := nativeWardIdentity(native)
			if identityErr != nil {
				return identityErr
			}
			// Same ward by name; policy changes apply here, prospectively.
			// An unhosted identity (a fetch made outside any ward) needs
			// no host to re-check: admit. A hosted identity with no host
			// bound now is a typed refusal, never a panic — an empty
			// "wards" slot is a valid product state.
			if expected.IsUnhosted() {
				err = admit()
			} else if p.wardHost == nil {
				err = fmt.Errorf("ward source history requires a ward host; none is bound")
			} else {
				err = p.wardHost.WithWardIdentity(expected, admit)
			}
		} else {
			err = admit()
		}
		if err != nil {
			if len(native.Delegations) != 0 {
				return fmt.Errorf("delegation history cannot be reauthorized: %w", err)
			}
			if len(p.feeds) != 0 {
				return fmt.Errorf("earlier feed history cannot be reauthorized: %w", err)
			}
			if len(native.Roots)+len(native.Children)+len(native.WardReads) != 0 {
				return fmt.Errorf("native source history cannot be reauthorized: %w", err)
			}
			if len(native.Controls)+len(native.ControlRefusals)+len(native.ChildControls) != 0 || native.VerifyChildControls {
				return fmt.Errorf("control history cannot be reauthorized: %w", err)
			}
			return fmt.Errorf("earlier MCP source history cannot be reauthorized: %w", err)
		}
		return nil
	}
	if a.snapFn == nil && a.historyAdmission == nil {
		if len(p.mcpOrigins) != 0 {
			return fmt.Errorf("MCP source identity cannot be reauthorized without current registry")
		}
		if (a.hooks != nil && !p.onlyFixedRefusalsLocked(len(handoffs))) || p.agent != "" || len(actors) != 0 || len(p.originActors) != 0 {
			return fmt.Errorf("earlier research cannot be reauthorized because current tool policy is unavailable")
		}
		if err := bindChecked(bindFinal); err != nil {
			return err
		}
		p.commitMCPRecipientLocked(staged, actors, stagedNames)
		return nil
	}
	check := func(snapshot registry.Snapshot) error {
		bindingSnapshot = snapshot
		if len(handoffs) != 0 && delegationPostHookConfigured(snapshot, handoffs) {
			return fmt.Errorf("complete delegation evidence requires hook review; narrow the task or update the hook policy")
		}
		checkAgent := func(actor historyActor, names map[string]struct{}) error {
			agent, ok := snapshot.Agents[actor.name]
			if !ok {
				return fmt.Errorf("earlier research cannot be reauthorized because the current agent is unavailable")
			}
			for name := range names {
				if delegationToolName(name) || name == readDelegationName {
					if agent.MaxDepth <= actor.depth || a.depthCap <= actor.depth {
						return fmt.Errorf("earlier research cannot be reauthorized under the current delegation policy")
					}
				} else if agent.Tools != nil && !slices.Contains(agent.Tools, name) {
					return fmt.Errorf("earlier research cannot be reauthorized under the current agent tool policy")
				}
			}
			return nil
		}
		if p.agent != "" {
			if err := checkAgent(historyActor{name: p.agent}, p.names); err != nil {
				return err
			}
		} else {
			for name := range p.names {
				if (delegationToolName(name) || name == readDelegationName) && a.depthCap <= 0 {
					return fmt.Errorf("earlier research cannot be reauthorized under the current delegation policy")
				}
			}
		}
		// Each actor is checked against the sources IT used; no recorded names means the union.
		for _, actor := range actors {
			names := p.originNames[actor]
			if names == nil {
				names = p.names
			}
			if err := checkAgent(actor, names); err != nil {
				return err
			}
		}
		for _, actor := range p.originActors {
			names := p.originNames[actor]
			if names == nil {
				names = p.names
			}
			if err := checkAgent(actor, names); err != nil {
				return err
			}
		}
		for _, hook := range snapshot.Hooks {
			if hook.Event != domain.HookPreToolUse && hook.Event != domain.HookPostToolUse {
				continue
			}
			for name := range p.names {
				if hook.Matcher == nil || hook.Matcher.MatchString(name) {
					return fmt.Errorf("earlier research cannot be reauthorized under the current tool hook policy; review the saved work and start a new session")
				}
			}
		}
		if len(p.mcpOrigins) != 0 {
			if a.mcpAdmission == nil {
				return fmt.Errorf("MCP source identity cannot be reauthorized")
			}
			origins := make([]domain.MCPOrigin, 0, len(p.mcpOrigins))
			for origin := range p.mcpOrigins {
				origins = append(origins, origin)
			}
			return bindChecked(func() error { return a.mcpAdmission(snapshot, origins, bindFinal) })
		}
		return bindChecked(bindFinal)
	}
	if a.historyAdmission != nil {
		if err := a.historyAdmission(check); err != nil {
			return err
		}
		if !bound {
			return fmt.Errorf("earlier research could not be admitted under the current hook policy")
		}
		p.commitMCPRecipientLocked(staged, actors, stagedNames)
		return nil
	}
	if err := check(a.snapFn()); err != nil {
		return err
	}
	p.commitMCPRecipientLocked(staged, actors, stagedNames)
	return nil
}
