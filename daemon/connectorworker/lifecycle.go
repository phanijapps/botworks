package connectorworker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"sync"

	operator "zbot/daemon/server/apigen"
)

// Lifecycle serializes operator cutoffs with the dedicated listener's final authorization checks.
type Lifecycle struct {
	packages  *packageInstaller
	managed   *managedWorkers
	worker    *service
	ledger    lifecycleLedger
	cleanup   ProviderCleanup
	cleanupMu sync.Mutex
}

// ProviderCleanup is the synthetic provider's authorized resource inspection and cleanup seam.
// Inspection must distinguish authoritative presence or absence from an unavailable result.
type ProviderCleanup interface {
	Present(context.Context, operator.ConnectorLifecycleCleanup) (bool, error)
	// Remove must verify the expected immutable owner with the provider before changing the resource.
	Remove(context.Context, operator.ConnectorLifecycleCleanup) error
}

var (
	// ErrLifecycleInvalid means the action, scope, or confirmation is malformed.
	ErrLifecycleInvalid = errors.New("invalid connector lifecycle input")
	// ErrLifecycleMissing means there is no such operator scope or operation.
	ErrLifecycleMissing = errors.New("connector scope or operation not found")
	// ErrLifecycleStale means the preview no longer matches the current affected scope.
	ErrLifecycleStale = errors.New("connector preview is stale")
	// ErrLifecycleBlocked means active or unresolved work prevents applying the plan.
	ErrLifecycleBlocked = errors.New("connector lifecycle action has unresolved blockers")
	// ErrLifecycleConflict means the operation identifier belongs to other input.
	ErrLifecycleConflict = errors.New("connector operation ID already belongs to different input")
)

type lifecycleLedger interface {
	latestConnectionOperations(context.Context, []string) (map[string]string, error)
	lifecycleAccess(context.Context) (accessPolicy, error)
	previewLifecycle(context.Context, *snapshot, operator.ConnectorLifecycleInput) (operator.ConnectorLifecyclePreview, error)
	applyLifecycle(context.Context, string, operator.ConnectorLifecycleApply, func() (*snapshot, error)) (operator.ConnectorLifecycleOperation, error)
	getLifecycle(context.Context, string) (operator.ConnectorLifecycleOperation, error)
	saveLifecycleCleanup(context.Context, string, []operator.ConnectorLifecycleCleanup) error
	settleLifecycleOutcome(context.Context, string, string, operator.ConnectorLifecycleEvidence) error
}

// Preview computes an operator-only revision over the selected scope and work.
func (m *Lifecycle) Preview(ctx context.Context, input operator.ConnectorLifecycleInput) (operator.ConnectorLifecyclePreview, error) {
	if !validLifecycleInput(input) {
		return operator.ConnectorLifecyclePreview{}, ErrLifecycleInvalid
	}
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	current, err := m.worker.read()
	if err != nil {
		return operator.ConnectorLifecyclePreview{}, err
	}
	return m.ledger.previewLifecycle(ctx, current, normalizeLifecycle(input))
}

// Apply commits the local cutoff once and then attempts any approved provider cleanup.
func (m *Lifecycle) Apply(ctx context.Context, id string, request operator.ConnectorLifecycleApply) (operator.ConnectorLifecycleOperation, error) {
	if !identifier.MatchString(id) || !lifecycleRevision.MatchString(request.Revision) || !validLifecycleInput(request.Input) {
		return operator.ConnectorLifecycleOperation{}, ErrLifecycleInvalid
	}
	request.Input = normalizeLifecycle(request.Input)
	m.worker.mu.Lock()
	op, err := m.ledger.applyLifecycle(ctx, id, request, m.worker.read)
	m.worker.mu.Unlock()
	if err != nil {
		return op, err
	}
	m.stopManagedForCutoff(op)
	return m.resumeCleanup(ctx, op)
}

// Get returns local disposition and refreshed unsettled counts independently of registration availability.
func (m *Lifecycle) Get(ctx context.Context, id string) (operator.ConnectorLifecycleOperation, error) {
	if !identifier.MatchString(id) {
		return operator.ConnectorLifecycleOperation{}, ErrLifecycleInvalid
	}
	return m.ledger.getLifecycle(ctx, id)
}

func (m *Lifecycle) resumeCleanup(ctx context.Context, op operator.ConnectorLifecycleOperation) (operator.ConnectorLifecycleOperation, error) {
	m.cleanupMu.Lock()
	defer m.cleanupMu.Unlock()
	current, err := m.ledger.getLifecycle(ctx, op.OperationId)
	if err != nil {
		return op, err
	}
	dirty := false
	for i, item := range current.Cleanup {
		if item.Status != operator.ConnectorLifecycleCleanupStatusCleanupPending {
			continue
		}
		next := m.cleanupStatus(ctx, item)
		dirty = dirty || next != item.Status
		current.Cleanup[i].Status = next
	}
	if dirty {
		if err := m.ledger.saveLifecycleCleanup(ctx, op.OperationId, current.Cleanup); err != nil {
			return current, err
		}
	}
	return current, nil
}

func (m *Lifecycle) cleanupStatus(ctx context.Context, item operator.ConnectorLifecycleCleanup) operator.ConnectorLifecycleCleanupStatus {
	if m.cleanup == nil {
		return operator.ConnectorLifecycleCleanupStatusManualCleanupRequired
	}
	if status, authorized := m.recheckCleanup(ctx, item); !authorized {
		return status
	}
	present, err := m.cleanup.Present(ctx, item)
	if err != nil {
		return operator.ConnectorLifecycleCleanupStatusCleanupPending
	}
	if present {
		if status, authorized := m.recheckCleanup(ctx, item); !authorized {
			return status
		}
		if err := m.cleanup.Remove(ctx, item); err != nil {
			return operator.ConnectorLifecycleCleanupStatusCleanupPending
		}
	}
	return operator.ConnectorLifecycleCleanupStatusCompleted
}

var lifecycleRevision = regexp.MustCompile(`^[a-f0-9]{64}$`)

func validLifecycleInput(input operator.ConnectorLifecycleInput) bool {
	if !identifier.MatchString(input.TargetId) {
		return false
	}
	if flag(input.ProviderCleanup) && input.Action != operator.Disconnect && input.Action != operator.RemoveApp {
		return false
	}
	if flag(input.HardRevoke) && input.Action != operator.Disable && input.Action != operator.Disconnect && input.Action != operator.RemoveApp {
		return false
	}
	switch input.Action {
	case operator.Disable:
		return input.Scope == operator.Connection || input.Scope == operator.App
	case operator.Disconnect, operator.Purge:
		return input.Scope == operator.Connection
	case operator.RemoveApp, operator.Enable:
		return input.Scope == operator.App
	case operator.Uninstall:
		return input.Scope == operator.Launch
	default:
		return false
	}
}

func flag(value *bool) bool { return value != nil && *value }

func normalizeLifecycle(input operator.ConnectorLifecycleInput) operator.ConnectorLifecycleInput {
	if !flag(input.HardRevoke) {
		input.HardRevoke = nil
	}
	if !flag(input.ProviderCleanup) {
		input.ProviderCleanup = nil
	}
	return input
}

func lifecycleHash(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// ValidLifecycleDocument enforces exact JSON fields and rejects duplicate keys and explicit nulls.
func ValidLifecycleDocument(raw []byte, shape any) bool {
	return checkDocument(raw, true) == nil && validUnicodeEscapes(raw) && checkFieldNames(raw, reflect.TypeOf(shape))
}

func (m *Lifecycle) recheckCleanup(ctx context.Context, item operator.ConnectorLifecycleCleanup) (operator.ConnectorLifecycleCleanupStatus, bool) {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	current, err := m.worker.read()
	if err != nil {
		return operator.ConnectorLifecycleCleanupStatusCleanupPending, false
	}
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return operator.ConnectorLifecycleCleanupStatusCleanupPending, false
	}
	if item.Scope == operator.Connection {
		if current.Connections[item.OwnerId].CleanupResource != item.ResourceId || !policy.Cutoffs[item.OwnerId].Retired {
			return operator.ConnectorLifecycleCleanupStatusSharedRetained, false
		}
	} else if current.Apps[item.OwnerId].CleanupResource != item.ResourceId || !policy.Detached["app:"+item.OwnerId] {
		return operator.ConnectorLifecycleCleanupStatusSharedRetained, false
	}
	for id, record := range current.Connections {
		if record.CleanupResource == item.ResourceId && (item.Scope != operator.Connection || item.OwnerId != id) && !policy.Cutoffs[id].Retired {
			return operator.ConnectorLifecycleCleanupStatusSharedRetained, false
		}
	}
	for id, record := range current.Apps {
		if record.CleanupResource == item.ResourceId && (item.Scope != operator.App || item.OwnerId != id) && !policy.Detached["app:"+id] {
			return operator.ConnectorLifecycleCleanupStatusSharedRetained, false
		}
	}
	return operator.ConnectorLifecycleCleanupStatusCleanupPending, true
}
