package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// Steer lets the user speak INTO a running agent: the message is queued
// per session and injected as a real user message before the next model
// call, so the model reads it mid-run and adjusts. It never interrupts a
// tool or a model call in flight — it lands at the next turn boundary —
// and it never edits history: the injected message persists like any user
// turn, so the transcript shows exactly what the user said and when.
//
// Scope: steering reaches the ROOT run of the session. A delegated child
// runs an isolated context under its own task; steering the root is what
// changes what happens next (the root can re-delegate). Children are not
// steered directly — their brief is the contract.

// SteerQueues holds the pending user messages per session. Safe for
// concurrent senders; drained by the run's middleware.
type SteerQueues struct {
	mu     sync.Mutex
	queues map[string][]steeringEntry
}

type steeringEntry struct {
	id      string
	text    string
	message *schema.Message
}

type steerTarget struct {
	execution string
	agent     string
	queue     string
}

func steerQueueKey(session string, gate *goalAdmission) string {
	return fmt.Sprintf("%s:%p", session, gate)
}

// NewSteerQueues returns an empty set of per-session steer queues.
func NewSteerQueues() *SteerQueues {
	return &SteerQueues{queues: map[string][]steeringEntry{}}
}

// Push queues a user message for the session's next model call. Returns
// the queue depth after the push.
func (q *SteerQueues) Push(sessionID, id, text string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.queues[sessionID] = append(q.queues[sessionID], steeringEntry{id: id, text: text, message: schema.UserMessage(text)})
	return len(q.queues[sessionID])
}

// Drain returns and clears the pending messages for a session (nil when none).
func (q *SteerQueues) Drain(sessionID string) []steeringEntry {
	q.mu.Lock()
	defer q.mu.Unlock()
	msgs := q.queues[sessionID]
	delete(q.queues, sessionID)
	return msgs
}

// restore puts an unprepared batch ahead of newer accepted instructions.
func (q *SteerQueues) restore(sessionID string, entries []steeringEntry) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.queues[sessionID] = append(entries, q.queues[sessionID]...)
}

// Len reports the pending count for a session.
func (q *SteerQueues) Len(sessionID string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.queues[sessionID])
}

// steerMW injects queued user messages before the model call. Ordered
// FIRST among the BeforeModel hooks so the rest (reduction, budget,
// reclaim, usage) see the injected turn and size the request with it.
type steerMW struct {
	adk.BaseChatModelAgentMiddleware
	queues  *SteerQueues
	session string
	queue   string
	emit    emitFunc
	in      runInput
	// persist writes the entire batch as durable user rows before the
	// model reads it (durable-first, like the opening goal). nil in tests
	// that don't care about the transcript.
	persist  func(messages []steeringEntry) error
	dispatch *steeringDispatch
	// onlyRoot: children never inject (their brief is the contract).
	onlyRoot bool
}

func (m *steerMW) BeforeModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if m.onlyRoot && m.in.isChild {
		return ctx, state, nil
	}
	queue := m.queue
	if queue == "" {
		queue = m.session // isolated middleware tests without a run gate
	}
	entries := m.queues.Drain(queue)
	if len(entries) == 0 {
		return ctx, state, nil
	}
	// Durable-first: write each injected message as a user row BEFORE the
	// model reads it, so the transcript shows what the user said even if
	// the run dies mid-call. The row is the record; the injection is the
	// model's copy of it.
	if m.persist != nil {
		if err := m.persist(entries); err != nil {
			m.queues.restore(queue, entries)
			return ctx, state, fmt.Errorf("engine: cannot save user steering; no steering was delivered: %w", err)
		}
	}
	// Inject as user messages at the END of the working history: the model
	// reads them as the user speaking now, after everything so far. They
	// persist (no stripping) — the transcript must show the steer.
	for _, entry := range entries {
		state.Messages = append(state.Messages, entry.message)
	}
	if m.dispatch != nil {
		m.dispatch.prepare(entries)
	}
	if m.emit != nil {
		m.emit(domain.EventAgentStep, "engine: user steered the run — message injected before this model call")
	}
	return ctx, state, nil
}

// Steer queues a user message into the session's LIVE run. It requires a
// run that is actually in flight — the same fact Cancel uses — so a
// message can never sit queued against an idle session and poison the next
// turn (2026-12-01: a queued probe drained into a goal started minutes
// later). The caller gets a typed refusal and sends a normal turn instead.
func (a *Adapter) Steer(ctx context.Context, sessionID, text string) (int, error) {
	if sessionID == "" || strings.TrimSpace(text) == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 65536 {
		return 0, fmt.Errorf("engine: steer requires a session and valid text of at most 65536 characters")
	}
	a.mu.Lock()
	_, live := a.cancels[sessionID]
	gate := a.admissions[sessionID]
	a.mu.Unlock()
	if !live || gate == nil {
		return 0, ErrNoLiveRun
	}
	// Reserve this specific run without holding the adapter-wide lock while
	// SQLite or the event bus is slow. Cleanup takes the same reservation.
	gate.steerMu.Lock()
	defer gate.steerMu.Unlock()
	a.mu.Lock()
	_, live = a.cancels[sessionID]
	target, ok := a.steerTargets[sessionID]
	current := a.admissions[sessionID] == gate
	a.mu.Unlock()
	if !live || !current || !ok || target.execution == "" || !gate.noteSteer() {
		return 0, ErrNoLiveRun
	}
	// Record accepted text separately from the transcript. An in-flight tool
	// exchange must remain contiguous until the safe delivery boundary.
	id := a.idGen()
	event := domain.TimelineEvent{ID: id, SessionID: sessionID, ExecutionID: target.execution, Agent: target.agent, Kind: domain.EventAgentStep, Timestamp: time.Now().UTC(), Text: "User steering queued for the next model turn", Steering: &domain.SteeringEvent{SubmissionID: id, Status: "queued", Text: text}}
	payload, err := json.Marshal(event)
	if err != nil {
		return 0, fmt.Errorf("engine: record queued steering: %w", err)
	}
	if err := a.st.AppendQueuedSteering(ctx, store.Event{ID: event.ID, SessionID: sessionID, ExecutionID: target.execution, Kind: string(event.Kind), Payload: string(payload), CreatedAt: event.Timestamp.Format(time.RFC3339Nano)}, gate.currentAttemptID()); err != nil {
		return 0, fmt.Errorf("engine: record queued steering: %w", err)
	}
	n := a.steers.Push(target.queue, id, text)
	if a.bus != nil {
		_ = a.bus.Publish(context.WithoutCancel(ctx), event) //nolint:errcheck // ctx-ok: queued event is already durable
	}
	return n, nil
}

// steeringBatch is the durable user-row form of an injected steering batch.
// Both loops write it before the model reads the messages.
func steeringBatch(in runInput, entries []steeringEntry) []store.Message {
	batch := make([]store.Message, 0, len(entries))
	for _, entry := range entries {
		batch = append(batch, store.Message{
			ID: entry.id, SessionID: in.sessionID,
			ExecutionID: in.execID, Role: "user", Agent: in.agent(), Content: entry.message.Content,
		})
	}
	return batch
}

// recordUndeliveredSteer only applies to entries that never left the queue.
// If the event cannot be saved, the durable queued event remains an unknown
// outcome; a missing event must not be interpreted as successful delivery.
func (a *Adapter) recordUndeliveredSteer(ctx context.Context, in runInput, entry steeringEntry) {
	a.recordSteeringOutcome(ctx, in, entry.id, "undelivered")
}

func (a *Adapter) recordSteeringOutcome(ctx context.Context, in runInput, submissionID, status string) bool {
	text := "User steering delivery is unknown"
	switch status {
	case "dispatched":
		text = "User steering was included in a request sent to the model; no response observed yet"
	case "confirmed":
		text = "A model responded to a request containing the user steering"
	case "undelivered":
		text = "User steering was not delivered before the run ended"
	}
	event := domain.TimelineEvent{ID: a.idGen(), SessionID: in.sessionID, ExecutionID: in.execID, Agent: in.agent(), Kind: domain.EventSession, Timestamp: time.Now().UTC(), Text: text, Steering: &domain.SteeringEvent{SubmissionID: submissionID, Status: status}}
	payload, err := json.Marshal(event)
	if err != nil {
		return false
	}
	if err := a.st.AppendSteeringOutcome(ctx, store.Event{ID: event.ID, SessionID: in.sessionID, ExecutionID: in.execID, Kind: string(event.Kind), Payload: string(payload), CreatedAt: event.Timestamp.Format(time.RFC3339Nano)}); err != nil {
		return false
	}
	if a.bus != nil {
		_ = a.bus.Publish(ctx, event) //nolint:errcheck // persisted event is replayable
	}
	return true
}

// ErrNoLiveRun is returned by Steer when the session has no run in flight.
// The sentinel lives in domain, beside the AgentEngine contract that
// returns it, so the server can recognize it without importing a shard.
var ErrNoLiveRun = domain.ErrNoLiveRun

// IsLive implements domain.AgentEngine: a run is live exactly when this
// session has a registered cancel — the same truth Steer and Cancel use.
func (a *Adapter) IsLive(sessionID string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, live := a.cancels[sessionID]
	return live
}

// registerSteerAdmission exposes a run only after its review gate exists.
func (a *Adapter) registerSteerAdmission(sessionID string, cancel context.CancelFunc, gate *goalAdmission, execution, agent string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.admissions == nil {
		a.admissions = make(map[string]*goalAdmission)
	}
	if a.steerTargets == nil {
		a.steerTargets = make(map[string]steerTarget)
	}
	a.cancels[sessionID] = cancel
	a.admissions[sessionID] = gate
	a.steerTargets[sessionID] = steerTarget{execution: execution, agent: agent, queue: steerQueueKey(sessionID, gate)}
}
