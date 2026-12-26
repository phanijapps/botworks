package einohand

// The one path a bash call takes in a goal run (S6 moved it whole from
// goal_driver.go): one model tool call, parsed strictly, dispatched under
// its inner name.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"zbot/engine/einohand/lib/shellroute"
	"zbot/zh/domain"

	"github.com/cloudwego/eino/schema"
)

// executeCall is one model tool call: only `bash` exists; its arguments
// are parsed strictly; a mediated command goes to the seam under its inner
// name; anything else is a typed refusal the model can read. The result
// row is written BEFORE the frame (durable-first), then the frame.
func (e *Engine) executeCall(ctx context.Context, rc runScope, in driveInput, tc schema.ToolCall) toolResult {
	ctx = domain.NextTool(ctx)
	res := e.invokeCall(ctx, rc, in, tc)
	e.recordCall(ctx, rc, tc.ID, res)
	return res
}

func (e *Engine) invokeCall(ctx context.Context, rc runScope, in driveInput, tc schema.ToolCall) toolResult {
	started := time.Now()
	phase := domain.StartPhase(ctx, domain.ToolCall)
	var res toolResult
	switch name := boundTo(tc.Function.Name, maxToolName); {
	case !shellroute.Offered(name):
		res = refusalResult(name, CodeNotOffered, fmt.Sprintf("%q is not offered — available shell tools: %s", boundTo(name, 120), strings.Join(shellroute.Names(), ", ")))
	default:
		res = e.runBash(ctx, rc, in, tc)
		if res.inner == ToolName {
			res.inner = name
		}
	}
	phase.EndTool(ctx, res.err != "", len(res.output))
	res.started = started
	return res
}

func (e *Engine) recordCall(ctx context.Context, rc runScope, id string, res toolResult) {
	if res.inner == managedJobName {
		// Only the calling model receives the bounded result. Durable
		// history and tool telemetry carry no private data or control ID.
		res.output = "Managed job result returned to the calling execution."
		res.err = boundTo(res.err, 64)
	}
	if e.deps.Store != nil {
		rc.losses.add("tool row", func() error {
			save := domain.StartPhase(ctx, domain.Persistence)
			_, err := e.appendToolRow(rc, id, res.inner, res.output)
			save.End(err)
			return err
		}())
	}
	record := res
	if res.inner == connectorActionTool && res.err == "" {
		record.output = "Connector action result returned to the calling execution."
	}
	publication := domain.StartPhase(ctx, domain.ToolPublication)
	e.emitToolCall(ctx, rc, record)
	publication.End(nil)
}

// runBash parses the one tool's arguments and resolves the command.
func (e *Engine) runBash(ctx context.Context, rc runScope, in driveInput, tc schema.ToolCall) toolResult {
	return e.resolveBash(domain.WithShellRuntime(withCallID(ctx, tc.ID), tc.Function.Name), rc, in.tools, e.deps.Hooks, tc.Function.Arguments) // the call's id names a child it starts (40)
}

// resolveBash is the one path a bash call takes, for the engine's runs and
// for a plane's command tool: strict arguments, the first-token rule, one
// parse, the per-call timeout, then the dispatch under the inner name.
func (e *Engine) resolveBash(ctx context.Context, rc runScope, inv []domain.Tool, hooks domain.HookRunner, argsJSON string) toolResult {
	started := time.Now()
	prep := domain.StartPhase(ctx, domain.ToolPreparation)
	parse := domain.StartPhase(ctx, domain.ShellArguments)
	args, err := parseBashArgs(argsJSON)
	parse.End(err)
	prep.End(err)
	if err != nil {
		return refusalResult(ToolName, CodeInvalidInput, boundTo(err.Error(), 512))
	}
	route := domain.StartPhase(ctx, domain.ToolRouting)
	if !Mediated(args.Command) {
		// a plain command is the `shell` capability's call (20): the product's
		// ward shell, in the run's working directory — no ward required
		payload, _ := json.Marshal(map[string]any{"command": args.Command, "timeout_seconds": args.TimeoutS})
		route.End(nil)
		return e.runInner(ctx, rc, inv, hooks, ShellInner, payload, started)
	}
	cmd, err := Parse(args.Command)
	route.End(err)
	if err != nil {
		return refusalResult(ToolName, CodeInvalidInput, boundTo(err.Error(), 512))
	}
	if args.TimeoutS != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(*args.TimeoutS)*time.Second)
		defer cancel()
	}
	if cmd.Verb == "connector call" && !cmd.Help {
		rc.actionInvocation = newEventID()
	}
	result := e.dispatch(ctx, rc, inv, hooks, cmd, started)
	if rc.actionInvocation != "" {
		result.eventID = rc.actionInvocation
	}
	return result
}
