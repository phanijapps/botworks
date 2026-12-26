package einohand

import (
	"fmt"
	"time"
)

// A run's state as another goroutine reads it (40): a delegator reports a
// child's progress and how it ended. drive is the only writer.

// runEnd is how a run ended, with its usage.
type runEnd struct {
	status, errText string
	in, out         int64
}

// progress is the one line a delegator says about a running child.
func (r *liveRun) progress(budget int, since time.Time) string {
	return fmt.Sprintf("step %d of %d · %d model call(s) · %s", r.step.Load(), budget, r.calls.Load(), time.Since(since).Round(time.Second))
}

// recordEnd is drive's last word on the run, before `done` closes.
func (r *liveRun) recordEnd(status, errText string, u *schemaUsage) {
	var in, out int64
	if u != nil {
		in, out = u.prompt, u.completion
	}
	r.endMu.Lock()
	r.end = runEnd{status: status, errText: errText, in: in, out: out}
	r.endMu.Unlock()
}

// endWith records an end for a run that never reached its loop.
func (r *liveRun) endWith(status, errText string) { r.recordEnd(status, errText, nil) }

func (r *liveRun) endState() runEnd {
	r.endMu.Lock()
	defer r.endMu.Unlock()
	return r.end
}

// close ends the run for whoever waits on it.
func (r *liveRun) close() { close(r.done) }
