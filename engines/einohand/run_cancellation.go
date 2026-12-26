package einohand

import (
	"context"
	"errors"
	"fmt"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// Cancel stops a session's live run and is idempotent on idle sessions.
func (e *Engine) Cancel(_ context.Context, sessionID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if run := e.runs[sessionID]; run != nil && !run.finishing {
		run.cancel()
	}
	return nil
}

// CancellableRunID identifies the current attempt while it can accept cancellation.
func (e *Engine) CancellableRunID(sessionID string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	run := e.runs[sessionID]
	if run == nil || run.finishing || run.ctx.Err() != nil {
		return ""
	}
	return run.attemptID
}

// CancelRun cancels only the named attempt, while it still owns the session.
func (e *Engine) CancelRun(sessionID, attemptID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	run := e.runs[sessionID]
	if run == nil || run.finishing || run.attemptID != attemptID || run.ctx.Err() != nil {
		return false
	}
	run.cancel()
	return true
}

// beginFinishing closes cancellation admission before the final reply is saved.
// An accepted cancellation wins if it reached the run before this transition.
func (e *Engine) beginFinishing(run *liveRun) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if run.finishing {
		return nil
	}
	run.finishing = true
	return run.ctx.Err()
}

func (run *liveRun) submissionRunID(ctx context.Context) string {
	if store.HasGoalSubmission(ctx) {
		return run.attemptID
	}
	return ""
}

// admitRoot keeps a finishing attempt's execution row from being reused
// before its final result has been committed.
func (e *Engine) admitRoot(ctx context.Context, r resolvedRequest, run *liveRun) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	keyed := store.HasGoalSubmission(ctx)
	if prior := e.runs[r.sessionID]; prior != nil && (keyed || prior.submissionRunID(prior.ctx) != "" || prior.surfaceEnabled || run.surfaceEnabled) {
		return "", fmt.Errorf("session already has an active run")
	}
	if keyed {
		execID, err := e.deps.Store.AdmitGoalRoot(ctx, r.sessionID, run.attemptID, r.alayaDisabled)
		if err != nil {
			return "", err
		}
		run.execID = execID
		e.runs[r.sessionID] = run
		return execID, nil
	}
	if err := e.deps.Store.InterruptEarlierGoalSubmission(r.sessionID); err != nil {
		return "", err
	}
	execID, err := e.deps.Store.EnsureSession(r.sessionID, string(domain.SessionTypeResearch))
	if err != nil {
		return "", err
	}
	if r.alayaDisabled {
		if err := e.deps.Store.ExcludeSessionFromDistillation(r.sessionID); err != nil {
			return "", errors.Join(err, e.deps.Store.AbandonExecution(execID, "interrupted: could not configure run memory"))
		}
	}
	run.execID = execID
	e.runs[r.sessionID] = run
	return execID, nil
}
