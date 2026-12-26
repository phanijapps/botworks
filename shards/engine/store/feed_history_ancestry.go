package store

import (
	"context"
	"zbot/zh/domain"
)

// feedAdmissionOrigin verifies the host-recorded source chain all the way to
// the exact root. The returned child actors are rechecked against the feed.
func feedAdmissionOrigin(ctx context.Context, conn queryer, root domain.Actor, executionID string, allowed map[string]FeedOriginActor) (domain.Actor, []domain.Actor, error) {
	if executionID == root.ExecutionID {
		return root, nil, nil
	}
	var chain []domain.Actor
	seen := make(map[string]bool)
	current := executionID
	for current != root.ExecutionID {
		if current == "" || seen[current] || len(chain) >= 15 {
			return domain.Actor{}, nil, domain.ErrStateForbidden
		}
		seen[current] = true
		expected, ok := allowed[current]
		if !ok || expected.ExecutionID != current || expected.Agent == "" || expected.ParentID == "" {
			return domain.Actor{}, nil, domain.ErrStateForbidden
		}
		var agent, delegation, parent string
		if err := conn.QueryRowContext(ctx, `SELECT agent,delegation,COALESCE(parent_id,'') FROM executions WHERE id=? AND session_id=?`, current, root.SessionID).Scan(&agent, &delegation, &parent); err != nil || agent != expected.Agent || delegation != agent || parent != expected.ParentID {
			return domain.Actor{}, nil, domain.ErrStateForbidden
		}
		chain = append(chain, domain.Actor{SessionID: root.SessionID, ExecutionID: current, Agent: agent})
		current = parent
	}
	for i, actor := range chain {
		if allowed[actor.ExecutionID].Depth != len(chain)-i {
			return domain.Actor{}, nil, domain.ErrStateForbidden
		}
	}
	return chain[0], chain, nil
}
