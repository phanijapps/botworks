package einohand

// Delegation runner adapter & answer paging (40a, 40b) over einohand/delegation.

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"

	handdel "zbot/engine/einohand/delegation"
	"zbot/zh/domain"
)

func withCallID(ctx context.Context, id string) context.Context { return handdel.WithCallID(ctx, id) }

// delegationRunner adapts *delegator to handdel.Runner.
type delegationRunner struct{ d *delegator }

func (r delegationRunner) Start(ctx context.Context, agent, task, callID string) domain.Result {
	return r.d.start(ctx, agent, task, callID)
}
func (r delegationRunner) Wait(ctx context.Context, id string, timeout time.Duration) domain.Result {
	return r.d.wait(ctx, id, timeout)
}
func (r delegationRunner) Status(id string) domain.Result { return r.d.status(id) }
func (r delegationRunner) Cancel(ctx context.Context, id string) domain.Result {
	return r.d.cancel(ctx, id)
}
func (r delegationRunner) Read(id string, offset int) domain.Result { return r.d.read(id, offset) }

// readPageSize is one page of a child's answer (`karta delegate read`).
var readPageSize = 4 << 10

// read pages a child's answer: this run's child, or a child of this
// session an earlier run started — never one of another session.
func (d *delegator) read(id string, offset int) domain.Result {
	sessionID := d.parent.sessionID
	if c, ok := d.own(id); ok && c.getState() == "running" {
		return c.progress("still running — its answer lands when it completes")
	}
	child, ok, err := d.e.deps.Store.ChildExecution(sessionID, id)
	if err != nil {
		return refusalText(CodeToolFailed, "the child could not be read: "+boundTo(err.Error(), 512))
	}
	if !ok {
		return refusalText(CodeInvalidInput, fmt.Sprintf("no child %q in this session — `karta delegate run --agent NAME -- TASK` starts one", id))
	}
	if child.Status == "running" {
		return domain.Result{Output: fmt.Sprintf("%s %s: running (another run of this session started it) — its answer lands when it completes", id, child.Agent)}
	}
	if child.Status != "completed" {
		return domain.Result{Output: fmt.Sprintf("%s %s %s%s — no answer to read", id, child.Agent, child.Status, reasonSuffix(child.Error))}
	}
	answer, err := d.e.deps.Store.ChildAnswer(sessionID, id)
	if err != nil {
		return refusalText(CodeToolFailed, "the child's answer could not be read: "+boundTo(err.Error(), 512))
	}
	return pagedAnswer(id, answer, offset)
}

func pagedAnswer(id, answer string, offset int) domain.Result {
	if offset < 0 {
		offset = 0
	}
	if backed := runeStart(answer, offset); offset-backed < utf8.UTFMax {
		offset = backed
	}
	total := len(answer)
	if total == 0 {
		return domain.Result{Output: fmt.Sprintf("[delegate read %s bytes 0–0 of 0] (the agent wrote no final answer)", id)}
	}
	if offset >= total {
		return domain.Result{Output: fmt.Sprintf("[delegate read %s bytes %d–%d of %d] (the end — nothing more to read)", id, total, total, total)}
	}
	end := runeStart(answer, min(offset+readPageSize, total))
	if end <= offset {
		end = min(offset+readPageSize, total)
	}
	header := fmt.Sprintf("[delegate read %s bytes %d–%d of %d]", id, offset, end, total)
	if end < total {
		header += fmt.Sprintf(" (next: karta delegate read %s --offset %d)", id, end)
	} else {
		header += " (the end of the answer)"
	}
	return domain.Result{Output: header + "\n" + answer[offset:end]}
}

func answerHead(id, answer string) string {
	if len(answer) <= maxChildAnswer {
		return answer
	}
	head := answer[:runeStart(answer, maxChildAnswer)]
	return fmt.Sprintf("%s\n\n[the first %d of %d bytes — `karta delegate read %s --offset %d` for the rest]", head, len(head), len(answer), id, len(head))
}
