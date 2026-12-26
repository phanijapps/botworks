package eino

import (
	"context"
	"encoding/json"

	"zbot/zh/domain"
)

// addSharedFeedReferences adds only IDs of posts the child already promoted to
// the shared feed. The normal feed reader remains the authorization boundary;
// post bodies and the child's private feed never enter the handoff.
func (a *Adapter) addSharedFeedReferences(ctx context.Context, parent runInput, result *domain.DelegationResult, handoff domain.DelegationHandoff, encoded string) (domain.DelegationHandoff, string) {
	if a.stateFor == nil || result.Completion == nil || result.Completion.ExecutionID == "" || handoff.Outcome == "BLOCKED" {
		return handoff, encoded
	}
	state := a.stateFor(parent.sessionID)
	if state == nil {
		return handoff, encoded
	}
	actor := domain.Actor{SessionID: parent.sessionID, ExecutionID: parent.execID, Agent: parent.agent(), Orchestrator: !parent.isChild}
	page, err := state.ReadFeed(ctx, actor, domain.SharedFeed, "", 100)
	if err != nil {
		return handoff, encoded
	}
	for _, post := range page.Posts {
		if post.Author != result.Completion.ExecutionID || post.RepostOf == "" || post.ID == "" {
			continue
		}
		handoff.SharedFeedRefs = append(handoff.SharedFeedRefs, post.ID)
		data, err := json.Marshal(handoff)
		if err != nil || len(data) > max(a.delegationCap(), 768) || len(handoff.SharedFeedRefs) > 8 {
			handoff.SharedFeedRefs = handoff.SharedFeedRefs[:len(handoff.SharedFeedRefs)-1]
			handoff.OmittedDetail = true
			data, _ = json.Marshal(handoff)
			if len(data) <= max(a.delegationCap(), 768) {
				encoded = string(data)
			} else {
				var prior domain.DelegationHandoff
				_ = json.Unmarshal([]byte(encoded), &prior)
				handoff = prior
			}
			break
		}
		encoded = string(data)
	}
	return handoff, encoded
}
