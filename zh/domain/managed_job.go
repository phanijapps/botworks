package domain

import (
	"context"
	"errors"
)

// ManagedJob is the public, bounded process snapshot. OutputBytes is a
// counter of observed bytes, not an estimate of the work remaining.
type ManagedJob struct {
	ID          string `json:"id"`
	ExecutionID string `json:"execution_id"`
	Status      string `json:"status"`
	Sequence    int64  `json:"sequence"`
	ElapsedMS   int64  `json:"elapsed_ms"`
	OutputBytes int64  `json:"output_bytes"`
}

// Job statuses distinguish a cancellation request from a joined exit.
const (
	JobAccepted    = "accepted"
	JobRunning     = "running"
	JobCancelling  = "cancelling"
	JobSucceeded   = "succeeded"
	JobFailed      = "failed"
	JobCancelled   = "cancelled"
	JobTimedOut    = "timed_out"
	JobInterrupted = "interrupted"
)

// Terminal reports whether the process outcome has settled.
func (j ManagedJob) Terminal() bool {
	switch j.Status {
	case JobSucceeded, JobFailed, JobCancelled, JobTimedOut, JobInterrupted:
		return true
	}
	return false
}

// ErrJobUnavailable deliberately covers both missing and unauthorized jobs.
var ErrJobUnavailable = errors.New("managed job unavailable")

// ManagedJobs is the session owner's control seam. It never exposes a
// command, process identifier, output body or the agent's invocation key.
type ManagedJobs interface {
	ManagedJob(sessionID, jobID string, cancel bool) (ManagedJob, error)
}

// ManagedProcess binds an approved job to the product's existing shell
// controls. The product owns the process and joins it before returning.
type ManagedProcess interface {
	Start(context.Context, func() error) error
	Started() error
	Progress(outputBytes int64)
	Waited(error, error)
}

type managedProcessKey struct{}

// WithManagedProcess is set only on an authorized job's shell context.
func WithManagedProcess(ctx context.Context, job ManagedProcess) context.Context {
	return context.WithValue(ctx, managedProcessKey{}, job)
}

// ManagedProcessFrom returns nil for ordinary foreground commands.
func ManagedProcessFrom(ctx context.Context) ManagedProcess {
	job, _ := ctx.Value(managedProcessKey{}).(ManagedProcess)
	return job
}
