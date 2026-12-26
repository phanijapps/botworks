package domain

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// TurnPath distinguishes direct sends, agent commands and agent sessions.
type TurnPath uint8

// Paths are determined by session routing, independently of model selection.
const (
	DirectChat TurnPath = iota
	AgentChat
	AgentSession
)

// Phase is a fixed category for monotonic intervals.
type Phase uint8

// Phase totals can overlap. A zero call count means unavailable.
const (
	Admission Phase = iota
	LockWait
	History
	Recall
	SkillRanking
	Prompt
	ProviderCall
	FirstReasoning
	FirstAnswer
	ToolCall
	ToolPreparation
	ProcessStart
	ProcessWait
	OutputHandling
	Persistence
	Delivery
	Compaction
	ToolRouting
	PreToolHook
	PostToolHook
	BridgeSetup
	ShellArguments
	ShellWorkspace
	ShellEnvironment
	ShellShim
	ShellCapture
	ShellSummary
	ShellPersistence
	ToolPublication
	FirstDispatch
	FirstDelivery
	SessionResolution
	ProviderResolution
	ToolDefinitions
	phaseCount
)

// Outcome is a safe classification with no raw error text.
type Outcome uint8

// Terminal and interval outcomes distinguish interruption from failure.
const (
	Success Outcome = iota
	Failed
	Cancelled
	TimedOut
)

// Classify recognizes wrapped cancellations and deadlines.
func Classify(err error) Outcome {
	switch {
	case err == nil:
		return Success
	case errors.Is(err, context.Canceled):
		return Cancelled
	case errors.Is(err, context.DeadlineExceeded):
		return TimedOut
	default:
		return Failed
	}
}

// Counter with Reports=0 means unavailable. Reports counts the
// contributing attempts, so a partial sum is distinguishable from a total.
type Counter struct {
	Value   int64
	Reports uint64
}

// Count preserves reported zero independently of missing usage.
func Count(value int64, known bool) Counter {
	if !known {
		return Counter{}
	}
	return Counter{Value: value, Reports: 1}
}

// Usage contains reported tokens only.
type Usage struct{ Input, Output, Cached Counter }

// PhaseTotal counts invocations and sums their potentially overlapping durations.
type PhaseTotal struct {
	Duration time.Duration
	Calls    uint64
}

// TurnObservation is a single interval within a turn. IDs are local to that turn.
type TurnObservation struct {
	Execution, Round, Tool uint64
	Phase                  Phase
	Outcome                Outcome
	Elapsed                time.Duration
	Bytes, Estimate        int
	Usage                  Usage
}

// TurnReport includes a bounded sample of intervals and complete totals.
type TurnReport struct {
	ID                     string
	Path                   TurnPath
	Outcome                Outcome
	Elapsed                time.Duration
	Phases                 [phaseCount]PhaseTotal
	Rounds, Tools, Retries uint64
	Bytes, Estimate        int64
	Usage                  Usage
	Spans                  []TurnObservation
	Dropped                uint64
}

type turnKey struct{}
type observerKey struct{}

type turnState struct {
	mu                           sync.Mutex
	started                      time.Time
	observer                     func(TurnReport)
	report                       TurnReport
	executions                   uint64
	finished                     bool
	firstReasoning, firstAnswer  atomic.Bool
	firstDispatch, firstDelivery atomic.Bool
}

// TurnScope is copied on fork. Only the bounded aggregate is shared.
type TurnScope struct {
	state                  *turnState
	execution, round, tool uint64
}

// WithTurnObserver opts in to local terminal snapshots. The callback must be quick and concurrency-safe.
func WithTurnObserver(ctx context.Context, observe func(TurnReport)) context.Context {
	return context.WithValue(ctx, observerKey{}, observe)
}

// BeginTurn returns a nil owner for nested calls. The outer chat send
// owns delivery even when the detached engine finishes first.
func BeginTurn(ctx context.Context, path TurnPath) (context.Context, *TurnScope) {
	if TurnFrom(ctx) != nil {
		return ctx, nil
	}
	observer, _ := ctx.Value(observerKey{}).(func(TurnReport))
	if observer == nil {
		return ctx, nil
	}
	state := &turnState{started: time.Now(), observer: observer, report: TurnReport{ID: rand.Text(), Path: path}, executions: 1}
	scope := &TurnScope{state: state, execution: 1}
	return context.WithValue(ctx, turnKey{}, scope), scope
}

// TurnFrom returns the active correlation scope or nil.
func TurnFrom(ctx context.Context) *TurnScope {
	scope, _ := ctx.Value(turnKey{}).(*TurnScope)
	return scope
}

// SetPath records routing after the session lookup.
func (s *TurnScope) SetPath(path TurnPath) {
	if s == nil {
		return
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	s.state.report.Path = path
}

// MarkOutcome carries an engine failure or stop to the outer chat owner.
func (s *TurnScope) MarkOutcome(outcome Outcome) {
	if s == nil {
		return
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if !s.state.finished && outcome != Success {
		s.state.report.Outcome = outcome
	}
}

// Finish publishes at most one snapshot from the turn owner.
func (s *TurnScope) Finish(outcome Outcome) {
	if s == nil {
		return
	}
	t := s.state
	t.mu.Lock()
	if t.finished {
		t.mu.Unlock()
		return
	}
	t.finished = true
	t.report.Elapsed = time.Since(t.started)
	if t.report.Outcome == Success {
		t.report.Outcome = outcome
	}
	report := t.report
	t.mu.Unlock()
	t.observer(report)
}

// ChildExecution allocates a distinct execution inside the parent turn.
func ChildExecution(ctx context.Context) context.Context {
	s := TurnFrom(ctx)
	if s == nil {
		return ctx
	}
	t := s.state
	t.mu.Lock()
	t.executions++
	child := &TurnScope{state: t, execution: t.executions}
	t.mu.Unlock()
	return context.WithValue(ctx, turnKey{}, child)
}

// NextRound associates a generation attempt with its execution.
func NextRound(ctx context.Context, retry bool) context.Context {
	s := TurnFrom(ctx)
	if s == nil {
		return ctx
	}
	t := s.state
	t.mu.Lock()
	t.report.Rounds++
	if retry {
		t.report.Retries++
	}
	next := &TurnScope{state: t, execution: s.execution, round: t.report.Rounds}
	t.mu.Unlock()
	return context.WithValue(ctx, turnKey{}, next)
}

// Attach carries a step's correlation onto a bridge-owned context without
// changing its lifetime or copying the step's authorization values.
func (s *TurnScope) Attach(ctx context.Context) context.Context {
	if s == nil {
		return ctx
	}
	return context.WithValue(ctx, turnKey{}, s)
}

// NextTool associates a tool invocation with its round.
func NextTool(ctx context.Context) context.Context {
	s := TurnFrom(ctx)
	if s == nil {
		return ctx
	}
	t := s.state
	t.mu.Lock()
	t.report.Tools++
	next := &TurnScope{state: t, execution: s.execution, round: s.round, tool: t.report.Tools}
	t.mu.Unlock()
	return context.WithValue(ctx, turnKey{}, next)
}

// Span times a phase without retaining the caller context.
type Span struct {
	scope   *TurnScope
	phase   Phase
	started time.Time
}

// StartPhase begins an interval when observation is enabled.
func StartPhase(ctx context.Context, phase Phase) Span {
	return TurnFrom(ctx).Start(phase)
}

// Start begins a phase on this scope.
func (s *TurnScope) Start(phase Phase) Span {
	if s == nil {
		return Span{}
	}
	return Span{scope: s, phase: phase, started: time.Now()}
}

// End records a phase outcome.
func (s Span) End(err error) {
	if s.scope != nil {
		s.record(Classify(err), 0, 0, Usage{})
	}
}

// EndTool records the output size and prioritizes cancellation over tool failure.
func (s Span) EndTool(ctx context.Context, failed bool, bytes int) {
	if s.scope == nil {
		return
	}
	outcome := Classify(ctx.Err())
	if failed && outcome == Success {
		outcome = Failed
	}
	s.record(outcome, bytes, 0, Usage{})
}

// EndProvider accounts for a request even when its generation fails.
func (s Span) EndProvider(err error, bytes, estimate int, usage Usage) {
	if s.scope != nil {
		s.record(Classify(err), bytes, estimate, usage)
	}
}

// First signals are measured from admission. Only the first fragment of
// each kind takes the aggregate lock, even for a long streaming response.
func (s *TurnScope) First(phase Phase) {
	if s == nil {
		return
	}
	switch phase {
	case FirstDispatch:
		if !s.state.firstDispatch.CompareAndSwap(false, true) {
			return
		}
	case FirstDelivery:
		if !s.state.firstDelivery.CompareAndSwap(false, true) {
			return
		}
	case FirstReasoning:
		if !s.state.firstReasoning.CompareAndSwap(false, true) {
			return
		}
	case FirstAnswer:
		if !s.state.firstAnswer.CompareAndSwap(false, true) {
			return
		}
	default:
		return
	}
	Span{scope: s, phase: phase, started: s.state.started}.record(Success, 0, 0, Usage{})
}

func (c *Counter) add(n Counter) {
	c.Value += n.Value
	c.Reports += n.Reports
}

func (s Span) record(outcome Outcome, bytes, estimate int, usage Usage) {
	elapsed := time.Since(s.started)
	t := s.scope.state
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished || s.phase >= phaseCount {
		return
	}
	r := &t.report
	total := &r.Phases[s.phase]
	total.Calls++
	total.Duration += elapsed
	if s.phase == ProviderCall {
		r.Bytes += int64(bytes)
		r.Estimate += int64(estimate)
		r.Usage.Input.add(usage.Input)
		r.Usage.Output.add(usage.Output)
		r.Usage.Cached.add(usage.Cached)
	}
	// Preserve all totals even when a long run exceeds the detail budget.
	if len(r.Spans) >= 256 {
		r.Dropped++
		return
	}
	r.Spans = append(r.Spans, TurnObservation{Execution: s.scope.execution, Round: s.scope.round, Tool: s.scope.tool, Phase: s.phase, Outcome: outcome, Elapsed: elapsed, Bytes: bytes, Estimate: estimate, Usage: usage})
}
