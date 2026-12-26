package eino

import (
	"context"
	"time"
	"zbot/shard/engine/retrieval"

	"zbot/zh/domain"
)

func (a *Adapter) newSessionRetrieval(ctx context.Context, sessionID string, budget domain.GoalExecutionBudget) *retrieval.Retrieval {
	if budget.RetrievalTimeoutMS <= 0 || budget.RetrievalAttemptsPerHost <= 0 {
		return nil
	}
	a.mu.Lock()
	if a.sourceIndexes == nil {
		a.sourceIndexes = make(map[string]*retrieval.SourceIndex)
	}
	index := a.sourceIndexes[sessionID]
	if index == nil {
		if len(a.sourceIndexes) >= 128 {
			for id, old := range a.sourceIndexes {
				old.Close()
				delete(a.sourceIndexes, id)
				break
			}
		}
		index = retrieval.NewSourceIndex()
		a.sourceIndexes[sessionID] = index
	}
	a.mu.Unlock()
	reader := retrieval.NewRetrieval(time.Duration(budget.RetrievalTimeoutMS)*time.Millisecond, budget.RetrievalAttemptsPerHost)
	reader.SetSourceIndex(index)
	reader.SetGoalContext(ctx)
	return reader
}

// DropSourceIndex revokes all cached sources for a cleared or deleted session.
func (a *Adapter) DropSourceIndex(sessionID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if index := a.sourceIndexes[sessionID]; index != nil {
		index.Close()
		delete(a.sourceIndexes, sessionID)
	}
}
