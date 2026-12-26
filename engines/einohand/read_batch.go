package einohand

import (
	"context"
	"time"

	"zbot/engine/einohand/lib/hooks"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/shellroute"
	"zbot/zh/domain"
)

// The authenticated inner tool, not its name or shell text, owns the
// guarantee. Keep the strict parser, the admitted inventory, and the
// normal inner dispatch and hook event paths.
type preparedRead struct {
	def domain.Def
	run func(context.Context) domain.Result
}

func (r preparedRead) Def() domain.Def                                  { return r.def }
func (r preparedRead) Exec(ctx context.Context, _ string) domain.Result { return r.run(ctx) }

// pinReadHooks ensures a registry reload cannot introduce a stateful hook
// halfway through a read. Unknown runners and active tool hooks serialize.
func pinReadHooks(runner domain.HookRunner) (domain.HookRunner, bool) {
	if runner == nil {
		return nil, true
	}
	r, ok := runner.(*hooks.Runner)
	if !ok || r == nil || r.Snapshot == nil {
		return nil, false
	}
	snap := r.Snapshot()
	for _, spec := range snap.Hooks {
		if spec.Event == domain.HookPreToolUse || spec.Event == domain.HookPostToolUse {
			return nil, false
		}
	}
	return &hooks.Runner{Snapshot: func() registry.Snapshot { return snap }}, true
}

func (e *Engine) prepareBashRead(rc runScope, inv []domain.Tool, runner domain.HookRunner, name, raw string) func(context.Context) toolResult {
	if !shellroute.Offered(name) {
		return nil
	}
	args, err := parseBashArgs(raw)
	if err != nil || !Mediated(args.Command) {
		return nil
	}
	cmd, err := Parse(args.Command)
	if err != nil || cmd.Help || cmd.HasTask || cmd.JSON != "" {
		return nil
	}
	switch cmd.Verb {
	case "agent list", "agent show", "attachment list":
	default:
		return nil
	}
	spec := verbTable[cmd.Verb]
	input, err := spec.mapArg(cmd.Args)
	if err != nil {
		return nil
	}
	payload := mustJSON(input)
	for _, t := range inv {
		def := t.Def()
		if def.Name != spec.inner {
			continue
		}
		reader, ok := t.(domain.IndependentReader)
		if !ok {
			return nil
		}
		pinned, ok := pinReadHooks(runner)
		if !ok {
			return nil
		}
		run := reader.PrepareRead(string(payload))
		if run == nil {
			return nil
		}
		return func(ctx context.Context) toolResult {
			if args.TimeoutS != nil {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, time.Duration(*args.TimeoutS)*time.Second)
				defer cancel()
			}
			callRC := rc
			if scope, ok := domain.RunScopeFrom(ctx); ok && callRC.execID == "" && scope.SessionID == callRC.sessionID {
				callRC.execID = scope.ExecutionID
			}
			start := time.Now()
			result := e.execInner(ctx, callRC, inv, pinned, spec.inner, preparedRead{def: def, run: run}, payload, start)
			result.started, result.finished = start, time.Now()
			return result
		}
	}
	return nil
}
