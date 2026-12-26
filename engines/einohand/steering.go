package einohand

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// User steering, in the first engine's shapes against the REAL store: the
// submission id IS the queued event's id; the store writes the queued row
// and its receipt itself (AppendQueuedSteering), then the entry is queued,
// then the frame is published on the bus. Outcomes (dispatched /
// confirmed / undelivered) are store rows whose payload carries no text —
// the store refuses one — published on the bus like the first engine's.

type steerQueue struct {
	mu      sync.Mutex
	next    int
	entries []steerEntry
	closed  bool
}

type steerEntry struct{ id, text string }

func newSteerQueue() *steerQueue { return &steerQueue{} }

// reserve takes the queue's lock — the first engine's steerMu — from the
// closed check through the store write to the push, so a Steer can never
// land between the exit's close and its drain. False when the run ended.
func (q *steerQueue) reserve(fn func() error) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return domain.ErrNoLiveRun
	}
	return fn()
}

func (q *steerQueue) pushLocked(id, text string) int {
	q.next++
	q.entries = append(q.entries, steerEntry{id: id, text: text})
	return len(q.entries)
}

// drain takes the pending entries at a turn boundary (the queue stays open).
func (q *steerQueue) drain() []steerEntry {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.entries
	q.entries = nil
	return out
}

// closeAndDrain ends the queue and returns what it holds, atomically.
func (q *steerQueue) closeAndDrain() []steerEntry {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	out := q.entries
	q.entries = nil
	return out
}

// Steer queues user text for the run's next turn boundary; with no run in
// flight — or a run that has ended — it returns the seam's ErrNoLiveRun.
// The reservation (the first engine's steerMu) runs from the closed check
// through the store write to the push under ONE lock, so a steer can never
// land between the exit's close and its drain.
func (e *Engine) Steer(ctx context.Context, sessionID, text string) (int, error) {
	if sessionID == "" || strings.TrimSpace(text) == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 65536 {
		return 0, fmt.Errorf("einohand: steer requires a session and valid text of at most 65536 characters")
	}
	e.mu.Lock()
	run := e.runs[sessionID]
	e.mu.Unlock()
	if run == nil {
		return 0, domain.ErrNoLiveRun
	}
	id := newEventID()
	evt := domain.TimelineEvent{ID: id, SessionID: sessionID, ExecutionID: run.execID, Agent: run.agent, Kind: domain.EventAgentStep,
		Timestamp: time.Now().UTC(), Text: "User steering queued for the next model turn",
		Steering: &domain.SteeringEvent{SubmissionID: id, Status: "queued", Text: text}}
	depth := 0
	err := run.steers.reserve(func() error {
		if e.deps.Store != nil {
			if err := e.deps.Store.AppendQueuedSteering(ctx, store.Event{ID: id, SessionID: sessionID, ExecutionID: run.execID, Kind: string(evt.Kind), Payload: string(mustJSON(evt))}, ""); err != nil {
				return fmt.Errorf("einohand: record queued steering: %w", err)
			}
		}
		depth = run.steers.pushLocked(id, text)
		return nil
	})
	if err != nil {
		return 0, err
	}
	run.losses.add("publish queued steering", e.publish(context.WithoutCancel(ctx), evt)) // ctx-ok: the queued event is already durable
	return depth, nil
}

var steeringText = map[string]string{
	"dispatched":  "User steering was included in a request sent to the model; no response observed yet",
	"confirmed":   "A model responded to a request containing the user steering",
	"undelivered": "User steering was not delivered before the run ended",
}

// steeringOutcome records one delivery transition: the store row and its
// receipt first (the payload's steering text is empty — the store refuses
// otherwise), then the bus. Never the run channel, like the first engine.
func (e *Engine) steeringOutcome(ctx context.Context, rc runScope, en steerEntry, status string) {
	text, ok := steeringText[status]
	if !ok {
		return
	}
	evt := domain.TimelineEvent{ID: newEventID(), SessionID: rc.sessionID, ExecutionID: rc.execID, Agent: rc.agent, Kind: domain.EventSession,
		Timestamp: time.Now().UTC(), Text: text, Steering: &domain.SteeringEvent{SubmissionID: en.id, Status: status}}
	if e.deps.Store != nil {
		if err := e.deps.Store.AppendSteeringOutcome(ctx, store.Event{ID: evt.ID, SessionID: rc.sessionID, ExecutionID: rc.execID, Kind: string(evt.Kind), Payload: string(mustJSON(evt))}); err != nil {
			rc.losses.add("steering outcome "+status, err)
			return
		}
	}
	rc.losses.add("publish steering outcome "+status, e.publish(ctx, evt))
}
