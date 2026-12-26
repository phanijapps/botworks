package delegation

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"zbot/engine/einohand/bashtool"
	"zbot/zh/domain"
)

// Runner is the engine-owned execution seam behind the five delegation verbs.
type Runner interface {
	Start(ctx context.Context, agent, task, callID string) domain.Result
	Wait(ctx context.Context, id string, timeout time.Duration) domain.Result
	Status(id string) domain.Result
	Cancel(ctx context.Context, id string) domain.Result
	Read(id string, offset int) domain.Result
}

// Tools returns the five delegation domain.Tools bound to r.
func Tools(r Runner) []domain.Tool {
	return []domain.Tool{
		&runTool{r: r},
		&waitTool{r: r},
		&statusTool{r: r},
		&cancelTool{r: r},
		&readTool{r: r},
	}
}

type callIDKey struct{}

// WithCallID attaches the triggering bash tool call ID onto ctx.
func WithCallID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, callIDKey{}, id)
}

// CallIDFrom reads the triggering bash tool call ID from ctx.
func CallIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(callIDKey{}).(string)
	return id
}

func refusal(code, text string) domain.Result {
	return domain.Result{Output: bashtool.Refusal(code, text)}
}

type runTool struct{ r Runner }

func (*runTool) Name() string { return RunName }

func (*runTool) Def() domain.Def {
	return domain.Def{
		Name:        RunName,
		Description: "Start a specialist agent on a self-contained task — a child run in this session with its own context; returns its id (`karta delegate wait ID` returns its answer)",
		ParamsJSON:  `{"type":"object","properties":{"agent":{"type":"string"},"task":{"type":"string"}},"required":["agent","task"]}`,
	}
}

func (t *runTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var a struct {
		Agent string `json:"agent"`
		Task  string `json:"task"`
	}
	if json.Unmarshal([]byte(argsJSON), &a) != nil {
		return refusal(bashtool.CodeInvalidInput, "`karta delegate run --agent NAME -- TASK` takes an agent and a task")
	}
	return t.r.Start(ctx, a.Agent, a.Task, CallIDFrom(ctx))
}

type waitTool struct{ r Runner }

func (*waitTool) Name() string { return WaitName }

func (*waitTool) Def() domain.Def {
	return domain.Def{
		Name:        WaitName,
		Description: "Wait for a child this run started and return its answer (`karta delegate wait ID [--timeout SECONDS]`)",
		ParamsJSON:  `{"type":"object","properties":{"id":{"type":"string"},"timeout_seconds":{"type":"integer"}},"required":["id"]}`,
	}
}

func (t *waitTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var a struct {
		ID            string `json:"id"`
		TimeoutSecond int    `json:"timeout_seconds"`
	}
	if json.Unmarshal([]byte(argsJSON), &a) != nil || strings.TrimSpace(a.ID) == "" {
		return refusal(bashtool.CodeInvalidInput, "`karta delegate wait ID [--timeout SECONDS]` takes the child's id")
	}
	secs := a.TimeoutSecond
	if secs <= 0 {
		secs = WaitDefaultSecs
	}
	if secs > WaitMaxSecs {
		secs = WaitMaxSecs
	}
	return t.r.Wait(ctx, strings.TrimSpace(a.ID), time.Duration(secs)*time.Second)
}

type statusTool struct{ r Runner }

func (*statusTool) Name() string { return StatusName }

func (*statusTool) Def() domain.Def {
	return domain.Def{
		Name:        StatusName,
		Description: "A child's state: running (its step) or how it ended",
		ParamsJSON:  `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`,
	}
}

func (t *statusTool) Exec(_ context.Context, argsJSON string) domain.Result {
	var a struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(argsJSON), &a) != nil || strings.TrimSpace(a.ID) == "" {
		return refusal(bashtool.CodeInvalidInput, "`karta delegate status ID` takes the child's id")
	}
	return t.r.Status(strings.TrimSpace(a.ID))
}

type cancelTool struct{ r Runner }

func (*cancelTool) Name() string { return CancelName }

func (*cancelTool) Def() domain.Def {
	return domain.Def{
		Name:        CancelName,
		Description: "End a child this run started (idempotent)",
		ParamsJSON:  `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`,
	}
}

func (t *cancelTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var a struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(argsJSON), &a) != nil || strings.TrimSpace(a.ID) == "" {
		return refusal(bashtool.CodeInvalidInput, "`karta delegate cancel ID` takes the child's id")
	}
	return t.r.Cancel(ctx, strings.TrimSpace(a.ID))
}

type readTool struct{ r Runner }

func (*readTool) Name() string { return ReadName }

func (*readTool) Def() domain.Def {
	return domain.Def{
		Name:        ReadName,
		Description: "Read a child's answer, one 4 KiB page at a time (`karta delegate read ID [--offset BYTES]`)",
		ParamsJSON:  `{"type":"object","properties":{"id":{"type":"string"},"offset":{"type":"integer"}},"required":["id"]}`,
	}
}

func (t *readTool) Exec(_ context.Context, argsJSON string) domain.Result {
	var a struct {
		ID     string `json:"id"`
		Offset int    `json:"offset"`
	}
	if json.Unmarshal([]byte(argsJSON), &a) != nil || strings.TrimSpace(a.ID) == "" || a.Offset < 0 {
		return refusal(bashtool.CodeInvalidInput, "`karta delegate read ID [--offset BYTES]` takes the child's id")
	}
	return t.r.Read(strings.TrimSpace(a.ID), a.Offset)
}
