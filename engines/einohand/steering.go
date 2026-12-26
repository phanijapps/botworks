package einohand

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"zbot/engine/einohand/lib/store"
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

type steerEntry struct {
	id, text   string
	files      store.AttachmentSend
	dispatched bool
}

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

func (q *steerQueue) pushLocked(entry steerEntry) int {
	q.next++
	q.entries = append(q.entries, entry)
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

// closeIfIdle lets a queued steer win over a proposed stall. Once the
// queue is closed a later steer must not be admitted into a stopped run.
func (q *steerQueue) closeIfIdle() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.entries) != 0 {
		return false
	}
	q.closed = true
	return true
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
	return e.steer(ctx, sessionID, text, "")
}

// SteerRun admits an update only to the named, current run attempt.
func (e *Engine) SteerRun(ctx context.Context, sessionID, text, attemptID string) (int, error) {
	if attemptID == "" {
		return 0, domain.ErrNoLiveRun
	}
	return e.steer(ctx, sessionID, text, attemptID)
}

func (e *Engine) steer(ctx context.Context, sessionID, text, attemptID string) (int, error) {
	send := store.AttachmentSendFrom(ctx)
	if sessionID == "" || (strings.TrimSpace(text) == "" && send.ID == "") || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 65536 {
		return 0, fmt.Errorf("einohand: steer requires a session and valid text of at most 65536 characters")
	}
	e.mu.Lock()
	run := e.runs[sessionID]
	if run == nil || (attemptID != "" && (run.attemptID != attemptID || run.finishing || run.ctx.Err() != nil)) {
		e.mu.Unlock()
		return 0, domain.ErrNoLiveRun
	}
	id := newEventID()
	evt := domain.TimelineEvent{ID: id, SessionID: sessionID, ExecutionID: run.execID, Agent: run.agent, Kind: domain.EventAgentStep,
		Timestamp: time.Now().UTC(), Text: "User steering queued for the next model turn",
		Steering: &domain.SteeringEvent{SubmissionID: id, Status: "queued", Text: text, HasAttachments: send.ID != ""}}
	depth := 0
	err := run.steers.reserve(func() error {
		if e.deps.Store != nil {
			if err := e.deps.Store.AppendQueuedSteering(ctx, store.Event{ID: id, SessionID: sessionID, ExecutionID: run.execID, Kind: string(evt.Kind), Payload: string(mustJSON(evt))}, ""); err != nil {
				return fmt.Errorf("einohand: record queued steering: %w", err)
			}
		}
		depth = run.steers.pushLocked(steerEntry{id: id, text: text, files: send})
		return nil
	})
	e.mu.Unlock()
	if err != nil {
		return 0, err
	}
	run.losses.add("publish queued steering", e.publish(context.WithoutCancel(ctx), evt)) // ctx-ok: the queued event is already durable
	return depth, nil
}

// WithdrawSteering removes only an instruction which is still in the live
// queue. The terminal receipt is committed before the entry can disappear.
func (e *Engine) WithdrawSteering(ctx context.Context, sessionID, submissionID string) (bool, error) {
	e.mu.Lock()
	run := e.runs[sessionID]
	e.mu.Unlock()
	if run == nil {
		return false, nil
	}
	q := run.steers
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false, nil
	}
	for i, entry := range q.entries {
		if entry.id != submissionID || entry.files.ID != "" {
			continue
		}
		evt := domain.TimelineEvent{ID: newEventID(), SessionID: sessionID, ExecutionID: run.execID, Agent: run.agent, Kind: domain.EventSession,
			Timestamp: time.Now().UTC(), Text: "User withdrew queued steering", Steering: &domain.SteeringEvent{SubmissionID: entry.id, Status: "withdrawn"}}
		if e.deps.Store != nil {
			if err := e.deps.Store.AppendSteeringOutcome(ctx, store.Event{ID: evt.ID, SessionID: sessionID, ExecutionID: run.execID, Kind: string(evt.Kind), Payload: string(mustJSON(evt))}); err != nil {
				return false, err
			}
		}
		q.entries = append(q.entries[:i], q.entries[i+1:]...)
		run.losses.add("publish withdrawn steering", e.publish(context.WithoutCancel(ctx), evt))
		return true, nil
	}
	return false, nil
}

var steeringText = map[string]string{
	"dispatched":  "User steering was included in a request sent to the model; no response observed yet",
	"confirmed":   "A model responded to a request containing the user steering",
	"undelivered": "User steering was not delivered before the run ended",
	"unknown":     "The provider may have received the user steering, but delivery could not be confirmed",
}

func (e *Engine) dispatchSteering(ctx context.Context, rc runScope, entries []steerEntry, attachmentsOnly bool) {
	for i := range entries {
		entry := &entries[i]
		if entry.dispatched || (attachmentsOnly && entry.files.ID == "") {
			continue
		}
		entry.dispatched = true
		e.steeringOutcome(ctx, rc, *entry, "dispatched")
	}
}

func (entry steerEntry) interruptedStatus() string {
	if entry.files.ID != "" && entry.dispatched {
		return "unknown"
	}
	return "undelivered"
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
