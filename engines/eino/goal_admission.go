package eino

import (
	"errors"
	"sync"
)

var errGoalExplorationClosed = errors.New("goal: exploration is paused for synthesis review or has stopped")

const goalSynthesisReviewTool = "karta_request_synthesis"

// goalAdmission tracks tool calls across the root and its descendants. A
// review starts only when they have all finished, and blocks new work until
// the review either commits the stop or releases admission on failure.
type goalAdmission struct {
	// steerMu reserves this run through durable acceptance and cleanup.
	steerMu   sync.Mutex
	mu        sync.Mutex
	active    int
	reviewing bool
	stopped   bool
	steered   bool
	attemptID string
}

func (g *goalAdmission) setAttemptID(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.attemptID = id
}

func (g *goalAdmission) currentAttemptID() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.attemptID
}

func (g *goalAdmission) enter() (func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.reviewing || g.stopped {
		return nil, errGoalExplorationClosed
	}
	g.active++
	var once sync.Once
	return func() { once.Do(func() { g.mu.Lock(); g.active--; g.mu.Unlock() }) }, nil
}

func (g *goalAdmission) isStopped() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stopped
}

// beginReview never waits for active work while holding policy locks.
// Its returned finish function is called exactly once after revalidation.
func (g *goalAdmission) beginReview() (func(bool), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.reviewing || g.stopped || g.steered || g.active != 0 {
		return nil, errGoalExplorationClosed
	}
	g.reviewing = true
	var once sync.Once
	return func(commit bool) {
		once.Do(func() {
			g.mu.Lock()
			g.reviewing = false
			if !g.stopped {
				g.stopped = commit
			}
			g.mu.Unlock()
		})
	}, nil
}

// noteSteer records even a steer whose later persistence fails.
func (g *goalAdmission) noteSteer() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return false
	}
	g.steered = true
	return true
}

// commitUnsteered serializes the durable sufficient verdict against new
// steering, so accepted instructions cannot be missed by the stop decision.
func (g *goalAdmission) commitUnsteered(commit func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.reviewing || g.stopped || g.steered {
		return errors.New("goal: review cannot stop after user steering")
	}
	if err := commit(); err != nil {
		return err
	}
	g.reviewing, g.stopped = false, true
	return nil
}
