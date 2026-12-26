package connectorworker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	api "zbot/daemon/server/apigen/worker"
)

const (
	executeMode   = "execute"
	reconcileMode = "reconcile"
	jobQueued     = "queued"
	jobLeased     = "leased"
	jobBegun      = "begun"
	jobSucceeded  = "succeeded"
	jobFailed     = "failed"
	jobUnknown    = "unknown"
	jobCancelled  = "cancelled"
)

type jobFault string

func (p jobFault) Error() string { return string(p) }

const (
	jobMissing    jobFault = "not_found"
	jobDenied     jobFault = "forbidden"
	claimExpired  jobFault = "claim_expired"
	jobConflict   jobFault = "idempotency_conflict"
	staleLease    jobFault = "stale_lease"
	claimPressure jobFault = "backpressure"
)

type replyTarget struct {
	Scope        *string `json:"scope_id,omitempty"`
	Conversation string  `json:"conversation_id"`
	Thread       *string `json:"thread_id,omitempty"`
	Message      string  `json:"reply_to_message_id"`
}

type replyPayload struct {
	Target replyTarget `json:"target"`
	Text   string      `json:"text"`
}

type jobStatus struct {
	actionVersion               api.ConnectorWorkerActionVersion
	ID, Origin, Status, Receipt string
	invocation, actionError     string
	actionResult                json.RawMessage
}

type replyJob struct {
	jobStatus
	action                                                   *actionBinding
	actionInput                                              json.RawMessage
	work                                                     pendingWork
	payload                                                  replyPayload
	attempt, executions, executionAttempt, budget, retention int
	evidenceKey                                              string
}

type jobLease struct {
	claim, owner, mode, token, acknowledgement string
	attempt                                    int
	expires, retained                          int64
}

type sequencedJob struct {
	seq int64
	job replyJob
}

type claimedJob struct {
	job   replyJob
	lease jobLease
}

type jobProof struct {
	attempt int
	token   string
}

type jobReport struct {
	proof                                    jobProof
	mode, outcome, receipt, evidence, digest string
	result                                   json.RawMessage
	detail                                   bool
}

type jobAuthority struct {
	scope, owner         string
	grant, operatorGrant bool
	actionMatch          func(replyJob) bool
	actionReport         func(replyJob, jobReport) (string, string, json.RawMessage)
	negotiated           bool
	drain                bool
	lease                time.Duration
	holdSource           func(string) error
	allow                func(replyJob) (bool, error)
}

type replyLedger interface {
	pendingReplies(context.Context, int64, int) ([]pendingWork, error)
	queueReply(context.Context, pendingWork, *replyPayload, int, string) error
	sweepJobs(context.Context) error
	unbegunJobs(context.Context, int64, int) ([]sequencedJob, error)
	cancelReply(context.Context, string, string) error
	lookupJob(context.Context, string, string) (jobStatus, error)
	claimJob(context.Context, jobAuthority, string, string) (*claimedJob, error)
	beginJob(context.Context, jobAuthority, string, jobProof) error
	reportJob(context.Context, jobAuthority, string, jobReport) (jobStatus, error)
}

func jobOwner(key workerKey) string {
	// Keep a stable principal per credential without storing the bearer or its registration verifier.
	sum := sha256.New()
	sum.Write([]byte("karta-connector-job-owner-v1\x00"))
	sum.Write([]byte(key.id))
	sum.Write([]byte{0})
	sum.Write(key.verifier[:])
	return hex.EncodeToString(sum.Sum(nil))
}

func terminalJob(status string) bool {
	return status == jobSucceeded || status == jobFailed || status == jobCancelled
}
