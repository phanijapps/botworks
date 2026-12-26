package connectorworker

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"reflect"
	"slices"
	"time"

	api "zbot/daemon/server/apigen/worker"
	"zbot/zh/domain"
)

const actionTimeout = 30 * time.Second

type actionRequest struct {
	Connection string                           `json:"connection"`
	Scope      string                           `json:"scope"`
	Operation  api.ConnectorWorkerActionVersion `json:"operation"`
	Input      json.RawMessage                  `json:"input"`
}

type actionBinding struct {
	Definition                   actionDefinition
	Connection, Scope, Execution string
	Invocation, Agent, RootAgent string
	Account, Consent, Digest     string
	Generation, Grant, RootGrant int
	Deadline                     int64
}

type actionStore interface {
	admitAction(context.Context, string, string, actionBinding, json.RawMessage, bool, int, int, int) error
	lookupJob(context.Context, string, string) (jobStatus, error)
	cancelAction(context.Context, string, string) error
}

type actionFailure string

func (e actionFailure) Error() string { return string(e) }

// InvokeAction accepts only the internal run bridge's authenticated principal.
func (m *Lifecycle) InvokeAction(ctx context.Context, call domain.ConnectorActionCall) (json.RawMessage, error) {
	if m == nil || m.worker == nil || m.worker.suspendAdmissions {
		return nil, actionFailure("action_unavailable")
	}
	return m.worker.invokeAction(ctx, call)
}

func (s *service) invokeAction(ctx context.Context, call domain.ConnectorActionCall) (json.RawMessage, error) {
	if call.Execution == "" || !identifier.MatchString(call.Invocation) || call.Agent == "" || call.RootAgent == "" {
		return nil, actionFailure("action_denied")
	}
	var request actionRequest
	if len(call.Request) > jobBodyLimit || !actionObject(call.Request) ||
		!checkFieldNames(call.Request, reflect.TypeFor[actionRequest]()) ||
		json.Unmarshal(call.Request, &request) != nil || !validActionVersion(request.Operation) ||
		!identifier.MatchString(request.Scope) || !identifier.MatchString(request.Connection) {
		return nil, actionFailure("invalid_input")
	}
	store, ok := s.intake.ledger.(actionStore)
	if !ok {
		return nil, actionFailure("action_unavailable")
	}
	id := "action-" + digestReport([2]string{call.Execution, call.Invocation})
	scope := integrationReceiptKey(request.Connection, "").scope
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	binding, err := s.admitAction(ctx, store, id, scope, call, request)
	if err != nil {
		return nil, err
	}
	defer s.releaseAction(ctx, store, scope, id)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		result, done, err := s.actionResult(ctx, store, scope, id, binding)
		if done || err != nil {
			return result, err
		}
		select {
		case <-ctx.Done():
			return nil, actionFailure("result_unavailable")
		case <-tick.C:
		}
	}
}

func (s *service) releaseAction(caller context.Context, store actionStore, scope, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	running := slices.DeleteFunc(s.activeActions[id], func(call context.Context) bool { return call == caller || call.Err() != nil })
	if len(running) == 0 {
		delete(s.activeActions, id)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(caller), time.Second)
		defer cancel()
		if err := store.cancelAction(ctx, scope, id); err != nil && !errors.Is(err, jobMissing) {
			log.Print("connector action cleanup could not cancel an unbegun job")
		}
		return
	}
	s.activeActions[id] = running
}

func (s *service) admitAction(ctx context.Context, store actionStore, id, scope string, call domain.ConnectorActionCall, request actionRequest) (actionBinding, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.current(ctx)
	if err != nil {
		return actionBinding{}, actionFailure("action_unavailable")
	}
	record := current.Connections[request.Connection]
	binding, allowed := resolveAction(current, request, call.Agent, call.RootAgent)
	if call.LocalOnly || !allowed {
		return actionBinding{}, actionFailure("action_denied")
	}
	input, valid := canonicalActionData(request.Input, binding.Definition.Input, binding.Definition.InputBytes)
	if !valid {
		return actionBinding{}, actionFailure("invalid_input")
	}
	binding.Execution, binding.Invocation = call.Execution, call.Invocation
	binding.Digest = digestReport(struct {
		Binding actionBinding
		Input   json.RawMessage
	}{binding, input})
	deadline, _ := ctx.Deadline()
	binding.Deadline = s.lifecycleNow() + time.Until(deadline).Milliseconds()
	ready := s.actionWorkerReady(current, request.Connection, request.Operation)
	if err := store.admitAction(ctx, id, scope, binding, input, ready, record.Limits.PendingJobs, record.Limits.MaxExecuteAttempts, record.Limits.RetentionSeconds); err != nil {
		var fault jobFault
		if errors.As(err, &fault) {
			return actionBinding{}, actionFailure(fault)
		}
		return actionBinding{}, actionFailure("action_unavailable")
	}
	if s.activeActions == nil {
		s.activeActions = make(map[string][]context.Context)
	}
	running := slices.DeleteFunc(s.activeActions[id], func(call context.Context) bool { return call.Err() != nil })
	s.activeActions[id] = append(running, ctx)
	return binding, nil
}

func (s *service) actionResult(ctx context.Context, store actionStore, scope, id string, binding actionBinding) (json.RawMessage, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return nil, true, actionFailure("result_unavailable")
	}
	current, err := s.current(ctx)
	if err != nil {
		return nil, true, actionFailure("action_unavailable")
	}
	if !pinnedAction(current, binding) {
		return nil, true, actionFailure("action_denied")
	}
	row, err := store.lookupJob(ctx, scope, id)
	if err != nil {
		return nil, true, actionFailure("result_unavailable")
	}
	if row.Status == jobSucceeded && len(row.actionResult) > 0 && ctx.Err() == nil {
		return row.actionResult, true, nil
	}
	if terminalJob(row.Status) {
		code := row.actionError
		if code == "" {
			code = "result_unavailable"
		}
		return nil, true, actionFailure(code)
	}
	return nil, false, nil
}

func (s *service) actionWorkerReady(current *snapshot, connection string, operation api.ConnectorWorkerActionVersion) bool {
	for key := range current.active {
		if key.connection == connection && hasAction(s.manifests[key], operation) {
			return true
		}
	}
	return false
}

func resolveAction(current *snapshot, req actionRequest, agent, root string) (actionBinding, bool) {
	record := current.Connections[req.Connection]
	if !record.Enabled || !slices.Contains(record.Grants.JobKinds, api.Action) {
		return actionBinding{}, false
	}
	defs := current.Definitions[current.Apps[record.App].Definition].Actions
	i := slices.IndexFunc(defs, func(item actionDefinition) bool { return item.Operation == req.Operation && item.Effect == "read" })
	if i == -1 {
		return actionBinding{}, false
	}
	find := func(who string) int {
		for _, entry := range record.ActionGrants {
			if entry.Agent == who && entry.Operation == req.Operation && entry.Scope == req.Scope {
				return entry.Revision
			}
		}
		return 0
	}
	grant, rootGrant := find(agent), find(root)
	return actionBinding{Definition: defs[i], Connection: req.Connection, Scope: req.Scope,
		Agent: agent, RootAgent: root, Generation: record.Generation, Account: record.ExpectedAccount,
		Consent: record.oAuthEpoch, Grant: grant, RootGrant: rootGrant}, grant > 0 && rootGrant > 0
}

func pinnedAction(current *snapshot, pinned actionBinding) bool {
	req := actionRequest{Connection: pinned.Connection, Operation: pinned.Definition.Operation, Scope: pinned.Scope}
	now, allowed := resolveAction(current, req, pinned.Agent, pinned.RootAgent)
	return allowed && now.Generation == pinned.Generation && now.Account == pinned.Account && now.Consent == pinned.Consent &&
		now.Grant == pinned.Grant && now.RootGrant == pinned.RootGrant &&
		digestReport(now.Definition) == digestReport(pinned.Definition)
}

func (s *service) allowAction(current *snapshot, job replyJob) bool {
	return s.lifecycleNow() < job.action.Deadline && pinnedAction(current, *job.action) &&
		slices.ContainsFunc(s.activeActions[job.ID], func(ctx context.Context) bool { return ctx.Err() == nil })
}

func (s *service) actionDisposition(current *snapshot, job replyJob, report jobReport) (string, string, json.RawMessage) {
	if !s.allowAction(current, job) {
		return jobFailed, "result_withheld", nil
	}
	if report.outcome != "succeeded" {
		return jobFailed, "result_unavailable", nil
	}
	def := job.action.Definition
	result, valid := canonicalActionData(report.result, def.Result, def.ResultBytes)
	if !valid || report.receipt != "" || report.detail {
		return jobFailed, "invalid_result", nil
	}
	return jobSucceeded, "", result
}

// ListActions projects the live agent and root grants through the same admission policy.
func (m *Lifecycle) ListActions(ctx context.Context, agent, root string) ([]domain.ConnectorActionOffer, error) {
	if m == nil || m.worker == nil || m.worker.suspendAdmissions {
		return nil, actionFailure("action_unavailable")
	}
	s := m.worker
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.current(ctx)
	if err != nil {
		return nil, actionFailure("action_unavailable")
	}
	out := []domain.ConnectorActionOffer{}
	for _, id := range slices.Sorted(maps.Keys(current.Connections)) {
		for _, grant := range current.Connections[id].ActionGrants {
			if grant.Agent != agent {
				continue
			}
			request := actionRequest{Connection: id, Scope: grant.Scope, Operation: grant.Operation}
			binding, allowed := resolveAction(current, request, agent, root)
			if !allowed || !s.actionWorkerReady(current, id, grant.Operation) {
				continue
			}
			out = append(out, domain.ConnectorActionOffer{Connection: id, Scope: grant.Scope, OperationName: grant.Operation.Name, OperationVersion: grant.Operation.Version, InputSchema: binding.Definition.Input})
		}
	}
	return out, nil
}
