package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

var (
	errGoalBusy        = errors.New("session is busy")
	errGoalConflict    = errors.New("submission input changed")
	errGoalWrongType   = errors.New("wrong type of session")
	errGoalNormalize   = errors.New("could not normalize the submission")
	errGoalUnavailable = errors.New("goal admission is unavailable")
)

type goalEngineError struct{ err error }

func (e *goalEngineError) Error() string { return e.err.Error() }
func (e *goalEngineError) Unwrap() error { return e.err }

type goalAdmission struct {
	// prepare runs only for unadmitted work, with the ordinary session lease held.
	prepare        func(*store.Session) error
	guard          func(func() error) error
	retainEvidence bool
}

// admitGoal shares keyed recovery, the session lease, and the durable
// engine admission with HTTP, stdio (through HTTP), and connector work.
func (s *Server) admitGoal(ctx context.Context, goal domain.GoalRequest, id string, options goalAdmission) (*store.GoalSubmission, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	encoded, err := json.Marshal(goal)
	if err != nil {
		return nil, errGoalNormalize
	}
	sum := sha256.Sum256(encoded)
	digest := hex.EncodeToString(sum[:])
	session := goal.SessionID
	unlock := s.goalSubmissionLocks.acquire(session)
	defer unlock()
	row, err := s.db.ReadGoalSubmission(session, id)
	if err != nil {
		return nil, err
	}
	if row != nil {
		if row.Digest != digest {
			return nil, errGoalConflict
		}
		if row.Status == "running" && options.retainEvidence {
			return s.reconcileConnectorRun(ctx, session, id, row)
		}
		return row, nil
	}
	release, ok := s.chat.TrySessionLease(session)
	if !ok {
		return nil, errGoalBusy
	}
	held := true
	defer func() {
		if held {
			release()
		}
	}()
	sess, err := s.db.Session(session)
	if err != nil {
		return nil, err
	}
	if options.prepare != nil {
		if err := options.prepare(sess); err != nil {
			return nil, err
		}
	} else {
		if sess == nil {
			return nil, nil
		}
		if sess.Type != string(domain.SessionTypeResearch) {
			return nil, errGoalWrongType
		}
	}
	ctx = store.WithGoalSubmission(ctx, store.GoalSubmissionInput{
		ID: id, Digest: digest, Guard: options.guard, RetainEvidence: options.retainEvidence,
	})
	events, err := s.engine.RunGoal(ctx, goal)
	if err != nil {
		return nil, &goalEngineError{err: err}
	}
	held = false
	go drainGoal(events, release)
	row, err = s.db.ReadGoalSubmission(session, id)
	if err == nil && row == nil {
		return nil, errGoalUnavailable
	}
	return row, err
}
