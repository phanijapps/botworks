package connectorworker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	api "zbot/daemon/server/apigen/worker"
)

func (s *service) ClaimConnectorJob(w http.ResponseWriter, r *http.Request) {
	input, key, ok := readJobOperation[api.ConnectorWorkerClaim](s, w, r, "", false)
	if !ok {
		return
	}
	if !identifier.MatchString(input.ClaimId) || !input.Mode.Valid() {
		writeProblem(w, api.InvalidInput)
		return
	}
	s.withJobs(w, r, &key, false, func(ledger replyLedger, auth jobAuthority) (int, any, error) {
		job, err := ledger.claimJob(r.Context(), auth, input.ClaimId, string(input.Mode))
		if job == nil || err != nil {
			return http.StatusNoContent, nil, err
		}
		return http.StatusOK, claimedView(*job), nil
	})
}

func (s *service) GetConnectorJob(w http.ResponseWriter, r *http.Request, id api.ConnectorWorkerId) {
	s.withJobs(w, r, nil, false, func(ledger replyLedger, auth jobAuthority) (int, any, error) {
		if !identifier.MatchString(id) {
			return 0, nil, jobFault(api.InvalidInput)
		}
		view, err := ledger.lookupJob(r.Context(), auth.scope, id)
		if err == nil && view.invocation != "" && (auth.actionMatch == nil || !auth.actionMatch(replyJob{jobStatus: view})) {
			return 0, nil, jobMissing
		}
		return http.StatusOK, jobView(view), err
	})
}

func (s *service) BeginConnectorJob(w http.ResponseWriter, r *http.Request, id api.ConnectorWorkerId) {
	input, key, ok := readJobOperation[api.ConnectorWorkerLeaseProof](s, w, r, id, false)
	if !ok {
		return
	}
	proof := jobProof{input.Attempt, input.LeaseToken}
	if !validJobProof(proof) {
		writeProblem(w, api.InvalidInput)
		return
	}
	s.withJobs(w, r, &key, false, func(ledger replyLedger, auth jobAuthority) (int, any, error) {
		err := ledger.beginJob(r.Context(), auth, id, proof)
		return http.StatusOK, api.ConnectorWorkerBeginAck{JobId: id, Attempt: proof.attempt, Status: jobBegun}, err
	})
}

func (s *service) PutConnectorJobResult(w http.ResponseWriter, r *http.Request, id api.ConnectorWorkerId) {
	input, key, ok := readJobOperation[api.ConnectorWorkerResult](s, w, r, id, true)
	if !ok {
		return
	}
	report, valid := executionReport(input)
	if !valid {
		writeProblem(w, api.InvalidInput)
		return
	}
	s.commitReport(w, r, key, id, report)
}

func (s *service) PutConnectorJobReconciliation(w http.ResponseWriter, r *http.Request, id api.ConnectorWorkerId) {
	input, key, ok := readJobOperation[api.ConnectorWorkerReconciliation](s, w, r, id, false)
	if !ok {
		return
	}
	report, valid := reconciliationReport(input)
	if !valid {
		writeProblem(w, api.InvalidInput)
		return
	}
	s.commitReport(w, r, key, id, report)
}

func (s *service) commitReport(w http.ResponseWriter, r *http.Request, key workerKey, id string, report jobReport) {
	s.withJobs(w, r, &key, report.mode == executeMode, func(ledger replyLedger, auth jobAuthority) (int, any, error) {
		view, err := ledger.reportJob(r.Context(), auth, id, report)
		return http.StatusOK, jobView(view), err
	})
}

func readJobOperation[T any](s *service, w http.ResponseWriter, r *http.Request, id string, resultOnly bool) (input T, key workerKey, ok bool) {
	s.mu.Lock()
	_, key, _, authCode := s.authenticateMode(r, resultOnly)
	s.mu.Unlock()
	if authCode != "" {
		writeProblem(w, authCode)
		return input, key, false
	}
	if r.URL.Path != "/api/connectors/v1/jobs/claim" && !identifier.MatchString(id) {
		writeProblem(w, api.InvalidInput)
		return input, key, false
	}
	input, code := readJobJSON[T](w, r)
	if code != "" {
		writeProblem(w, code)
		return input, key, false
	}
	return input, key, true
}

func (s *service) withJobs(w http.ResponseWriter, r *http.Request, initial *workerKey, resultOnly bool,
	run func(replyLedger, jobAuthority) (int, any, error),
) {
	status, value, code := s.jobOperation(r, initial, resultOnly, run)
	switch {
	case code != "":
		writeProblem(w, code)
	case status == http.StatusNoContent:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
	default:
		writeJSON(w, status, "application/json", value)
	}
}

func (s *service) jobOperation(r *http.Request, initial *workerKey, resultOnly bool,
	run func(replyLedger, jobAuthority) (int, any, error),
) (int, any, api.ConnectorWorkerProblemCode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, key, draining, code := s.authenticateMode(r, resultOnly)
	if code != "" {
		return 0, nil, code
	}
	if initial != nil && *initial != key {
		return 0, nil, api.Unauthenticated
	}
	record := current.Connections[key.connection]
	ledger, ok := s.intake.ledger.(replyLedger)
	if !ok {
		return 0, nil, api.Unavailable
	}
	var release func()
	defer func() {
		if release != nil {
			release()
		}
	}()
	effective := intersect(s.manifests[key], connectionCapabilities(current, key.connection))
	status, value, err := run(ledger, jobAuthority{
		negotiated:  effective.Actions != nil,
		actionMatch: func(job replyJob) bool { return hasAction(effective, job.actionVersion) },
		actionReport: func(job replyJob, report jobReport) (string, string, json.RawMessage) {
			return s.actionDisposition(current, job, report)
		},
		grant:         canReply(record) && slices.Contains(s.manifests[key].JobKinds, api.Reply),
		operatorGrant: canReply(record),
		drain:         draining,
		holdSource: func(session string) error {
			if s.replyFence == nil {
				return nil
			}
			var acquired bool
			release, acquired = s.replyFence(session)
			if !acquired {
				return jobFault(api.Unavailable)
			}
			return nil
		},
		scope: integrationReceiptKey(key.connection, "").scope, owner: jobOwner(key),
		lease: time.Duration(record.Limits.LeaseSeconds) * time.Second,
		allow: func(job replyJob) (bool, error) {
			if job.action != nil {
				return s.allowAction(current, job), nil
			}
			return s.allowReply(r.Context(), current, job)
		},
	})
	var fault jobFault
	switch {
	case err == nil:
		return status, value, ""
	case errors.As(err, &fault):
		return 0, nil, api.ConnectorWorkerProblemCode(fault)
	default:
		return 0, nil, api.Unavailable
	}
}

func claimedView(claim claimedJob) api.ConnectorWorkerClaimedJob {
	job := claim.job
	lease := api.ConnectorWorkerLease{Attempt: claim.lease.attempt, Mode: api.ConnectorWorkerLeaseMode(claim.lease.mode),
		LeaseToken: claim.lease.token, LeaseExpiresAt: time.UnixMilli(claim.lease.expires).UTC()}
	if job.action != nil {
		return api.ConnectorWorkerClaimedJob{JobId: job.ID, IdempotencyKey: job.ID, InvocationId: &job.invocation, Kind: api.Action,
			Lease: lease, Payload: api.ConnectorWorkerClaimedJob_Payload{Action: &api.ConnectorWorkerActionPayload{
				Operation: job.action.Definition.Operation, Scope: job.action.Scope, Input: job.actionInput,
				Deadline: time.UnixMilli(job.action.Deadline).UTC(),
			}}}
	}
	target := job.payload.Target
	var executionAttempt *int
	if claim.lease.mode == reconcileMode {
		executionAttempt = &claim.job.executionAttempt
	}
	return api.ConnectorWorkerClaimedJob{ExecutionAttempt: executionAttempt, JobId: claim.job.ID, IdempotencyKey: claim.job.ID, OriginEventId: &claim.job.Origin, Kind: "reply",
		Lease: lease,
		Payload: api.ConnectorWorkerClaimedJob_Payload{Text: &claim.job.payload.Text, Target: &api.ConnectorWorkerReplyTarget{
			ScopeId: target.Scope, ConversationId: target.Conversation, ThreadId: target.Thread, ReplyToMessageId: target.Message,
		}}}
}

func jobView(job jobStatus) api.ConnectorWorkerJobStatus {
	if job.invocation != "" {
		return api.ConnectorWorkerJobStatus{JobId: job.ID, Kind: api.Action, InvocationId: &job.invocation,
			Status: api.ConnectorWorkerJobStatusStatus(job.Status), ErrorCode: receiptField(job.actionError)}
	}
	return api.ConnectorWorkerJobStatus{JobId: job.ID, Kind: "reply", OriginEventId: &job.Origin,
		Status: api.ConnectorWorkerJobStatusStatus(job.Status), ProviderReceiptId: receiptField(job.Receipt)}
}

func digestReport(value any) string {
	// Generated report objects contain scalars and scalar pointers only.
	raw, _ := json.Marshal(value)
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}
