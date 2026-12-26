package connectorworker

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"maps"
	jitter "math/rand/v2"
	"slices"
	"time"

	operator "zbot/daemon/server/apigen"
)

func managedBlocked(policy accessPolicy, id string, record connection) bool {
	return policy.Cutoffs[id].Retired || policy.Detached["app:"+record.App] ||
		policy.Detached["app_pause:"+record.App] || policy.Detached["launch:"+record.Launch]
}

// approveManaged runs under the worker guard. Persistent approval commits
// before a generation can be published. Mobile starts never write intent.
func (m *Lifecycle) approveManaged(ctx context.Context, id string, input operator.ConnectorActivation, mobile bool) (*managedProcess, error) {
	raw, err := m.worker.read()
	if err != nil {
		return nil, err
	}
	record, exists := raw.Connections[id]
	if !exists {
		return nil, ErrLifecycleMissing
	}
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return nil, err
	}
	if managedBlocked(policy, id, record) {
		return nil, ErrActivationConflict
	}
	store, err := m.resumeStore()
	if err != nil {
		return nil, err
	}
	intents, err := store.resumeIntents(ctx)
	if err != nil {
		return nil, err
	}
	prior := intents[id]
	if child := m.managed.processes[id]; child != nil {
		if record.Enabled && !policy.blocked(id, record) && record.Generation == child.generation &&
			!slices.ContainsFunc(record.ActionGrants, func(g actionGrant) bool { return g.Agent != input.Agent || g.Scope != input.Scope }) &&
			(mobile || prior.Revision == child.revision && prior.Automatic == flag(input.AutomaticStart)) {
			return child, nil
		}
		return nil, ErrActivationConflict
	}
	// Mobile can use the exact binding already approved locally, even when
	// disabled, but it cannot enable future starts or replace the approval.
	if mobile && prior.Revision != "" {
		if prior.Desired && prior.Automatic {
			return nil, ErrActivationConflict
		}
		if prior.Agent != input.Agent || prior.Scope != input.Scope {
			return nil, ErrActivationConflict
		}
		input.AutomaticStart = &prior.Automatic
	}
	intent, pkg, files, path, err := m.managedBinding(ctx, raw, id, input)
	if err != nil {
		return nil, err
	}
	if mobile {
		if prior.Revision != "" && !sameResumeBinding(prior, intent) {
			return nil, ErrPackageIntegrity
		}
		intent.Revision = prior.Revision
		return m.launchManaged(ctx, raw, intent, pkg, files, path, true)
	}
	intent.Revision = rand.Text()
	intent.Cutoff = policy.Cutoffs[id].Generation
	intent.State = "starting"
	intent.LastAttempt = m.worker.lifecycleNow()
	intent.ApprovedAt = intent.LastAttempt
	intent.ApprovalOrigin = "local_operator"
	if err := store.saveResume(ctx, intent, prior.Revision); err != nil {
		return nil, err
	}
	child, err := m.launchManaged(ctx, raw, intent, pkg, files, path, false)
	if err != nil {
		m.recordResumeFailure(ctx, store, intent, err)
	}
	return child, err
}

// recoverResumeIntents handles deaths between approval, publish, spawn and
// manifest. A normal shutdown previously recorded stopped.
func (m *Lifecycle) recoverResumeIntents(ctx context.Context) error {
	store, err := m.resumeStore()
	if err != nil {
		return err
	}
	intents, err := store.resumeIntents(ctx)
	if err != nil {
		return err
	}
	for _, intent := range intents {
		if !intent.Desired || !intent.Automatic {
			if intent.State == "starting" || intent.State == "ready" || intent.State == "retry_wait" {
				intent.State, intent.NextAttempt = "stopped", 0
				if err := store.saveResume(ctx, intent, intent.Revision); err != nil {
					return err
				}
			}
			continue
		}
		if intent.State == "starting" || intent.State == "ready" {
			intent = failedResume(intent, m.worker.lifecycleNow(), "worker_interrupted")
			if err := store.saveResume(ctx, intent, intent.Revision); err != nil {
				return err
			}
		}
		if intent.State == "retry_wait" && intent.NextAttempt > m.worker.lifecycleNow()+36000 {
			intent.NextAttempt = m.worker.lifecycleNow() + 36000
			if err := store.saveResume(ctx, intent, intent.Revision); err != nil {
				return err
			}
		}
	}
	return nil
}

func failedResume(intent resumeIntent, now int64, reason string) resumeIntent {
	intent.Reason = reason
	intent.ReadySince = 0
	intent.NextAttempt = 0
	intent.State = "attention_required"
	if intent.Automatic && intent.Desired && intent.Attempts < 3 {
		delays := [3]int64{1000, 5000, 30000}
		intent.State = "retry_wait"
		delay := delays[intent.Attempts]
		intent.NextAttempt = now + delay + jitter.Int64N(delay/5+1)
	}
	return intent
}

func (m *Lifecycle) recordResumeFailure(ctx context.Context, store resumeStore, intent resumeIntent, err error) {
	reason := "worker_start_failed"
	switch {
	case errors.Is(err, ErrPackageIntegrity):
		reason = "package_changed"
	case errors.Is(err, ErrLifecycleInvalid):
		reason = "agent_unavailable"
	case errors.Is(err, errWorkerOwned):
		reason = "previous_worker_owned"
	case errors.Is(err, ErrLifecycleBlocked), errors.Is(err, ErrActivationConflict):
		reason = "lifecycle_blocked"
	}
	intent = failedResume(intent, m.worker.lifecycleNow(), reason)
	if reason == "package_changed" || reason == "agent_unavailable" || reason == "lifecycle_blocked" {
		intent.State = "attention_required"
		intent.NextAttempt = 0
	}
	persistResumeState(ctx, store, intent)
}

func (m *Lifecycle) managedExited(id string, child *managedProcess) {
	if child.temporary {
		return
	}
	ctx := context.WithoutCancel(m.managed.ctx)
	store, err := m.resumeStore()
	if err != nil {
		return
	}
	intents, err := store.resumeIntents(ctx)
	if err != nil {
		return
	}
	intent := intents[id]
	if intent.Revision != child.revision {
		return
	}
	if m.managed.ctx.Err() != nil {
		intent.State, intent.Reason, intent.NextAttempt, intent.ReadySince = "stopped", "", 0, 0
		persistResumeState(ctx, store, intent)
		return
	}
	m.recordResumeFailure(ctx, store, intent, ErrActivationFailed)
}

func (m *Lifecycle) superviseManaged() {
	defer close(m.managed.supervisorDone)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-m.managed.ctx.Done():
			return
		case <-ticker.C:
			m.worker.mu.Lock()
			m.reconcileManaged(m.managed.ctx)
			m.worker.mu.Unlock()
		}
	}
}

func (m *Lifecycle) reconcileManaged(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	store, err := m.resumeStore()
	if err != nil {
		return
	}
	intents, err := store.resumeIntents(ctx)
	if err != nil {
		return
	}
	raw, err := m.worker.read()
	if err != nil {
		return
	}
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return
	}
	starting := 0
	for id, child := range m.managed.processes {
		if !child.ready {
			starting++
		}
		if policy.blocked(id, raw.Connections[id]) {
			continue
		}
		intent := intents[id]
		if !child.temporary && intent.Revision != child.revision {
			child.cancel()
			continue
		}
		if !m.validManagedIdentity(ctx, intent, child) {
			child.cancel()
			continue
		}
		current := policy.effective(raw)
		ready := len(current.Connections[id].ActionGrants) > 0 && !slices.ContainsFunc(current.Connections[id].ActionGrants, func(g actionGrant) bool { return !m.worker.actionWorkerReady(current, id, g.Operation) })
		if ready && (!child.ready || !child.temporary && intent.State != "ready") {
			child.ready = true
			if !child.temporary {
				intent.State, intent.Reason, intent.ReadySince, intent.NextAttempt = "ready", "", m.worker.lifecycleNow(), 0
				persistResumeState(ctx, store, intent)
			}
		} else if !ready && time.Since(child.started) > 8*time.Second {
			child.cancel()
		}
		if child.ready && !child.temporary && intent.Attempts > 0 && time.Since(child.started) > 10*time.Minute && intent.ReadySince != 0 && m.worker.lifecycleNow()-intent.ReadySince >= 600000 {
			intent.Attempts = 0
			persistResumeState(ctx, store, intent)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(intents)) {
		intent := intents[id]
		if starting >= 4 {
			break
		}
		if m.managed.processes[id] != nil || !intent.Desired || !intent.Automatic || intent.State == "attention_required" {
			continue
		}
		if intent.State == "starting" || intent.State == "ready" {
			intent = failedResume(intent, m.worker.lifecycleNow(), "worker_interrupted")
			persistResumeState(ctx, store, intent)
			continue
		}
		if !slices.Contains([]string{"stopped", "retry_wait"}, intent.State) || !m.retryDue(intent) {
			continue
		}
		record, exists := raw.Connections[id]
		if !exists || managedBlocked(policy, id, record) {
			continue
		}
		if policy.Cutoffs[id].Generation > intent.Cutoff {
			m.recordResumeFailure(ctx, store, intent, ErrLifecycleBlocked)
			continue
		}
		if _, err := m.startApproved(ctx, store, raw, intent, false); err == nil {
			starting++
		}
	}
}

func (m *Lifecycle) startApproved(ctx context.Context, store resumeStore, raw *snapshot, intent resumeIntent, explicit bool) (*managedProcess, error) {
	input := operator.ConnectorActivation{Agent: intent.Agent, Scope: intent.Scope, AutomaticStart: &intent.Automatic}
	binding, pkg, files, path, err := m.managedBinding(ctx, raw, intent.ID, input)
	if err == nil && !sameResumeBinding(intent, binding) {
		err = ErrPackageIntegrity
	}
	if err == nil && !m.eligibleManagedAgent(ctx, intent.Agent) {
		err = ErrLifecycleInvalid
	}
	if err != nil {
		// Invalid package, runtime or agent prerequisites need a fresh review.
		intent.State, intent.Reason, intent.NextAttempt = "attention_required", "approval_unavailable", 0
		persistResumeState(ctx, store, intent)
		return nil, err
	}
	previous := intent.Revision
	if explicit {
		intent.Revision = rand.Text()
		intent.Attempts = 0
	} else if intent.State == "retry_wait" {
		intent.Attempts++
	}
	intent.State, intent.Reason, intent.LastAttempt, intent.NextAttempt = "starting", "", m.worker.lifecycleNow(), 0
	if err := store.saveResume(ctx, intent, previous); err != nil {
		return nil, err
	}
	child, err := m.launchManaged(ctx, raw, intent, pkg, files, path, false)
	if err != nil {
		m.recordResumeFailure(ctx, store, intent, err)
	}
	return child, err
}

// validManagedIdentity checks the pinned identity on admission. A legacy
// one-shot without a persisted identity remains bounded by its local permit.
func (m *Lifecycle) validManagedIdentity(ctx context.Context, intent resumeIntent, child *managedProcess) bool {
	if intent.Revision != child.revision {
		return false
	}
	if intent.Revision == "" && child.temporary {
		intent = child.binding
	}
	if intent.AgentID == "" {
		return child.temporary || !intent.Automatic
	}
	resolve := m.worker.intake.policy.ResolveResume
	if resolve == nil {
		return false
	}
	agent, ward, ok := resolve(ctx, intent.Agent)
	return ok && agent == intent.AgentID && ward == intent.WardID
}

// managedPermit is called only under the worker authorization mutex.
func (m *Lifecycle) managedPermit(ctx context.Context, raw *snapshot, id string, record connection) bool {
	if m.managed == nil || m.managed.ctx.Err() != nil {
		return false
	}
	child := m.managed.processes[id]
	if child == nil || child.generation != record.Generation {
		return false
	}
	store, err := m.resumeStore()
	if err != nil {
		return false
	}
	intent, err := store.resumeIntent(ctx, id)
	if err != nil {
		return false
	}
	if (!child.temporary && !intent.Desired) || !m.validManagedIdentity(ctx, intent, child) {
		return false
	}
	binding := child.binding
	if record.App != binding.App || record.Launch != binding.Launch || len(record.ActionGrants) != len(child.operations) {
		return false
	}
	definition, err := lifecycleHash(raw.Definitions[raw.Apps[record.App].Definition])
	if err != nil || definition != binding.Definition {
		return false
	}
	for _, grant := range record.ActionGrants {
		if grant.Agent != binding.Agent || grant.Scope != binding.Scope || grant.Revision != record.Generation || !slices.Contains(child.operations, grant.Operation) {
			return false
		}
	}
	return true
}

// SetStartupPolicy updates the revision-bound local startup preference.
func (m *Lifecycle) SetStartupPolicy(ctx context.Context, id string, input operator.ConnectorStartupPolicy) error {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	store, err := m.resumeStore()
	if err != nil {
		return err
	}
	intents, err := store.resumeIntents(ctx)
	if err != nil {
		return err
	}
	intent, exists := intents[id]
	if !exists {
		return ErrLifecycleMissing
	}
	if intent.Revision != input.Revision {
		return ErrLifecycleStale
	}
	if input.AutomaticStart && !intent.Automatic {
		raw, err := m.worker.read()
		if err != nil {
			return err
		}
		binding, _, _, _, err := m.managedBinding(ctx, raw, id, operator.ConnectorActivation{Agent: intent.Agent, Scope: intent.Scope, AutomaticStart: new(true)})
		if err != nil {
			return err
		}
		if !sameResumeBinding(intent, binding) {
			return ErrPackageIntegrity
		}
	}
	prior := intent.Revision
	intent.Revision = rand.Text()
	intent.Automatic = input.AutomaticStart
	if input.AutomaticStart {
		intent.ApprovedAt = m.worker.lifecycleNow()
		intent.ApprovalOrigin = "local_operator"
	}
	if intent.State == "retry_wait" && !intent.Automatic {
		intent.State, intent.NextAttempt = "stopped", 0
	}
	if err := store.saveResume(ctx, intent, prior); err != nil {
		return err
	}
	if m.managed != nil {
		if child := m.managed.processes[id]; child != nil && !child.temporary && child.revision == prior {
			child.revision = intent.Revision
		}
	}
	return nil
}

// RetryStartup starts the exact prior approval and resets its retry budget.
func (m *Lifecycle) RetryStartup(ctx context.Context, id string, revision string) error {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	if m.managed == nil || m.managed.ctx.Err() != nil {
		return ErrActivationFailed
	}
	store, err := m.resumeStore()
	if err != nil {
		return err
	}
	intents, err := store.resumeIntents(ctx)
	if err != nil {
		return err
	}
	intent, exists := intents[id]
	if !exists {
		return ErrLifecycleMissing
	}
	if intent.Revision != revision {
		return ErrLifecycleStale
	}
	if !intent.Desired || m.managed.processes[id] != nil {
		return ErrActivationConflict
	}
	raw, err := m.worker.read()
	if err != nil {
		return err
	}
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return err
	}
	if managedBlocked(policy, id, raw.Connections[id]) || policy.Cutoffs[id].Generation > intent.Cutoff {
		return ErrActivationConflict
	}
	_, err = m.startApproved(ctx, store, raw, intent, true)
	return err
}

func persistResumeState(ctx context.Context, store resumeStore, intent resumeIntent) {
	if err := store.saveResume(ctx, intent, intent.Revision); err != nil {
		log.Print("connector startup state could not be persisted")
	}
}

type retryClock struct {
	revision  string
	dueMillis int64
	deadline  time.Time
}

// Translate the persisted wall-clock due time once into a bounded monotonic
// deadline for the running daemon. Later wall-clock adjustments cannot
// accelerate or indefinitely delay a scheduled retry.
func (m *Lifecycle) retryDue(intent resumeIntent) bool {
	if intent.State != "retry_wait" {
		delete(m.managed.retries, intent.ID)
		return true
	}
	clock, ok := m.managed.retries[intent.ID]
	if !ok || clock.revision != intent.Revision || clock.dueMillis != intent.NextAttempt {
		remaining := max(int64(0), min(int64(36000), intent.NextAttempt-m.worker.lifecycleNow()))
		clock = retryClock{revision: intent.Revision, dueMillis: intent.NextAttempt, deadline: time.Now().Add(time.Duration(remaining) * time.Millisecond)}
		m.managed.retries[intent.ID] = clock
	}
	return !time.Now().Before(clock.deadline)
}
