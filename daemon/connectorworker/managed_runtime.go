package connectorworker

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	operator "zbot/daemon/server/apigen"
	api "zbot/daemon/server/apigen/worker"
)

var (
	// ErrActivationFailed reports a missing runtime, failed launch or failed manifest negotiation.
	ErrActivationFailed = errors.New("the installed worker could not start and negotiate its actions")
	// ErrActivationConflict reports a running worker or a blocked connection.
	ErrActivationConflict = errors.New("connector is already running or its lifecycle prevents activation")
)

type managedWorkers struct {
	ctx            context.Context
	cancel         context.CancelFunc
	origin         string
	processes      map[string]*managedProcess // guarded by the worker authorization mutex
	supervisorDone chan struct{}
	retries        map[string]retryClock
}

type managedProcess struct {
	generation int
	revision   string
	binding    resumeIntent
	operations []api.ConnectorWorkerActionVersion
	temporary  bool
	started    time.Time
	ready      bool
	cancel     context.CancelFunc
	done       chan struct{}
}

// ConfigureManagedWorkers associates a trusted local worker listener with the daemon lifetime.
func (m *Lifecycle) ConfigureManagedWorkers(ctx context.Context, origin string) error {
	if m == nil {
		return nil
	}
	run, cancel := context.WithCancel(ctx)
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	if m.managed != nil {
		cancel()
		return ErrActivationConflict
	}
	m.managed = &managedWorkers{ctx: run, cancel: cancel, origin: origin, processes: map[string]*managedProcess{}, retries: map[string]retryClock{}}
	raw, err := m.worker.read()
	if err != nil && !packageSnapshotMissing(m.packages.home) {
		cancel()
		return err
	}
	if err == nil {
		for id, record := range raw.Connections {
			if raw.Launches[record.Launch].Managed && record.Enabled {
				if err := m.disableManaged(raw, id, record.Generation); err != nil {
					cancel()
					return err
				}
			}
		}
	}
	if err := m.recoverResumeIntents(ctx); err != nil {
		cancel()
		return err
	}
	m.managed.supervisorDone = make(chan struct{})
	go m.superviseManaged()
	return nil
}

// StopManagedWorkers stops the children before the connector ledger closes.
func (m *Lifecycle) StopManagedWorkers() {
	if m == nil || m.managed == nil {
		return
	}
	m.managed.cancel()
	if m.managed.supervisorDone != nil {
		<-m.managed.supervisorDone
	}
	m.worker.mu.Lock()
	var done []chan struct{}
	for _, child := range m.managed.processes {
		done = append(done, child.done)
	}
	m.worker.mu.Unlock()
	for _, finished := range done {
		<-finished
	}
}

// Activate approves a selected agent and scope, launches the installed worker,
// and returns only after it announces the declared action capabilities.
func (m *Lifecycle) Activate(ctx context.Context, id string, input operator.ConnectorActivation) error {
	return m.activateManaged(ctx, id, input, false)
}

// ActivateMobile starts a worker only for this daemon lifetime.
func (m *Lifecycle) ActivateMobile(ctx context.Context, id string, input operator.ConnectorActivation) error {
	if flag(input.AutomaticStart) {
		return ErrLifecycleInvalid
	}
	return m.activateManaged(ctx, id, input, true)
}

func (m *Lifecycle) activateManaged(ctx context.Context, id string, input operator.ConnectorActivation, mobile bool) error {
	if m.managed == nil || m.managed.ctx.Err() != nil || m.managed.origin == "" {
		return ErrActivationFailed
	}
	if !identifier.MatchString(id) || !identifier.MatchString(input.Agent) || !identifier.MatchString(input.Scope) {
		return ErrLifecycleInvalid
	}
	if !m.eligibleManagedAgent(ctx, input.Agent) {
		return ErrLifecycleInvalid
	}
	m.worker.mu.Lock()
	child, err := m.approveManaged(ctx, id, input, mobile)
	m.worker.mu.Unlock()
	if err != nil {
		return err
	}
	return m.awaitManaged(id, child)
}

func (m *Lifecycle) eligibleManagedAgent(ctx context.Context, agent string) bool {
	if m.worker.intake.policy.Resolve == nil {
		return false
	}
	name, _, eligible := m.worker.intake.policy.Resolve(ctx, agent)
	return eligible && name == agent
}

func (m *Lifecycle) awaitManaged(id string, child *managedProcess) error {
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if m.managedReady(m.managed.ctx, id, child.generation) {
			return nil
		}
		select {
		case <-child.done:
			return ErrActivationFailed
		case <-m.managed.ctx.Done():
			child.cancel()
			<-child.done
			return ErrActivationFailed
		case <-deadline.C:
			child.cancel()
			<-child.done
			return ErrActivationFailed
		case <-tick.C:
		}
	}
}

func (m *Lifecycle) launchManaged(ctx context.Context, raw *snapshot, intent resumeIntent, pkg managedPackage, files []packageFile, runtimePath string, temporary bool) (*managedProcess, error) {
	id := intent.ID
	if ctx.Err() != nil || m.managed.ctx.Err() != nil {
		return nil, ErrActivationFailed
	}
	record := raw.Connections[id]
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return nil, err
	}
	if managedBlocked(policy, id, record) || m.managed.processes[id] != nil || (!temporary && policy.Cutoffs[id].Generation > intent.Cutoff) {
		return nil, ErrActivationConflict
	}
	if store, err := m.resumeStore(); err != nil {
		return nil, err
	} else if err := store.reconcileManagedWork(ctx, id, record.Generation); err != nil {
		return nil, err
	}
	staged, cleanup, err := stageManagedPackage(m.packages.home, id, pkg, files)
	if err != nil {
		return nil, err
	}
	run, cancel := context.WithCancel(m.managed.ctx)
	worker, err := staged.command(run)
	if err != nil {
		cancel()
		cleanup()
		return nil, ErrActivationFailed
	}
	if runtimePath != "" {
		worker.Path = runtimePath
		worker.Args[0] = runtimePath
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		cancel()
		cleanup()
		return nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	config, err := json.Marshal(map[string]string{"worker": m.managed.origin, "connection": id, "token": token})
	if err != nil {
		cancel()
		cleanup()
		return nil, err
	}
	worker.Stdin = bytes.NewReader(config)
	command, release, stopOwner, err := supervisorCommand(run, m.packages.home, id, worker)
	if err != nil {
		cancel()
		cleanup()
		return nil, err
	}
	defer release()
	record.Generation = max(record.Generation, policy.Cutoffs[id].Generation) + 1
	if !positive(record.Generation) {
		stopOwner()
		cancel()
		cleanup()
		return nil, ErrActivationConflict
	}
	record.Enabled = true
	record.Grants = api.ConnectorWorkerCapabilities{EventTypes: []api.ConnectorWorkerEventType{}, JobKinds: []api.ConnectorWorkerJobKind{api.Action}}
	record.ActionGrants = nil
	for _, action := range pkg.descriptor.Setup.Actions {
		record.ActionGrants = append(record.ActionGrants, actionGrant{Operation: action.Operation, Agent: intent.Agent, Scope: intent.Scope, Revision: record.Generation})
	}
	raw.Connections[id] = record
	entry := raw.Launches[record.Launch]
	entry.Approved, entry.Managed = true, true
	raw.Launches[record.Launch] = entry
	removeConnectionCredentials(raw, id)
	verifier := sha256.Sum256([]byte(token))
	if raw.Credentials == nil {
		raw.Credentials = map[string]credential{}
	}
	raw.Credentials["managed-"+rand.Text()] = credential{Connection: id, Generation: record.Generation, Verifier: hex.EncodeToString(verifier[:])}
	if err := saveManagedRegistration(m.packages.home, raw); err != nil {
		stopOwner()
		cancel()
		cleanup()
		return nil, err
	}
	if err := command.Start(); err != nil {
		stopOwner()
		cancel()
		cleanup()
		if rollback := m.disableManaged(raw, id, record.Generation); rollback != nil {
			return nil, rollback
		}
		return nil, ErrActivationFailed
	}
	// Holding the connection ownership lock proves older guardians are gone.
	// Remove abandoned private run copies, keeping this verified snapshot.
	cleanupStaleManagedStages(filepath.Dir(staged.directory), staged.directory)
	operations := make([]api.ConnectorWorkerActionVersion, 0, len(record.ActionGrants))
	for _, grant := range record.ActionGrants {
		operations = append(operations, grant.Operation)
	}
	child := &managedProcess{generation: record.Generation, revision: intent.Revision, binding: intent, operations: operations, temporary: temporary, started: time.Now(), cancel: cancel, done: make(chan struct{})}
	m.managed.processes[id] = child
	go m.waitManaged(id, child, command, func() { stopOwner(); cleanup() })
	return child, nil
}

func (p managedPackage) command(ctx context.Context) (*exec.Cmd, error) {
	var command *exec.Cmd
	switch p.descriptor.Runtime {
	case "python":
		path, err := exec.LookPath("python3")
		if err != nil {
			return nil, err
		}
		command = exec.CommandContext(ctx, path, "-B", p.entrypoint)
	case "node":
		path, err := exec.LookPath("node")
		if err != nil {
			return nil, err
		}
		command = exec.CommandContext(ctx, path, p.entrypoint)
	case "native":
		command = exec.CommandContext(ctx, p.entrypoint)
	default:
		return nil, ErrActivationUnsupported
	}
	command.Dir = p.directory
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "SYSTEMROOT=" + os.Getenv("SYSTEMROOT")}
	command.Stdout, command.Stderr = io.Discard, io.Discard
	manageProcessGroup(command)
	return command, nil
}

func (m *Lifecycle) managedReady(ctx context.Context, id string, generation int) bool {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	current, err := m.worker.current(ctx)
	if err != nil || current.Connections[id].Generation != generation || !current.Connections[id].Enabled {
		return false
	}
	grants := current.Connections[id].ActionGrants
	return len(grants) > 0 && !slices.ContainsFunc(grants, func(g actionGrant) bool {
		return !m.worker.actionWorkerReady(current, id, g.Operation)
	})
}

func (m *Lifecycle) waitManaged(id string, child *managedProcess, command *exec.Cmd, cleanup func()) {
	defer cleanup()
	defer close(child.done)
	defer child.cancel()
	if err := command.Wait(); err != nil && m.managed.ctx.Err() == nil {
		log.Print("managed connector worker exited")
	}
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	delete(m.managed.processes, id)
	for key := range m.worker.manifests {
		if key.connection == id && key.generation == child.generation {
			delete(m.worker.manifests, key)
		}
	}
	raw, err := m.worker.read()
	if err != nil || m.disableManaged(raw, id, child.generation) != nil {
		log.Print("managed connector worker could not clear its registration after exit")
	}
	if store, err := m.resumeStore(); err == nil {
		ctx := context.WithoutCancel(m.managed.ctx)
		if err := store.reconcileManagedWork(ctx, id, child.generation); err != nil {
			log.Print("connector prior work could not be reconciled")
		}
	}
	m.managedExited(id, child)
}

func (m *Lifecycle) disableManaged(raw *snapshot, id string, generation int) error {
	record := raw.Connections[id]
	if record.Generation != generation || !raw.Launches[record.Launch].Managed {
		return nil
	}
	record.Enabled = false
	record.Generation++
	if !positive(record.Generation) {
		return ErrActivationConflict
	}
	raw.Connections[id] = record
	removeConnectionCredentials(raw, id)
	return saveManagedRegistration(m.packages.home, raw)
}

func removeConnectionCredentials(raw *snapshot, id string) {
	for key, credential := range raw.Credentials {
		if credential.Connection == id {
			delete(raw.Credentials, key)
		}
	}
}

func saveManagedRegistration(home string, raw *snapshot) error {
	if !raw.validate() {
		return errRegistration
	}
	data, err := json.Marshal(raw)
	if err != nil || len(data) > snapshotLimit {
		return errRegistration
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer root.Close()
	handle, err := openPrivate(root, registrationDir, true)
	if err != nil {
		return err
	}
	if err := handle.Close(); err != nil {
		return err
	}
	return replacePackageRegistration(root, data)
}

func (m *Lifecycle) stopManagedForCutoff(op operator.ConnectorLifecycleOperation) {
	if m.managed == nil || (op.Preview.Input.Action == operator.Enable || op.Preview.Input.Action == operator.Purge) {
		return
	}
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	for _, impact := range op.Affected {
		child := m.managed.processes[impact.ConnectionId]
		if child == nil || child.generation > impact.Generation {
			continue
		}
		delay := time.Duration(0)
		if impact.DrainUntil != nil {
			delay = max(0, time.Until(*impact.DrainUntil))
		}
		go func() {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-child.done:
			case <-timer.C:
				child.cancel()
			}
		}()
	}
}
