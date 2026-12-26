package einohand

// Delegation (40a). `karta delegate run --agent NAME -- TASK` hands a
// self-contained task to a specialist: a CHILD — a separate execution in
// the parent's session, with its own context (the agent's body and the
// task, never the parent's rows), its own meter, step budget and context
// policy, running while the parent goes on. `wait`, `status` and `cancel`
// act on the children THIS run started. The child's answer folds back
// through `wait`; its frames reach the parent's stream, attributed to the
// child and nested under its delegation; cancelling or ending the parent
// cancels and joins its children before the parent closes. A root may
// delegate while the operator's cap allows (`delegation.max_depth`); a
// child never does.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	handdel "zbot/engine/einohand/delegation"
	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// Delegation is what the composition root hands the engine about the tree.
type Delegation struct {
	// MaxDepth is `delegation.max_depth`, the operator's hold: 0 = no run
	// may delegate; 1 and above = a root may start children. A child never
	// delegates in this build, whatever the cap.
	MaxDepth int
	// MaxChildren is `delegation.max_parallel_children`: the children one
	// root may have running at once.
	MaxChildren int
}

// Bounds of a child and of the words about it; variables so tests tune them.
var (
	childSteps      = 8               // a child's step budget: no checkpoint — it answers at the bound
	childCalls      = 20              // the model calls a child may make
	maxChildAnswer  = 8 << 10         // what `wait` returns before it says where to read on
	childJoinBudget = 5 * time.Second // the parent's exit waits this long for its children to close
)

// admissionHook is a test seam: called between a launch's record and its
// count, where two launches at once overlap (nil in production).
var admissionHook func()

// delegationNote is appended to a root's system prompt when it may
// delegate: verbs reach the model through `karta help`, and a run that
// never asks finds delegation late or never (the lesson of 35c).
const delegationNote = "Delegation: this run can hand a self-contained task to a specialist agent — a child run in this session with its own context, which sees only its brief. `karta help delegate` lists the agents and the verbs: `karta delegate run --agent NAME -- TASK` starts one and returns its id, `karta delegate wait ID` returns its answer, `karta delegate status ID` its state, `karta delegate cancel ID` ends it. Delegate what benefits from a separate perspective or context — a review, a search."

// childFooter ends a child's system prompt: what its words become.
const childFooter = "\n\nYou are a delegated specialist in a Karta session. Work with the bash tool; `karta help` lists Karta's verbs. Your final message is returned verbatim to the agent that delegated this task — make it a complete, self-contained answer."

// childRun is one delegated child as its parent holds it.
type childRun struct {
	e                       *Engine
	id, agent, task, callID string
	run                     *liveRun
	steps                   int
	settled                 chan struct{} // closed once its completion is recorded
	startedAt               time.Time
	mu                      sync.Mutex
	state                   string
}

func (c *childRun) setState(s string) {
	c.mu.Lock()
	c.state = s
	c.mu.Unlock()
}

func (c *childRun) getState() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// delegator is a root run's delegation seam; a run without one (Quick
// Chat, a child, a root under a zero cap) is offered no delegate verb.
type delegator struct {
	e        *Engine
	cfg      Delegation
	snapshot func() registry.Snapshot
	parent   *liveRun
	rc       runScope // the parent's scope: its frames and losses
	in       driveInput
	mu       sync.Mutex
	children map[string]*childRun
	ending   bool
	pending  int // launches admitted but not yet recorded (the cap counts them)
	// the parent's stream, guarded: a child's frame is never sent on it
	// once its closing began — a send on a closed channel would take the
	// daemon down (review round 1, P0-1)
	streamMu      sync.RWMutex
	streamClosing chan struct{}
	streamClosed  bool
}

// delegatorFor is the seam for one run, or nil when it may not delegate.
func (e *Engine) delegatorFor(run *liveRun, rc runScope, in driveInput) *delegator {
	cfg := e.deps.Delegation
	if in.req.maxParallel > 0 {
		if cfg.MaxChildren <= 0 || in.req.maxParallel < cfg.MaxChildren {
			cfg.MaxChildren = in.req.maxParallel
		}
	}
	if cfg.MaxDepth <= 0 || e.deps.Snapshot == nil || e.deps.Store == nil {
		return nil
	}
	return &delegator{e: e, cfg: cfg, snapshot: e.deps.Snapshot, parent: run, rc: rc, in: in, children: map[string]*childRun{}, streamClosing: make(chan struct{})}
}

// delegationTools are the verbs a run that may delegate is offered.
func delegationTools(d *delegator) []domain.Tool {
	if d == nil {
		return nil
	}
	return handdel.Tools(delegationRunner{d: d})
}

// isDelegationTool names the delegation verbs on the seam.
func isDelegationTool(inner string) bool {
	switch inner {
	case DelegationRunName, DelegationWaitName, DelegationStatusName, DelegationCancelName, DelegationReadName:
		return true
	}
	return false
}

func (d *delegator) own(id string) (*childRun, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.children[id]
	return c, ok
}

func (d *delegator) maxChildren() int {
	if d.cfg.MaxChildren <= 0 {
		return 1
	}
	return d.cfg.MaxChildren
}

// eligible says whether `name` may be delegated to, in the model's words.
func (d *delegator) eligible(name string) (registry.AgentSpec, string) {
	spec, ok := d.snapshot().Agents[name]
	switch {
	case !ok:
		return spec, fmt.Sprintf("no agent %q — the agents this run may delegate to: %s", name, d.agentList())
	case !offeredCompanion(spec):
		return spec, fmt.Sprintf("agent %q is not offered for delegation (no description, or outside the companion roster) — the agents this run may delegate to: %s", name, d.agentList())
	case len(d.in.req.allowedSubagents) > 0 && !slices.Contains(d.in.req.allowedSubagents, name):
		return spec, fmt.Sprintf("agent %q is not in this agent's allowed_subagents — allowed: %s", name, d.agentList())
	}
	return spec, ""
}

func offeredCompanion(spec registry.AgentSpec) bool {
	return spec.EffectiveType() == registry.AgentCompanion && !registry.IsSystemAgent(spec.Name) && strings.TrimSpace(spec.Description) != ""
}

// agentNames names the agents a task may go to: described, not system,
// filtered by allowedSubagents if configured, sorted.
func (d *delegator) agentNames() []string {
	var names []string
	for name, spec := range d.snapshot().Agents {
		if offeredCompanion(spec) {
			if len(d.in.req.allowedSubagents) > 0 && !slices.Contains(d.in.req.allowedSubagents, name) {
				continue
			}
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// agentList is agentNames as one line for a refusal.
func (d *delegator) agentList() string {
	if names := d.agentNames(); len(names) > 0 {
		return strings.Join(names, ", ")
	}
	return "(none)"
}

// refusalText is a delegation verb's typed refusal.
func refusalText(code, text string) domain.Result {
	return domain.Result{Output: refusal(code, text), Err: errors.New(text)}
}

// start admits a child: the roster's word, the cap, a durable row — then
// the child runs on its own while this call returns at once.
func (d *delegator) start(ctx context.Context, agentName, task, callID string) domain.Result {
	spec, refuse := d.eligible(agentName)
	if refuse != "" {
		return refusalText(CodeNotOffered, refuse)
	}
	// the slot is reserved under the lock and held across the store write:
	// two launches at once (a script's bridged calls) cannot both pass the
	// cap, and a launch the run's end overtakes is closed, never orphaned
	// (review round 1, P0-2)
	d.mu.Lock()
	if d.ending {
		d.mu.Unlock()
		return refusalText(CodeToolFailed, "the run is ending — nothing starts")
	}
	active := d.pending
	for _, c := range d.children {
		if c.getState() == "running" {
			active++
		}
	}
	if active >= d.maxChildren() {
		d.mu.Unlock()
		return refusalText(CodeNotOffered, fmt.Sprintf("busy: %d child(ren) already run (the most this run may have at once) — `karta delegate wait ID` for one, or `karta delegate cancel ID`", active))
	}
	d.pending++
	d.mu.Unlock()
	id, err := d.e.deps.Store.StartChildExecution(d.parent.sessionID, d.parent.execID, spec.Name, task)
	if admissionHook != nil {
		admissionHook()
	}
	if err != nil {
		d.mu.Lock()
		d.pending--
		d.mu.Unlock()
		return refusalText(CodeToolFailed, "the child could not be recorded: "+boundTo(err.Error(), 512))
	}
	// the child outlives this call (the bash step's own bound) and ends with
	// the parent's run: its context is the run's, detached from the call
	childCtx, cancel := context.WithCancel(context.WithoutCancel(d.parent.ctx)) // ctx-ok: einohand-child — a child's life is its parent run's, never the bash call's
	stopWatch := context.AfterFunc(d.parent.ctx, cancel)                        // the parent's cancel or deadline reaches the child
	events := make(chan domain.TimelineEvent, 64)
	steps := effectiveChildSteps(spec)
	run := &liveRun{cancel: cancel, steers: newSteerQueue(), grants: newGrantQueue(steps), agent: spec.Name, execID: id,
		sessionID: d.parent.sessionID, losses: &lossLog{}, ctx: childCtx, done: make(chan struct{})}
	c := &childRun{e: d.e, id: id, agent: spec.Name, task: task, callID: callID, run: run, steps: steps, settled: make(chan struct{}), startedAt: time.Now(), state: "running"}
	d.mu.Lock()
	d.pending--        // the slot is held until the child is counted: no window in which it is neither
	ending := d.ending // the run's end overtook the launch: the row closes at once, nothing runs
	if !ending {
		d.children[id] = c
	}
	d.mu.Unlock()
	if ending {
		d.closeChild(c, "the parent run ended before the child started")
		cancel()
		stopWatch()
		c.run.endWith("cancelled", "the parent run ended before the child started")
		c.setState("cancelled")
		close(c.settled)
		return refusalText(CodeToolFailed, "the run is ending — nothing starts")
	}
	// the delegation is on the record before the child's first frame: the
	// child's frames nest under it; the record and the bus first, the
	// stream through the guard
	started := &domain.TimelineEvent{Kind: domain.EventDelegationStarted, ID: newEventID(),
		Delegation: &domain.DelegationPayload{ChildAgent: spec.Name, Task: task, ExecutionID: id, CallID: callID}}
	text := "delegated to " + spec.Name + ": " + firstLine(task)
	quiet := d.rc
	quiet.events = nil
	d.e.emitEvent(ctx, quiet, domain.EventDelegationStarted, text, started,
		map[string]any{"text": text, "agent": d.rc.agent, "delegation": started.Delegation})
	d.forward(ctx, *started) // the driver's own goroutine: bounded by the call's context too
	go d.launch(c, events, started.ID, stopWatch, spec)
	return domain.Result{Output: fmt.Sprintf("started %s (%s) — %s\nkarta delegate wait %s — its answer · karta delegate status %s — its state · karta delegate cancel %s — end it", id, spec.Name, firstLine(task), id, id, id)}
}

// launch binds the child's model and starts its loop; when it cannot, the
// child is closed as failed. Either way the child's frames are forwarded
// and its completion recorded (supervise).
func (d *delegator) launch(c *childRun, events chan domain.TimelineEvent, startedID string, stopWatch func() bool, spec registry.AgentSpec) {
	childScope := runScope{artifactAllowed: d.rc.artifactAllowed && allowsArtifact(spec.Tools), connectorAllowed: d.rc.connectorAllowed && allowsConnectorAction(spec.Tools, d.rc.localOnly), rootAgent: d.rc.actionRoot(), sessionID: d.parent.sessionID, execID: c.id, agent: spec.Name, events: events, losses: c.run.losses,
		rundir: d.rc.rundir, workDir: d.rc.workDir, ward: d.rc.ward, localOnly: d.rc.localOnly, parentEvent: startedID}
	scopeCtx := domain.WithRunScope(c.run.ctx, domain.RunScope{SessionID: d.parent.sessionID, ExecutionID: c.id, Agent: spec.Name, Realm: domain.RealmForWard(d.rc.ward)})
	if err := d.e.startChild(scopeCtx, childScope, c.run, d.in, spec, c.task); err != nil {
		d.closeChild(c, err.Error()) // the row closes as failed: a lost close is the parent's to report
		c.run.cancel()
		c.run.endWith("failed", err.Error())
		close(events) // no loop ran: the exit sequence's part is done here
		c.run.close()
	}
	d.supervise(c, events, stopWatch)
}

// closeChild closes a child's row as failed before any loop ran.
func (d *delegator) closeChild(c *childRun, reason string) {
	if err := d.e.deps.Store.FinishExecution(c.id, "failed", boundTo(reason, 512), 0, 0); err != nil {
		d.rc.losses.add("finish child execution", err)
	}
}

// supervise forwards the child's frames to the parent's stream and, once
// the child closed, records its completion on the parent's Timeline.
func (d *delegator) supervise(c *childRun, events chan domain.TimelineEvent, stopWatch func() bool) {
	for ev := range events {
		// ctx-ok: einohand-frames — the supervisor's forwarding waits on the stream while the parent runs; the stream's closing is what ends it
		d.forward(context.WithoutCancel(d.parent.ctx), ev) // durable already (emitEvent appended it): the parent's stream carries the child's frames
	}
	<-c.run.done
	stopWatch()
	// ctx-ok: einohand-settle — a child's completion is recorded after its last frame, with a budget that starts HERE
	ctx, stop := context.WithTimeout(context.WithoutCancel(d.parent.ctx), exitBudget)
	defer stop()
	end := c.run.endState()
	c.setState(end.status)
	payload := &domain.DelegationPayload{ChildAgent: c.agent, Task: c.task, ExecutionID: c.id, CallID: c.callID,
		TokensIn: end.in, TokensOut: end.out, DurationMS: time.Since(c.startedAt).Milliseconds(), Status: end.status}
	text := fmt.Sprintf("delegation completed: %s — %s", c.agent, end.status)
	if end.errText != "" {
		text += " (" + end.errText + ")"
	}
	evt := &domain.TimelineEvent{Kind: domain.EventDelegationCompleted, ID: newEventID(), Delegation: payload}
	quiet := d.rc
	quiet.events = nil // the record and the bus first, then the stream through the guard: never a send on a closed channel
	d.e.emitEvent(ctx, quiet, domain.EventDelegationCompleted, text, evt, map[string]any{"text": text, "agent": d.rc.agent, "delegation": payload})
	d.forward(ctx, *evt) // a draining consumer still reads a cancelled child's completion (its settle budget is fresh)
	close(c.settled)
}

// forward carries one of the child's frames to the parent's stream —
// never after the stream's closing began, never blocked on it once it
// did, and never past its context's end (the caller's when it waits
// synchronously: the driver's own goroutine must not block on a stream
// nobody drains — review round 2, P0-1).
func (d *delegator) forward(ctx context.Context, ev domain.TimelineEvent) {
	d.streamMu.RLock()
	defer d.streamMu.RUnlock()
	if d.streamClosed {
		return
	}
	select {
	case d.rc.events <- ev:
	case <-d.streamClosing:
	case <-ctx.Done():
	}
}

// closeStream is the parent's exit, just before its channel closes: the
// frames still in flight are dropped (durable already) and none is sent
// after it. A straggler child's completion is still recorded.
func (d *delegator) closeStream() {
	close(d.streamClosing)
	d.streamMu.Lock()
	d.streamClosed = true
	d.streamMu.Unlock()
}

// join is the parent's exit: admission closes, the children still running
// are cancelled, and every child's completion precedes the parent's own.
func (d *delegator) join(ctx context.Context) {
	d.mu.Lock()
	d.ending = true
	kids := make([]*childRun, 0, len(d.children))
	for _, c := range d.children {
		kids = append(kids, c)
	}
	d.mu.Unlock()
	for _, c := range kids {
		if c.getState() == "running" {
			c.run.cancel()
		}
	}
	for _, c := range kids {
		select {
		case <-c.settled:
		case <-ctx.Done():
			return
		}
	}
}

// wait blocks for a child's completion — for at most the timeout, and no
// longer than the call itself: a wait that ends first leaves the child be.
func (d *delegator) wait(ctx context.Context, id string, timeout time.Duration) domain.Result {
	c, ok := d.own(id)
	if !ok {
		return refusalText(CodeInvalidInput, fmt.Sprintf("no child %q in this run — `karta delegate run --agent NAME -- TASK` starts one", id))
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-c.settled:
		return c.result()
	case <-timer.C:
		return c.progress("still running after " + timeout.String())
	case <-ctx.Done():
		return c.progress("still running — this call's time is up")
	}
}

// status is the child's state in the model's words.
func (d *delegator) status(id string) domain.Result {
	c, ok := d.own(id)
	if !ok {
		return refusalText(CodeInvalidInput, fmt.Sprintf("no child %q in this run", id))
	}
	select {
	case <-c.settled:
		return c.result()
	default:
		return domain.Result{Output: c.id + " " + c.agent + ": running · " + c.run.progress(c.steps, c.startedAt)}
	}
}

// cancel ends a child; idempotent, and scoped to this run's own children.
func (d *delegator) cancel(ctx context.Context, id string) domain.Result {
	c, ok := d.own(id)
	if !ok {
		return refusalText(CodeInvalidInput, fmt.Sprintf("no child %q in this run", id))
	}
	if c.getState() != "running" {
		return domain.Result{Output: fmt.Sprintf("%s already %s", c.id, c.getState())}
	}
	c.run.cancel()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case <-c.settled:
		return c.result()
	case <-timer.C:
	case <-ctx.Done():
	}
	return domain.Result{Output: c.id + " cancelling — its completion is on the Timeline"}
}

func (c *childRun) progress(head string) domain.Result {
	return domain.Result{Output: fmt.Sprintf("%s %s: %s (%s) — `karta delegate wait %s` again", c.id, c.agent, head, c.run.progress(c.steps, c.startedAt), c.id)}
}

// result is a settled child's answer (or why there is none).
func (c *childRun) result() domain.Result {
	state := c.getState()
	if state == "completed" {
		answer, err := c.e.deps.Store.ChildAnswer(c.run.sessionID, c.id)
		if err != nil {
			return refusalText(CodeToolFailed, "the child's answer could not be read: "+boundTo(err.Error(), 512))
		}
		if strings.TrimSpace(answer) == "" {
			return domain.Result{Output: fmt.Sprintf("%s %s completed — the agent wrote no final answer", c.id, c.agent)}
		}
		return domain.Result{Output: fmt.Sprintf("%s %s completed — its answer:\n%s", c.id, c.agent, answerHead(c.id, answer))}
	}
	if state == "cancelled" {
		return domain.Result{Output: fmt.Sprintf("%s %s cancelled — no answer", c.id, c.agent)}
	}
	end := c.run.endState()
	return domain.Result{Output: fmt.Sprintf("%s %s %s%s — no answer", c.id, c.agent, state, reasonSuffix(end.errText)), Err: errors.New("the child " + state)}
}
