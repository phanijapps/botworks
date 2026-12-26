package eino

import (
	"fmt"
	"slices"
	"time"
	"zbot/zh/domain"

	"zbot/shard/engine/store"
)

func (p *historyPolicy) setWardHost(host domain.WardHost) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.wardHost = host
	p.mu.Unlock()
}

func (p *historyPolicy) nativeNotice() string {
	if p == nil {
		return ""
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.nativeHistoryNotice
}

// recordNativeSource serializes the durable save with request admission. The
// result cannot reach a model before its dependency is registered.
func (p *historyPolicy) recordNativeSource(save func() (store.NativeFetchHistoryReference, error), rootID string, actors []historyActor) error {
	if p == nil {
		return fmt.Errorf("native source history is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.controlRoots)+len(p.controlChildren)+len(p.nativeRoots)+len(p.nativeChildren)+len(p.mcpRefs)+len(p.childMCPRefs) >= 128 {
		return fmt.Errorf("source dependency limit exceeded")
	}
	ref, err := save()
	if err != nil {
		return err
	}
	if len(actors) == 0 {
		if p.nativeRoots == nil {
			p.nativeRoots = make(map[string]store.NativeFetchHistoryReference)
		}
		p.nativeRoots[ref.MessageID] = ref
	} else {
		origins := make([]store.FeedOriginActor, 0, len(actors))
		for i := len(actors) - 1; i >= 0; i-- {
			actor := actors[i]
			origins = append(origins, store.FeedOriginActor{ExecutionID: actor.executionID, ParentID: actor.parentID, Agent: actor.name, Depth: actor.depth})
		}
		if p.nativeChildren == nil {
			p.nativeChildren = make(map[string]store.ChildNativeFetchHistoryReference)
		}
		p.nativeChildren[ref.MessageID] = store.ChildNativeFetchHistoryReference{Reference: ref, RootExecutionID: rootID, Origins: origins}
	}
	if p.currentTools == nil {
		p.currentTools = make(map[string]struct{})
	}
	if p.names == nil {
		p.names = make(map[string]struct{})
	}
	p.currentTools["karta_fetch_url"] = struct{}{}
	p.names["karta_fetch_url"] = struct{}{}
	for _, actor := range actors {
		if !slices.Contains(p.originActors, actor) {
			p.originActors = append(p.originActors, actor)
		}
		p.addOriginNames(actor, p.names)
	}
	return nil
}

const nativeHistoryAnswerLabel = "Earlier research context is unverified and may be outdated."

func labelNativeHistoryAnswer(in runInput, answer string) string {
	if in.isChild || in.historyPolicy.nativeNotice() == "" {
		return answer
	}
	return nativeHistoryAnswerLabel + "\n\n" + answer
}

// captureNative retains historical sources and every child that could have
// received them in the same or a later attempt. It never replays a fetch.
func (p *historyPolicy) captureNative(rows []store.Message, snapshot store.ExactRootHistory, start int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	type source struct {
		seq     int64
		attempt string
	}
	var sources []source
	var earliest, latest time.Time
	rememberTime := func(raw string) error {
		fetched, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil || fetched.IsZero() {
			return fmt.Errorf("historical native source has invalid provenance")
		}
		if earliest.IsZero() || fetched.Before(earliest) {
			earliest = fetched
		}
		if latest.IsZero() || fetched.After(latest) {
			latest = fetched
		}
		return nil
	}
	addOrigin := func(actor historyActor, seq int64) {
		if !slices.Contains(p.originActors, actor) {
			p.originActors = append(p.originActors, actor)
		}
		p.addOriginNames(actor, actorToolNames(rows, seq, "karta_fetch_url"))
	}
	// Reuse eligibility (response directives) gates review and retry, where
	// source text is re-served as fresh evidence. A continuation shows the
	// session its own recorded history, labelled historical and unverified,
	// and never fetches again; it is not an HTTP-cache reuse.
	for _, ref := range snapshot.NativeSources {
		if ref.Seq >= start {
			continue
		}
		if err := rememberTime(ref.FetchedAt); err != nil {
			return err
		}
		if p.nativeRoots == nil {
			p.nativeRoots = make(map[string]store.NativeFetchHistoryReference)
		}
		p.nativeRoots[ref.MessageID] = ref
		sources = append(sources, source{ref.Seq, ref.AttemptID})
		if ref.SourceNamed {
			addOrigin(historyActor{name: ref.Agent, executionID: ref.ExecutionID}, ref.Seq)
		}
	}
	for _, item := range snapshot.ChildNativeSources {
		ref := item.Reference
		if ref.Seq >= start {
			continue
		}
		if err := rememberTime(ref.FetchedAt); err != nil {
			return err
		}
		if p.nativeChildren == nil {
			p.nativeChildren = make(map[string]store.ChildNativeFetchHistoryReference)
		}
		p.nativeChildren[ref.MessageID] = item
		sources = append(sources, source{ref.Seq, ref.AttemptID})
		for _, origin := range item.Origins {
			addOrigin(historyActor{name: origin.Agent, executionID: origin.ExecutionID, parentID: origin.ParentID, depth: origin.Depth}, ref.Seq)
		}
	}
	if len(sources) == 0 {
		return nil
	}
	p.nativeHistoryNotice = fmt.Sprintf("Historical research notice: earlier source snapshots were fetched between %s and %s. Earlier source text, assistant conclusions, and delegated handoffs that may depend on them are historical and unverified; they may be outdated. Preserve the original text and the user's instructions. Do not present historical claims as current facts or use them as fresh evidence without new verification; clearly label any unresolved claims unverified.", earliest.UTC().Format(time.RFC3339), latest.UTC().Format(time.RFC3339))
	if p.names == nil {
		p.names = make(map[string]struct{})
	}
	p.names["karta_fetch_url"] = struct{}{}
	for _, recipient := range snapshot.ChildNativeCoverage.Recipients {
		if recipient.AttemptStart >= start {
			continue
		}
		relevant := false
		for _, source := range sources {
			if source.attempt == recipient.AttemptID || source.seq < recipient.AttemptStart {
				relevant = true
				break
			}
		}
		if !relevant {
			continue
		}
		if len(recipient.Origins) == 0 {
			return fmt.Errorf("native recipient history is invalid")
		}
		leaf := recipient.Origins[0].ExecutionID
		if !slices.ContainsFunc(p.mcpRecipients, func(r store.ChildMCPRecipient) bool {
			return len(r.Origins) != 0 && r.Origins[0].ExecutionID == leaf && r.AttemptID == recipient.AttemptID
		}) {
			p.mcpRecipients = append(p.mcpRecipients, recipient)
		}
		for _, origin := range recipient.Origins {
			actor := historyActor{name: origin.Agent, executionID: origin.ExecutionID, parentID: origin.ParentID, depth: origin.Depth}
			if !slices.Contains(p.originActors, actor) {
				p.originActors = append(p.originActors, actor)
			}
			p.addOriginNames(actor, map[string]struct{}{"karta_fetch_url": {}})
		}
	}
	if len(p.controlRoots)+len(p.controlChildren)+len(p.nativeRoots)+len(p.nativeChildren)+len(p.mcpRefs)+len(p.childMCPRefs) > 128 || len(p.mcpRecipients) > 128 || len(p.originActors) > 128 {
		return fmt.Errorf("source dependency history exceeds safety limits")
	}
	return nil
}
