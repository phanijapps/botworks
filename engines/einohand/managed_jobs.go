package einohand

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"zbot/engine/einohand/bashtool"
	handdel "zbot/engine/einohand/delegation"
	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

const managedJobName = "managed_job"
const jobExample = `karta job run --json '{"command":"printf ready","timeout_seconds":30}'`

// The capability wraps the same authorized shell as foreground calls.
// It is never offered on Quick Chat, a delegated execution or a script bridge.
type jobTool struct {
	engine                *Engine
	scope                 runScope
	shell                 domain.Tool
	attempt, registration string
}

func (j jobTool) Def() domain.Def {
	return domain.Def{Name: managedJobName, Description: "Run one supervised local shell command and wait for its outcome. The session owner can inspect or cancel it.",
		ParamsJSON: `{"type":"object","additionalProperties":false,"properties":{"command":{"type":"string"},"timeout_seconds":{"type":"integer","minimum":1,"maximum":300}},"required":["command"]}`}
}

func (e *Engine) offerJob(in *driveInput, run *liveRun) {
	if in.req.child || e.deps.Store == nil || e.deps.WardHost == nil {
		return
	}
	for _, tool := range in.tools {
		if tool.Def().Name == ShellInner {
			in.tools = append(in.tools, jobTool{engine: e, scope: in.scope, shell: tool, attempt: run.attemptID, registration: in.req.registrationID})
			in.req.system += "\nFor supervised local work use " + jobExample + " as a separate direct call. Wait for its result."
			return
		}
	}
}

type jobCommand struct {
	Command string `json:"command"`
	Timeout *int   `json:"timeout_seconds,omitempty"`
}

func parseJob(raw string) (jobCommand, error) {
	var cmd jobCommand
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return cmd, err
	}
	if len(fields) < 1 || len(fields) > 2 || fields["command"] == nil || (len(fields) == 2 && fields["timeout_seconds"] == nil) || bashtool.JSONKeys(raw) != len(fields) {
		return cmd, ErrInvalidInput
	}
	if err := json.Unmarshal([]byte(raw), &cmd); err != nil {
		return cmd, err
	}
	if strings.TrimSpace(cmd.Command) == "" || strings.ContainsRune(cmd.Command, 0) || Mediated(cmd.Command) || (fields["timeout_seconds"] != nil && (cmd.Timeout == nil || *cmd.Timeout < 1 || *cmd.Timeout > bashtool.MaxTimeoutSeconds)) {
		return cmd, ErrInvalidInput
	}
	return cmd, nil
}

func (j jobTool) Exec(ctx context.Context, raw string) domain.Result {
	cmd, err := parseJob(raw)
	if err != nil {
		return refusalText(CodeInvalidInput, "Use one local shell command and an optional timeout of 1–300 seconds. "+jobExample)
	}
	e, rc := j.engine, j.scope
	call := handdel.CallIDFrom(ctx)
	if call == "" || len(call) > 256 || rc.execID == "" {
		return refusalText(CodeNotOffered, "Managed jobs require a direct root tool call.")
	}
	host := e.deps.WardHost(rc.sessionID)
	if host == nil {
		return refusalText(CodeDenied, "Job unavailable.")
	}
	identity, err := host.SourceIdentity()
	if err != nil {
		return refusalText(CodeDenied, "Job unavailable.")
	}
	payload := mustJSON(cmd)
	request := store.JobReceipt{ManagedJob: domain.ManagedJob{ID: rand.Text(), ExecutionID: rc.execID}, SessionID: rc.sessionID, AttemptID: j.attempt, CallID: call, Agent: rc.agent, RegistrationID: j.registration, Ward: identity.Ward,
		Fingerprint: fmt.Sprintf("%x", sha256.Sum256(append([]byte(domain.ShellRuntimeFrom(ctx)+"\x00"), payload...)))}
	if !e.jobAuthorized(request) || (rc.ward != "" && rc.ward != identity.Ward) {
		return refusalText(CodeDenied, "Job unavailable.")
	}
	// Use the original shell hook names and payload. Admission is inside the
	// pre-hook boundary, and the post-hook can suppress any result as usual.
	result := e.execInner(ctx, rc, nil, e.deps.Hooks, ShellInner, jobExecution{jobTool: j, request: request, host: host, identity: identity}, payload, time.Now())
	return domain.Result{Output: result.output, Failed: result.err != "", EvidenceIncomplete: result.partial, Recovery: result.recovery}
}

type jobExecution struct {
	jobTool
	request  store.JobReceipt
	host     domain.WardHost
	identity domain.WardSourceIdentity
}

func (j jobExecution) Exec(ctx context.Context, raw string) domain.Result {
	e := j.engine
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	e.jobsMu.Lock()
	receipt, accepted, err := e.deps.Store.AdmitJob(j.request)
	if err != nil {
		e.jobsMu.Unlock()
		return refusalText(CodeDenied, "Job unavailable.")
	}
	if !accepted {
		e.jobsMu.Unlock()
		return domain.Result{Output: "Existing job " + receipt.ID + " is " + receipt.Status + ".", Failed: receipt.Status != domain.JobSucceeded}
	}
	job := &activeJob{ctx: runCtx, scope: j.scope, engine: e, receipt: receipt, host: j.host, identity: j.identity, cancel: cancel, created: time.Now(), clock: time.Now}
	e.jobs[receipt.ID] = job
	job.publish()
	e.jobsMu.Unlock()
	defer func() {
		e.jobsMu.Lock()
		delete(e.jobs, receipt.ID)
		e.jobsMu.Unlock()
	}()
	if j.scope.workDir != "" {
		runCtx = domain.WithWorkDir(runCtx, j.scope.workDir)
	}
	runCtx = domain.WithShellProgress(runCtx, func(_ context.Context, _ time.Duration) {
		job.notice()
	})
	result := j.shell.Exec(domain.WithManagedProcess(runCtx, job), raw)
	job.mu.Lock()
	defer job.mu.Unlock()
	if !job.waited {
		// Setup or launch failed before the product could wait.
		job.settle(errors.New("launch not confirmed"), runCtx.Err())
	}
	if job.settlementErr != nil {
		return refusalText(CodeToolFailed, "Job outcome could not be recorded. Do not retry the invocation.")
	}
	status := job.receipt.Status
	if !e.jobAuthorized(job.receipt) || j.host.WithSourceIdentity(j.identity, true, func() error { return nil }) != nil {
		return refusalText(CodeDenied, "Job result unavailable.")
	}
	// A job receipt authorizes its result, never a claimed file location.
	// Keep paths out of the model's copy even if a process printed a fake notice.
	result.Output = "Managed job " + receipt.ID + " " + status + ".\n" + compaction.AuthorizeLocations(ShellInner, result.Output, "")
	result.Failed = status != domain.JobSucceeded
	// Bind the live tool message to its receipt for each later model request.
	result.Recovery = func() string {
		current, err := e.ManagedJob(receipt.SessionID, receipt.ID, false)
		if err != nil || !current.Terminal() || j.host.WithSourceIdentity(j.identity, true, func() error { return nil }) != nil {
			return ""
		}
		return current.ID
	}
	return result
}

type activeJob struct {
	ctx           context.Context
	mu            sync.Mutex
	scope         runScope
	engine        *Engine
	receipt       store.JobReceipt
	host          domain.WardHost
	identity      domain.WardSourceIdentity
	cancel        context.CancelFunc
	created       time.Time
	waited        bool
	clock         func() time.Time
	lastProgress  time.Time
	observed      int64
	settlementErr error
}

// Start revalidates the pinned ward at the actual launch boundary. It
// never holds the ward lock while waiting for the process.
func (j *activeJob) Start(ctx context.Context, launch func() error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if j.receipt.Status != domain.JobAccepted || !j.engine.jobAuthorized(j.receipt) {
		return domain.ErrJobUnavailable
	}
	return j.host.WithSourceIdentity(j.identity, true, launch)
}

func (j *activeJob) Started() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.receipt.Status == domain.JobCancelling {
		return context.Canceled
	}
	j.lastProgress = j.clock()
	return j.advance(domain.JobRunning)
}

// Progress accepts cumulative output counts. There is no queue of samples:
// one high-water mark survives until the next interval or terminal commit.
func (j *activeJob) Progress(outputBytes int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.waited || outputBytes <= j.observed {
		return
	}
	j.observed = outputBytes
	j.reportProgress()
}

// The shell's one-shot wait notice can report elapsed time even during
// a quiet process. It does not estimate completion.
func (j *activeJob) notice() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.reportProgress()
}

func (j *activeJob) reportProgress() {
	if j.waited || j.receipt.Status != domain.JobRunning {
		return
	}
	now := j.clock()
	if now.Sub(j.lastProgress) < time.Second {
		return
	}
	j.lastProgress = now
	if err := j.advance(domain.JobRunning); err != nil {
		j.cancel()
	}
}

func (j *activeJob) Waited(err, stop error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.settle(err, stop)
}

func (j *activeJob) settle(err, stop error) {
	if j.waited {
		return
	}
	j.waited = true
	status := domain.JobFailed
	switch {
	case err == nil && (j.receipt.Status == domain.JobRunning || j.receipt.Status == domain.JobCancelling):
		status = domain.JobSucceeded
	case errors.Is(stop, context.DeadlineExceeded):
		status = domain.JobTimedOut
	case errors.Is(stop, context.Canceled):
		status = domain.JobCancelled
	}
	if err := j.advance(status); err != nil {
		// Retry only the transaction. Never repeat the command.
		j.settlementErr = j.advance(status)
	}
}

func (j *activeJob) advance(status string) error {
	next, err := j.engine.deps.Store.AdvanceJob(j.receipt, status, j.clock().Sub(j.created).Milliseconds(), j.observed)
	if err != nil {
		j.scope.losses.add("managed job transition", err)
		return err
	}
	j.receipt = next
	j.publish()
	return nil
}

func (j *activeJob) publish() {
	evt := j.receipt.JobEvent()
	j.scope.losses.add("managed job delivery", j.engine.publish(context.WithoutCancel(j.ctx), evt))
	// The durable stream and bus are authoritative. Never block process
	// completion behind a slow consumer of the live run's channel.
	select {
	case j.scope.events <- evt:
	default:
	}
}

// jobAuthorized checks current ownership and the live capability grant,
// including removal or replacement of the agent and changes to ward binding.
func (e *Engine) jobAuthorized(j store.JobReceipt) bool {
	session, err := e.deps.Store.Session(j.SessionID)
	if err != nil || session == nil || session.Type != "research" || session.Ward != j.Ward || (session.Agent != "" && session.Agent != j.Agent) {
		return false
	}
	if j.Agent != "" {
		if e.deps.Snapshot == nil {
			return false
		}
		spec, err := e.deps.Snapshot().RootAgent(j.Agent, j.Ward)
		if err != nil || spec.Ward != j.Ward || spec.RegistrationID != j.RegistrationID || (spec.Tools != nil && !slices.Contains(spec.Tools, ShellInner)) {
			return false
		}
	}
	if e.deps.WardHost == nil || !offered(toolList(e.toolsFor(j.SessionID)), ShellInner) {
		return false
	}
	host := e.deps.WardHost(j.SessionID)
	if host == nil {
		return false
	}
	if active := host.Active(); active != nil {
		identity, err := host.SourceIdentity()
		return err == nil && identity.Ward == j.Ward && active.Name == j.Ward
	}
	if j.Ward == "" {
		return true
	}
	// After a restart the session's host may not have entered its ward yet.
	_, err = host.LocalOnlyWard(j.Ward)
	return err == nil
}

// ManagedJob resolves an owner-scoped snapshot and optionally asks the
// current process handle to stop. An old receipt cannot cancel a new run.
func (e *Engine) ManagedJob(sessionID, id string, cancel bool) (domain.ManagedJob, error) {
	if e.deps.Store == nil {
		return domain.ManagedJob{}, domain.ErrJobUnavailable
	}
	e.jobsMu.Lock()
	job := e.jobs[id]
	if job == nil {
		defer e.jobsMu.Unlock()
		receipt, err := e.deps.Store.ReadJob(sessionID, id)
		if err != nil {
			return domain.ManagedJob{}, err
		}
		if !e.jobAuthorized(receipt) {
			return domain.ManagedJob{}, domain.ErrJobUnavailable
		}
		if !receipt.Terminal() {
			// This engine has no handle. Never resume an orphaned command.
			receipt, err = e.deps.Store.AdvanceJob(receipt, domain.JobInterrupted, receipt.ElapsedMS, receipt.OutputBytes)
			if err != nil {
				return domain.ManagedJob{}, err
			}
			if err = e.publish(context.Background(), receipt.JobEvent()); err != nil { // ctx-ok: job-recovery — a committed interruption must reach the nonblocking bus after the request ends
				return domain.ManagedJob{}, err
			}
		}
		return receipt.ManagedJob, nil
	}
	e.jobsMu.Unlock()
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.receipt.SessionID != sessionID || !e.jobAuthorized(job.receipt) || job.host.WithSourceIdentity(job.identity, true, func() error { return nil }) != nil {
		return domain.ManagedJob{}, domain.ErrJobUnavailable
	}
	if cancel && !job.receipt.Terminal() && job.receipt.Status != domain.JobCancelling && !job.waited {
		if err := job.advance(domain.JobCancelling); err != nil {
			return domain.ManagedJob{}, err
		}
		job.cancel()
	}
	return job.receipt.ManagedJob, nil
}
