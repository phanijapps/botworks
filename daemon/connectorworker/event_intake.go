package connectorworker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	api "zbot/daemon/server/apigen/worker"
)

// TargetPolicy uses the daemon's existing agent, ward, and session authority.
type TargetPolicy struct {
	// ResolveResume binds stable agent and ward identities for persistent approval.
	ResolveResume func(ctx context.Context, ref string) (agentID, wardID string, eligible bool)
	Resolve       func(ctx context.Context, ref string) (agent, ward string, eligible bool)
	CheckSession  func(ctx context.Context, id, agent, ward string) (compatible bool, err error)
}

// Intake is the worker listener's event ledger and ordinary target policy.
type Intake struct {
	ledger eventLedger
	policy TargetPolicy
}

// EventIntake wires a ledger adapter to the daemon's target policy.
func EventIntake(ledger eventLedger, policy TargetPolicy) Intake {
	return Intake{ledger: ledger, policy: policy}
}

func (s *service) GetConnectorEvent(w http.ResponseWriter, r *http.Request, id api.ConnectorWorkerId) {
	rec, code := s.lookupEvent(r, id)
	if code != "" {
		writeProblem(w, code)
	} else {
		writeEventReceipt(w, http.StatusOK, rec)
	}
}

func (s *service) lookupEvent(r *http.Request, id string) (eventReceipt, api.ConnectorWorkerProblemCode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, key, code := s.authenticate(r)
	if code != "" {
		return eventReceipt{}, code
	}
	if !identifier.MatchString(id) {
		return eventReceipt{}, api.InvalidInput
	}
	if s.intake.ledger == nil {
		return eventReceipt{}, api.Unavailable
	}
	rec, found, err := s.intake.ledger.lookup(r.Context(), integrationReceiptKey(key.connection, id))
	if err != nil {
		return eventReceipt{}, api.Unavailable
	}
	if !found {
		return eventReceipt{}, api.NotFound
	}
	return rec, ""
}

func (s *service) PutConnectorEvent(w http.ResponseWriter, r *http.Request, id api.ConnectorWorkerId) {
	initial, key, ok := s.authorizeBeforeBody(w, r)
	if !ok || !s.eventAvailable(w, id) {
		return
	}
	event, code := readEvent(w, r, initial.Connections[key.connection].Limits.EventBytes)
	if code != "" {
		writeProblem(w, code)
		return
	}
	rec, result, code := s.acceptEvent(r, key, id, event)
	if code != "" {
		writeProblem(w, code)
		return
	}
	switch result {
	case accepted:
		writeEventReceipt(w, http.StatusAccepted, rec)
	case duplicate:
		writeEventReceipt(w, http.StatusOK, rec)
	case conflict:
		writeProblem(w, api.IdempotencyConflict)
	case saturated:
		writeProblem(w, api.Backpressure)
	}
}

func (s *service) acceptEvent(r *http.Request, key workerKey, id string, event decodedEvent) (eventReceipt, intakeOutcome, api.ConnectorWorkerProblemCode) {
	// Serialize the last authority check and commit with every observed
	// registration update and manifest change. Body reads are outside the guard.
	s.mu.Lock()
	defer s.mu.Unlock()
	current, worker, code := s.authenticate(r)
	if code != "" {
		return eventReceipt{}, accepted, code
	}
	if worker != key {
		return eventReceipt{}, accepted, api.Unauthenticated
	}
	record := current.Connections[key.connection]
	if !slices.Contains(record.Grants.EventTypes, event.kind) || !slices.Contains(s.manifests[key].EventTypes, event.kind) {
		return eventReceipt{}, accepted, api.Forbidden
	}
	if event.bytes > record.Limits.EventBytes {
		return eventReceipt{}, accepted, api.PayloadTooLarge
	}
	ctx := r.Context()
	pending := record.Limits.PendingEvents
	// Local policy reserves room for another thread whenever the account
	// ceiling allows it. The v1 wire limit remains the account ceiling.
	limits := workLimits{pending: pending, session: pending/2 + pending%2, replies: record.Limits.PendingJobs}
	receipt, result, err := s.intake.ledger.accept(ctx, integrationReceiptKey(worker.connection, id), event.canonical, limits,
		func() (workBinding, error) { return s.intake.routeEvent(ctx, current, worker, event) })
	switch {
	case err == nil:
		return receipt, result, ""
	case errors.Is(err, errRouteNotAllowed):
		return receipt, result, api.RouteNotAllowed
	case errors.Is(err, errAmbiguousRoute):
		return receipt, result, api.AmbiguousRoute
	case errors.Is(err, errInvalidEvent):
		return receipt, result, api.InvalidInput
	default:
		return receipt, result, api.Unavailable
	}
}

func integrationReceiptKey(connection, event string) receiptKey {
	return receiptKey{scope: "integration:" + connection, event: event}
}

func (s *service) eventAvailable(w http.ResponseWriter, id string) bool {
	if !identifier.MatchString(id) {
		writeProblem(w, api.InvalidInput)
		return false
	}
	if s.intake.ledger == nil {
		writeProblem(w, api.Unavailable)
		return false
	}
	return true
}

func writeEventReceipt(w http.ResponseWriter, status int, rec eventReceipt) {
	writeJSON(w, status, "application/json", api.ConnectorWorkerReceipt{
		EventId: rec.ID, Status: api.ConnectorWorkerReceiptStatus(rec.Status),
		RunId: receiptField(rec.Run), ErrorCode: receiptField(rec.Code), JobId: receiptField(rec.Job),
	})
}

func receiptField(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func (i Intake) routeEvent(ctx context.Context, current *snapshot, worker workerKey, event decodedEvent) (workBinding, error) {
	if i.policy.Resolve == nil || i.policy.CheckSession == nil {
		return workBinding{}, errRouteNotAllowed
	}
	var selected workBinding
	var perSender bool
	for id, candidate := range current.Routes {
		if !candidate.Enabled || candidate.Connection != worker.connection || candidate.Event != event.kind || !event.matches(candidate) {
			continue
		}
		agent, ward, eligible := i.policy.Resolve(ctx, candidate.Agent)
		if !eligible {
			continue
		}
		if selected.Route != "" {
			return workBinding{}, errAmbiguousRoute
		}
		perSender = candidate.Session == "per_sender"
		selected = workBinding{Route: id, Revision: candidate.Revision, Generation: worker.generation,
			Agent: agent, Ward: ward, Consent: current.Connections[worker.connection].oAuthEpoch, ConsentExpires: current.Connections[worker.connection].oAuthExpires, Reply: candidate.Reply == "same_origin",
			Retention: current.Connections[worker.connection].Limits.RetentionSeconds}
	}
	if selected.Route == "" {
		return workBinding{}, errRouteNotAllowed
	}
	if perSender && event.source["sender_id"] == "" {
		return workBinding{}, errInvalidEvent
	}
	selected.Session = event.sessionID(worker.connection, selected, perSender)
	ok, err := i.policy.CheckSession(ctx, selected.Session, selected.Agent, selected.Ward)
	if err != nil {
		return workBinding{}, err
	}
	if !ok {
		return workBinding{}, errRouteNotAllowed
	}
	return selected, nil
}

func (event decodedEvent) matches(candidate route) bool {
	for name, value := range candidate.Match {
		if event.source[name] != value {
			return false
		}
	}
	return true
}

func (event decodedEvent) sessionID(connection string, binding workBinding, perSender bool) string {
	// Required source IDs cannot be empty, and optional empty values denote
	// absence. Include the event kind to separate message and resource origins.
	key := struct {
		Connection, Kind, Route, Scope, Conversation, Thread, ResourceKind, Resource, Sender string
		Revision                                                                             int
	}{
		Connection: connection, Kind: string(event.kind), Route: binding.Route, Revision: binding.Revision,
		Scope: event.source["scope_id"], Conversation: event.source["conversation_id"], Thread: event.source["thread_id"],
		ResourceKind: event.source["resource_kind"], Resource: event.resource,
	}
	if perSender {
		key.Sender = event.source["sender_id"]
	}
	raw, err := json.Marshal(key)
	if err != nil {
		// All fields are scalars. Keep a deterministic fallback if the shape changes.
		return ""
	}
	sum := sha256.Sum256(raw)
	return "research-connector-" + hex.EncodeToString(sum[:])
}
