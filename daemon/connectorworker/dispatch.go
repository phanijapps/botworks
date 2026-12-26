package connectorworker

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	api "zbot/daemon/server/apigen/worker"
)

// DispatchGoal identifies an authorized goal and its durable acceptance.
type DispatchGoal struct {
	Session, Agent, Ward, Submission, Text string
	ProvisionedSession                     string
	KnownRun                               string
}

// DispatchHooks record provisioning before admission and guard the keyed write.
type DispatchHooks struct {
	Provisioned func(identity string) error
	Authorized  func(commit func() error) error
}

// DispatchResult is the durable outcome of ordinary keyed admission.
type DispatchResult struct {
	Run, Status, Code string
	ReplyEligible     bool
}

// GoalAdmission recovers or starts one goal under the ordinary session lease.
// An empty result with no error leaves the event pending.
type GoalAdmission func(context.Context, DispatchGoal, DispatchHooks) (DispatchResult, error)

// Dispatch wires keyed admission and retirement of reconciled admission evidence.
type Dispatch struct {
	DesktopSetup      bool
	RecoverManaged    bool
	Admit             GoalAdmission
	Forget            DispatchForget
	Answer            ReplySource
	Fence             ReplyFence
	SuspendAdmissions bool
}

type admissionAck struct {
	id, session string
}

type pendingWork struct {
	seq     int64
	id      string
	key     receiptKey
	binding workBinding
	payload []byte
	session string
	run     string
	status  string
}

type dispatchLedger interface {
	pending(context.Context, int64, int) ([]pendingWork, error)
	provisioned(context.Context, string, string) error
	record(context.Context, pendingWork, DispatchResult) error
	acknowledgements(context.Context, int) ([]admissionAck, error)
	acknowledged(context.Context, string) error
}

// ErrDispatchRevoked means the pinned operator route no longer authorizes work.
var ErrDispatchRevoked = errors.New("connector dispatch authorization ended")

// ErrDispatchPaused leaves approved but unadmitted work queued while the listener is off.
var ErrDispatchPaused = errors.New("connector intake is paused")

const (
	dispatchInterval = 250 * time.Millisecond
	dispatchBatch    = 32
	dispatchParallel = 8
)

func (s *service) dispatch(ctx context.Context, ledger dispatchLedger, dispatch Dispatch) {
	tick := time.NewTicker(dispatchInterval)
	defer tick.Stop()
	var lastWarning time.Time
	for ctx.Err() == nil {
		ackErr := acknowledgeAdmissions(ctx, ledger, dispatch.Forget)
		workErr := s.dispatchPass(ctx, ledger, dispatch.Admit)
		replyErr := s.maintainReplies(ctx)
		if (ackErr != nil || workErr != nil || replyErr != nil) && ctx.Err() == nil && time.Since(lastWarning) >= 30*time.Second {
			log.Print("connector dispatcher deferred one or more reconciliations")
			lastWarning = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func acknowledgeAdmissions(ctx context.Context, ledger dispatchLedger, forget DispatchForget) error {
	if forget == nil {
		return nil
	}
	acks, err := ledger.acknowledgements(ctx, dispatchBatch)
	if err != nil {
		return err
	}
	var result error
	for _, ack := range acks {
		if err := forget(ctx, ack.session, submissionID(ack.id)); err != nil {
			result = errors.Join(result, err)
			continue
		}
		result = errors.Join(result, ledger.acknowledged(ctx, ack.id))
	}
	return result
}

// DispatchForget retires reconciled run identity evidence.
type DispatchForget func(ctx context.Context, session, submission string) error

func submissionID(acceptance string) string { return "connector-" + acceptance }

func (s *service) dispatchPass(ctx context.Context, ledger dispatchLedger, admit GoalAdmission) error {
	jobs := make(chan pendingWork, dispatchParallel)
	var once sync.Once
	var firstErr error
	var workers sync.WaitGroup
	for range dispatchParallel {
		workers.Go(func() {
			for head := range jobs {
				if ctx.Err() != nil {
					return
				}
				if err := s.dispatchOne(ctx, ledger, admit, head); err != nil {
					once.Do(func() { firstErr = err })
				}
			}
		})
	}
	scanErr := enqueueDispatch(ctx, ledger, jobs)
	close(jobs)
	workers.Wait()
	return errors.Join(scanErr, firstErr)
}

func enqueueDispatch(ctx context.Context, ledger dispatchLedger, jobs chan<- pendingWork) error {
	var after int64
	for ctx.Err() == nil {
		heads, err := ledger.pending(ctx, after, dispatchBatch)
		if err != nil || len(heads) == 0 {
			return err
		}
		for _, head := range heads {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case jobs <- head:
			}
		}
		after = heads[len(heads)-1].seq
	}
	return ctx.Err()
}

func (s *service) dispatchOne(ctx context.Context, ledger dispatchLedger, admit GoalAdmission, head pendingWork) error {
	event, goal, err := dispatchInput(head.payload)
	if err != nil {
		return ledger.record(ctx, head, DispatchResult{Status: "failed", Code: "invalid_event"})
	}
	result, err := admit(ctx, DispatchGoal{
		Session: head.binding.Session, Agent: head.binding.Agent, Ward: head.binding.Ward,
		Submission: submissionID(head.id), Text: goal, ProvisionedSession: head.session, KnownRun: head.run,
	}, DispatchHooks{
		Provisioned: func(identity string) error { return ledger.provisioned(ctx, head.id, identity) },
		Authorized:  func(commit func() error) error { return s.authorizeDispatch(ctx, head, event, commit) },
	})
	if err != nil || result.Status == "" || result.Status == head.status && result.Run == head.run {
		return err
	}
	return ledger.record(ctx, head, result)
}

func (s *service) authorizeDispatch(ctx context.Context, head pendingWork, event decodedEvent, commit func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	current, err := s.current(ctx)
	if err != nil {
		return err
	}
	if err := s.checkPinnedRoute(ctx, current, head, event); err != nil {
		return err
	}
	if s.suspendAdmissions {
		return ErrDispatchPaused
	}
	return commit()
}

func (s *service) checkPinnedRoute(ctx context.Context, current *snapshot, head pendingWork, event decodedEvent) error {
	connection := strings.TrimPrefix(head.key.scope, "integration:")
	record := current.Connections[connection]
	if !record.Enabled || record.Generation != head.binding.Generation ||
		!hasActiveWorker(current, connection, record.Generation) {
		return ErrDispatchRevoked
	}
	// Re-resolve exactly as at acceptance, using the operator's durable grant.
	// Accepted work is independent of whether workers have re-announced.
	if !slices.Contains(record.Grants.EventTypes, event.kind) {
		return ErrDispatchRevoked
	}
	binding, err := s.intake.routeEvent(ctx, current, workerKey{connection: connection, generation: record.Generation}, event)
	switch {
	case errors.Is(err, errRouteNotAllowed), errors.Is(err, errAmbiguousRoute), errors.Is(err, errInvalidEvent):
		return ErrDispatchRevoked
	case err != nil:
		return err
	case !binding.sameTarget(head.binding):
		return ErrDispatchRevoked
	}
	if record.oAuthExpires != 0 && s.lifecycleNow() >= record.oAuthExpires {
		return ErrDispatchRevoked
	}
	return nil
}

func hasActiveWorker(current *snapshot, connection string, generation int) bool {
	for key := range current.active {
		if key.connection == connection && key.generation == generation {
			return true
		}
	}
	return false
}

func dispatchInput(body []byte) (decodedEvent, string, error) {
	var frame eventFrame
	if err := json.Unmarshal(body, &frame); err != nil {
		return decodedEvent{}, "", err
	}
	event := decodedEvent{kind: frame.Type, source: make(map[string]string)}
	if err := json.Unmarshal(frame.Source, &event.source); err != nil {
		return decodedEvent{}, "", err
	}
	switch frame.Type {
	case api.MessageReceived:
		var message api.ConnectorWorkerMessageEvent
		if err := json.Unmarshal(body, &message); err != nil {
			return decodedEvent{}, "", err
		}
		return event, message.Data.Text, nil
	case api.ResourceChanged:
		var resource api.ConnectorWorkerResourceEvent
		if err := json.Unmarshal(body, &resource); err != nil {
			return decodedEvent{}, "", err
		}
		event.resource = resource.Data.Resource.Id
		event.source["resource_kind"] = resource.Data.Resource.Kind
		return event, "Connector resource change:\n" + string(frame.Data), nil
	default:
		return decodedEvent{}, "", errors.New("unknown connector event type")
	}
}
