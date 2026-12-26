package einohand

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	handdel "zbot/engine/einohand/delegation"
	"zbot/engine/einohand/lib/modelrouting"
	handmcp "zbot/engine/einohand/mcp"
	"zbot/zh/domain"
)

// The verb table (plan.md §4) and einohand's own tool seam (design D5). A
// verb resolves to an INNER capability name and executes with THAT name, so
// PreToolUse/PostToolUse matchers, the allowlist, the local-only rule and
// the durable rows all see the capability, never the wire word "bash".

// builtin names are never offered under einohand (the owner's decision:
// the model runs `date`); the `karta_` prefix is the first engine's
// reserved namespace and never enters this inventory.
var builtins = map[string]bool{"clock.now": true, "echo": true, managedJobName: true}

const reservedToolPrefix = "karta_"

// hookReview caps what a post-tool hook reads of a result (the first
// engine: 4 KiB).
const hookReviewBytes = 4 << 10

// positional mappers: verb → (inner name, how the words become arguments).
// Everything else takes `--json` and passes the object through unchanged.
type verbSpec struct {
	inner  string
	mapArg func(args []string) (map[string]any, error)
	// usage is the positional word a help text states ("QUERY"); empty =
	// no arguments.
	usage string
	// mergeField lets a verb take one positional word AND --json: the word
	// is merged into the object under this key (`ward write PATH --json
	// {"content":…}` → {"path":PATH,"content":…}); "" = --json takes no words.
	mergeField string
}

func positional(field, usage string) func([]string) (map[string]any, error) {
	return func(args []string) (map[string]any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("%w: exactly one argument", ErrInvalidInput)
		}
		return map[string]any{field: args[0]}, nil
	}
}

// twoPositional maps two words — a skill's name and a file's path — for
// the verb that reads one file of a skill.
func twoPositional(a, aUsage, b, bUsage string) func([]string) (map[string]any, error) {
	return func(args []string) (map[string]any, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("%w: exactly two arguments, %s and %s", ErrInvalidInput, aUsage, bUsage)
		}
		return map[string]any{a: args[0], b: args[1]}, nil
	}
}

// noArgs refuses words: a verb whose help says "none" means it.
func noArgs(args []string) (map[string]any, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("%w: takes no arguments", ErrInvalidInput)
	}
	return map[string]any{}, nil
}

var verbTable = map[string]verbSpec{
	"artifact publish":        {artifactToolName, positional("path", "PATH"), "PATH", "path"},
	"connector list":          {connectorListTool, noArgs, "", ""},
	"attachment list":         {"attachment_list", noArgs, "", ""},
	"attachment open":         {"attachment_open", positional("id", "ID"), "ID", ""},
	"memory recall":           {"memory_recall", positional("query", "QUERY"), "QUERY", ""},
	"memory history":          {"memory_history", noArgs, "", ""},
	"knowledge about":         {"knowledge_about", positional("target", "TARGET"), "TARGET", ""},
	"knowledge find-entities": {"knowledge_find_entities", positional("prefix", "PREFIX"), "PREFIX", ""},
	"knowledge schema":        {"knowledge_schema", noArgs, "", ""},
	"ward list":               {"wards", noArgs, "", ""},
	"ward ls":                 {"ward_list", positional("path", "PATH"), "PATH", ""},
	"ward use":                {"ward_use", positional("name", "NAME"), "NAME", ""},
	"ward create":             {"ward_create", positional("name", "NAME"), "NAME", "name"},
	"ward read":               {"read", positional("path", "PATH"), "PATH", ""},
	"ward write":              {"write", positional("path", "PATH"), "PATH", "path"},
	"skill list":              {SkillListName, noArgs, "", ""},
	"skill search":            {SkillSearchName, positional("query", "QUERY"), "QUERY", ""},
	"skill load":              {SkillLoadName, positional("name", "NAME"), "NAME", ""},
	"skill read":              {SkillReadName, twoPositional("name", "NAME", "path", "PATH"), "NAME PATH", ""},
	"agent list":              {AgentListName, noArgs, "", ""},
	"agent show":              {AgentShowName, positional("name", "NAME"), "NAME", ""},
}

// ShellInner is the inner capability a plain command runs as (20): the
// product's ward shell, dispatched like any verb — hooks under that name,
// the row and the frame carrying it.
const ShellInner = "shell"

// dynamicVerbs resolve their inner capability from the words: `mcp call
// SERVER TOOL` → the typed MCP tool mcp_<server>_<tool> when the run offers
// it (the daemon's live executor, 20).
var dynamicVerbs = map[string]func(cmd Command, inv []domain.Tool) (inner string, args json.RawMessage, err error){
	"mcp call": func(cmd Command, inv []domain.Tool) (string, json.RawMessage, error) {
		return handmcp.ResolveCall(inv, cmd.Args, cmd.JSON, ErrInvalidInput)
	},
}

func offered(inv []domain.Tool, inner string) bool {
	for _, t := range inv {
		if t.Def().Name == inner {
			return true
		}
	}
	return false
}

// jsonOnly verbs: a JSON object is required; the words are ignored.
var jsonOnly = map[string]string{
	"connector call":  connectorActionTool,
	"ui publish":      surfaceToolName,
	"job run":         managedJobName,
	"memory remember": "memory_remember", "memory revise": "memory_revise", "knowledge connect": "knowledge_connect",
}

// laterVerbs are the families this build does not offer (the context view
// and threads): known words, refused in the present tense — never a
// change number (20).
var laterVerbs = map[string]bool{
	"skill": true, "context": true, "plan": true, "goal": true, "status": true,
	"session": true, "post": true, "repost": true, "read-feed": true, "grant-follow": true, "pin": true, "close": true,
}

// inventory is what this run may execute: the provider's tools through the
// agent allowlist (nil = all; non-nil empty = none), never the builtins,
// never a reserved engine name, and never a shared-memory write under
// local-only.
func inventory(tools []domain.Tool, allow []string, localOnly bool) []domain.Tool {
	allowSet := map[string]bool{}
	for _, n := range allow {
		allowSet[n] = true
	}
	var out []domain.Tool
	for _, t := range tools {
		n := t.Def().Name
		if builtins[n] || strings.HasPrefix(n, reservedToolPrefix) || (localOnly && domain.SharedMemoryWriteTool(n)) {
			continue
		}
		if allow != nil && !allowSet[n] {
			continue
		}
		out = append(out, t)
	}
	return out
}

// toolResult is one call's outcome: what the model reads, the inner name
// on the record, the refusal code ("" for a real result), the error text.
type toolResult struct {
	recovery func() string
	partial  bool // presentation lost evidence needed to prove a stall
	inner    string
	output   string
	err      string
	code     string
	started  time.Time
	finished time.Time // read workers finish before ordered publication
	// eventID, when set, is the frame's id: the shell step's, so the calls
	// a script made nest under it (20).
	eventID string
}

// refusalResult is a typed refusal the model can read and the record can
// distinguish: `[code] text`, with the code as the frame's error.
func refusalResult(inner, code, text string) toolResult {
	return toolResult{inner: inner, output: refusal(code, text), err: code, code: code, started: time.Now()}
}

// dispatch resolves one mediated command and executes it on the seam.
// Invalid input is refused before anything resolves; a verb for a
// capability the run lacks is the typed not-offered refusal. It never
// emits: the caller writes the row, then the frame (durable-first).
func (e *Engine) dispatch(ctx context.Context, rc runScope, inv []domain.Tool, hooks domain.HookRunner, cmd Command, started time.Time) toolResult {
	inv = e.connectorInventory(rc, inv)
	if rc.artifactAllowed && e.deps.Artifacts != nil && e.deps.Artifacts.Enabled() {
		inv = append(append([]domain.Tool(nil), inv...), artifactCapability{engine: e, rc: rc})
	}
	if cmd.Help {
		return helpForVerb(inv, rc.delegator, cmd.Verb)
	}
	if cmd.Verb == "help" {
		verb := strings.Join(cmd.Args, " ")
		if cmd.JSON != "" || cmd.Task != "" || (len(cmd.Args) > 0 && printable(verb, 60) == "") {
			return refusalResult(ToolName, CodeInvalidInput, "`karta help` takes a verb, nothing else — run `karta help` or `karta help VERB`")
		}
		return helpForVerb(inv, rc.delegator, verb)
	}
	verb := printable(cmd.Verb, 120)
	if handdel.KnownVerb(cmd.Verb) {
		if rc.delegator == nil { // a run that may not delegate is told that, never the syntax
			return refusalResult(ToolName, CodeNotAvailable, "`karta "+verb+"` is not offered to this run — a research run may delegate; run `karta help`")
		}
		args, err := handdel.ParseVerb(handdel.CommandInput{Verb: cmd.Verb, Args: cmd.Args, JSON: cmd.JSON, Task: cmd.Task, HasTask: cmd.HasTask})
		if err != nil {
			return refusalResult(ToolName, CodeInvalidInput, boundTo(err.Error(), 512))
		}
		return e.runInner(ctx, rc, inv, hooks, strings.ReplaceAll(cmd.Verb, " ", "_"), mustJSON(args), started)
	}
	if spec, ok := verbTable[cmd.Verb]; ok {
		if cmd.JSON != "" {
			payload := json.RawMessage(cmd.JSON)
			switch {
			case len(cmd.Args) == 1 && spec.mergeField != "":
				// one positional word joins the object (`ward write PATH --json {…}`)
				var obj map[string]any
				if json.Unmarshal(payload, &obj) != nil || obj == nil {
					return refusalResult(ToolName, CodeInvalidInput, fmt.Sprintf("`karta %s --json {…}` takes one JSON object", verb))
				}
				obj[spec.mergeField] = cmd.Args[0]
				payload = mustJSON(obj)
			case len(cmd.Args) != 0:
				return refusalResult(ToolName, CodeInvalidInput, fmt.Sprintf("`karta %s --json {…}` takes no positional words; received %d", verb, len(cmd.Args)))
			}
			return e.runInner(ctx, rc, inv, hooks, spec.inner, payload, started)
		}
		args, err := spec.mapArg(cmd.Args)
		if err != nil {
			return refusalResult(ToolName, CodeInvalidInput, boundTo(err.Error(), 512))
		}
		return e.runInner(ctx, rc, inv, hooks, spec.inner, mustJSON(args), started)
	}
	if cmd.Verb == "connector call" {
		if e.deps.ConnectorAction == nil || !rc.connectorAllowed || rc.actionInvocation == "" || rc.execID == "" {
			return refusalResult(connectorActionTool, CodeNotOffered, "connector actions require an authorized active run")
		}
		if cmd.JSON == "" || len(cmd.Args) != 0 || cmd.HasTask {
			return refusalResult(connectorActionTool, CodeInvalidInput, "connector call takes one JSON object")
		}
		capability := connectorActionCapability{run: e.deps.ConnectorAction, call: domain.ConnectorActionCall{
			Execution: rc.execID, Invocation: rc.actionInvocation, Agent: rc.agent, RootAgent: rc.actionRoot(), LocalOnly: rc.localOnly,
		}}
		return e.execInner(ctx, rc, inv, hooks, connectorActionTool, capability, json.RawMessage(cmd.JSON), started)
	}
	if inner, ok := jsonOnly[cmd.Verb]; ok {
		if cmd.JSON == "" {
			return refusalResult(ToolName, CodeInvalidInput, fmt.Sprintf("`karta %s` takes --json {…}", verb))
		}
		return e.runInner(ctx, rc, inv, hooks, inner, json.RawMessage(cmd.JSON), started)
	}
	if resolve, ok := dynamicVerbs[cmd.Verb]; ok {
		inner, payload, err := resolve(cmd, inv)
		if err != nil {
			if errors.Is(err, handmcp.ErrNotOffered) {
				return refusalResult(ToolName, CodeNotOffered, boundTo(strings.TrimPrefix(err.Error(), handmcp.ErrNotOffered.Error()+": "), 512))
			}
			return refusalResult(ToolName, CodeInvalidInput, boundTo(err.Error(), 512))
		}
		return e.runInner(ctx, rc, inv, hooks, inner, payload, started)
	}
	if cmd.Verb == "mcp list" {
		if len(cmd.Args) != 0 || cmd.JSON != "" {
			return refusalResult(ToolName, CodeInvalidInput, "`karta mcp list` takes no arguments")
		}
		return toolResult{inner: ToolName, output: handmcp.ListText(inv), started: started}
	}
	if cmd.Verb == "mcp tools" {
		if len(cmd.Args) != 1 {
			return refusalResult(ToolName, CodeInvalidInput, "`karta mcp tools SERVER` takes exactly the server")
		}
		return toolResult{inner: ToolName, output: handmcp.ToolsText(inv, printable(cmd.Args[0], 60)), started: started}
	}
	if cmd.Verb == "mcp describe" {
		if len(cmd.Args) != 2 {
			return refusalResult(ToolName, CodeInvalidInput, "`karta mcp describe SERVER TOOL` takes exactly the server and the tool")
		}
		out, err := handmcp.DescribeText(inv, printable(cmd.Args[0], 60), printable(cmd.Args[1], 80))
		if err != nil {
			return refusalResult(ToolName, CodeNotOffered, boundTo(strings.TrimPrefix(err.Error(), handmcp.ErrNotOffered.Error()+": "), 512))
		}
		return toolResult{inner: ToolName, output: out, started: started}
	}
	if _, later := laterVerbs[firstWord(verb)]; later && len(verbLines(inv, firstWord(verb), rc.delegator)) == 0 {
		return refusalResult(ToolName, CodeNotAvailable, fmt.Sprintf("`karta %s` is not available in this build; run `karta help`", verb))
	}
	if verbFamilies[cmd.Verb] {
		return refusalResult(ToolName, CodeNotAvailable, fmt.Sprintf("`karta %s` needs a verb — run `karta help %s`", verb, verb))
	}
	if firstWord(verb) == "delegate" {
		return refusalResult(ToolName, CodeNotAvailable, fmt.Sprintf("`karta %s` is not a delegate verb — run `karta help delegate` (run, status, wait, cancel, read)", verb))
	}
	return refusalResult(ToolName, CodeNotAvailable, fmt.Sprintf("`karta %s` is not a Karta command; run `karta help`", verb))
}

// runInner executes one inner capability through the seam: hooks under the
// inner name (every decision emitted; a runner error is a visible warn and
// refuses the call), the live inventory as the allowlist, the typed result.
func (e *Engine) runInner(ctx context.Context, rc runScope, inv []domain.Tool, hooks domain.HookRunner, inner string, args json.RawMessage, started time.Time) toolResult {
	var tool domain.Tool
	for _, t := range inv {
		if t.Def().Name == inner {
			tool = t
			break
		}
	}
	if tool == nil {
		return refusalResult(ToolName, CodeNotOffered, fmt.Sprintf("`%s` is not offered to this run; run `karta help`", inner))
	}
	if (inner == "ward_use" || inner == "ward_create") && e.deps.WardHost != nil && e.deps.Store != nil {
		// the local-only policy, as the first engine and the chat plane apply
		// it: a run that did not start local-only may not enter a local-only
		// ward — the guard runs inside the hooks, around the tool (20)
		tool = modelrouting.NewWardGuard(tool, e.deps.WardHost(rc.sessionID), e.deps.Store, rc.sessionID, rc.localOnly, inner == "ward_create")
	}
	if inner == managedJobName {
		job, ok := tool.(jobTool)
		if !ok || rc.execID != job.scope.execID || rc.sessionID != job.scope.sessionID || handdel.CallIDFrom(ctx) == "" {
			return refusalResult(inner, CodeNotOffered, "Use a separate direct job call in an authorized root run.")
		}
		result := job.Exec(ctx, string(args))
		res := toolResult{inner: inner, output: boundOutput(result.Output), started: started, partial: result.EvidenceIncomplete, recovery: result.Recovery}
		if result.Err != nil || result.Failed {
			res.code = typedRefusalCode(res.output)
			res.err = CodeToolFailed
			if res.code != "" {
				res.err = res.code
			}
		}
		return res
	}
	if inner == ShellInner {
		// the shell step: the run's bridge opens (lazily), its id becomes
		// the step's frame id, and the call's context tells the shell tool
		// which run, optional agent folder, and socket (20)
		sctx := domain.WithRunScope(ctx, domain.RunScope{SessionID: rc.sessionID, ExecutionID: rc.execID, Agent: rc.agent, Realm: domain.RealmForWard(rc.ward)})
		sctx = domain.WithShellProgress(sctx, func(waitCtx context.Context, elapsed time.Duration) {
			e.emit(waitCtx, rc, domain.EventAgentStep, fmt.Sprintf("shell: waiting for command completion after %s", elapsed.Round(time.Second)))
		})
		if rc.workDir != "" {
			sctx = domain.WithWorkDir(sctx, rc.workDir)
		}
		if rc.events == nil {
			// a plane's call (Quick Chat): no run, no bridge, no shim — the
			// shell runs in the plane's working directory alone
			return e.execInner(sctx, rc, inv, hooks, inner, tool, args, started)
		}
		bridgeSetup := domain.StartPhase(ctx, domain.BridgeSetup)
		b, err := e.bridgeFor(ctx, rc, inv, hooks)
		bridgeSetup.End(err)
		if err != nil {
			return toolResult{inner: inner, output: refusal(CodeToolFailed, "the karta bridge did not start: "+boundTo(err.Error(), 512)), err: CodeToolFailed, code: CodeToolFailed, started: started}
		}
		step := newEventID()
		var shellPayload struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(args, &shellPayload) // resolveBash produced this payload.
		publishes := isSurfaceScript(shellPayload.Command)
		var publicationCtx context.Context
		cancelPublication := func() {}
		if publishes {
			publicationCtx, cancelPublication = context.WithCancel(sctx)
		}
		b.setStep(step, publicationCtx, domain.TurnFrom(ctx))
		sctx = domain.WithRunBridge(sctx, domain.RunBridge{Socket: b.sock, StepID: step})
		res := e.execInner(sctx, rc, inv, hooks, inner, tool, args, started)
		cancelPublication()
		receipt := b.finishStep(sctx, res.code == "" && res.err == "")
		if publishes && res.code == "" {
			// The ward shell echoes its original command. Keep only the
			// bounded publication receipt in the transcript and model history.
			res.recovery = nil
			res.output = "Surface publication script finished."
			if receipt != "" {
				res.output += " " + receipt
			} else {
				res.output += " No result card was staged. Check the command and try again."
			}
		}
		res.eventID = step
		return res
	}
	return e.execInner(ctx, rc, inv, hooks, inner, tool, args, started)
}

// execInner is the seam under an inner name: hooks before and after, the
// typed result (every hook decision emitted; a runner error is a visible
// warn and refuses the call).
func (e *Engine) execInner(ctx context.Context, rc runScope, inv []domain.Tool, hooks domain.HookRunner, inner string, tool domain.Tool, args json.RawMessage, started time.Time) toolResult {
	hookInput := toolInput(args)
	if name := domain.ShellRuntimeFrom(ctx); inner == ShellInner && hookInput != nil && name != "" {
		hookInput["interpreter"] = name
	}
	if inner == connectorActionTool {
		hookInput = nil
	}
	hookEvent := domain.HookEvent{Event: domain.HookPreToolUse, SessionID: rc.sessionID, ToolName: inner, ToolInput: hookInput}
	if hooks != nil {
		pre := domain.StartPhase(ctx, domain.PreToolHook)
		d, err := hooks.Run(ctx, hookEvent)
		pre.End(err)
		if err != nil {
			e.emitHookDecision(ctx, rc, hookEvent, domain.HookDecision{Action: domain.HookWarn, Reason: "hook runner error: " + boundTo(err.Error(), 512)})
			return toolResult{inner: inner, output: refusal(CodeToolFailed, "the pre-tool hook did not run: "+boundTo(err.Error(), 512)), err: CodeToolFailed, code: CodeToolFailed, started: started}
		}
		e.emitHookDecision(ctx, rc, hookEvent, d)
		if d.Action == domain.HookBlock {
			return refusalResult(inner, CodeDenied, "blocked by a pre-tool hook"+reasonSuffix(boundTo(d.Reason, 1024)))
		}
	}
	if ctx.Err() != nil {
		// the run ended between the pre-hook and the tool: nothing starts
		return toolResult{inner: inner, output: refusal(CodeToolFailed, "the run ended before the call ran"), err: CodeToolFailed, code: CodeToolFailed, started: started}
	}
	// Every tool call carries the run's identity (domain.RunScope): the
	// memory tool plane reads its session, execution, agent and — R1 — the
	// realm its writes land in.
	ctx = domain.WithRunScope(ctx, domain.RunScope{SessionID: rc.sessionID, ExecutionID: rc.execID, Agent: rc.agent, Realm: domain.RealmForWard(rc.ward)})
	res := tool.Exec(ctx, string(args))
	output := domain.StartPhase(ctx, domain.OutputHandling)
	result := toolResult{inner: inner, output: boundOutput(res.Output), started: started, recovery: res.Recovery, partial: res.EvidenceIncomplete || len(res.Output) > maxVisibleOutput || res.Recovery != nil}
	output.End(res.Err)
	switch {
	case res.Err != nil:
		result.err = boundTo(res.Err.Error(), maxEventError)
		result.partial = result.partial || len(res.Err.Error()) > maxEventError
		result.code = typedRefusalCode(result.output) // a capability's own typed refusal (`[code] text`) keeps its code — a script reads exit 3, not 1
		if strings.TrimSpace(result.output) == "" {
			result.output = refusal(CodeToolFailed, boundTo(res.Err.Error(), 512))
		}
	case res.Failed:
		result.err = "tool operation did not succeed"
		if strings.TrimSpace(result.output) == "" {
			result.output = refusal(CodeToolFailed, "tool operation did not succeed")
		}
	}
	if hooks != nil && ctx.Err() == nil { // no post-hook frame after the run ended
		output := boundTo(res.Output, hookReviewBytes)
		if inner == connectorActionTool {
			output = ""
		}
		post := domain.HookEvent{Event: domain.HookPostToolUse, SessionID: rc.sessionID, ToolName: inner, ToolInput: hookInput,
			Payload: map[string]any{"output": output, "failed": res.Failed || res.Err != nil, "error": boundTo(errText(res), 1024)}}
		after := domain.StartPhase(ctx, domain.PostToolHook)
		d, err := hooks.Run(ctx, post)
		after.End(err)
		if err != nil {
			d = domain.HookDecision{Action: domain.HookWarn, Reason: "hook runner error: " + boundTo(err.Error(), 512)}
		}
		e.emitHookDecision(ctx, rc, domain.HookEvent{Event: domain.HookPostToolUse, ToolName: inner}, sanitisePost(d))
		command, _ := hookInput["command"].(string)
		if d.Action == domain.HookBlock || (err != nil && (inner == surfaceToolName || inner == artifactToolName || (inner == ShellInner && isSurfaceScript(command)))) {
			return refusalResult(inner, CodeDenied, "suppressed by a post-tool hook — tool result not approved")
		}
		// A skill load is almost always longer than a hook is given to review,
		// and a decision on a prefix cannot authorize the unseen remainder
		// (the hooks reference's review limit). The registry's runner says
		// which hooks ran (Context["hooks"]); with none, the result continues,
		// and with any, or with a runner that cannot say, it is refused before
		// the body reaches chat (S1). Other capabilities are unchanged here.
		if (inner == SkillLoadName || inner == SkillReadName) && len(res.Output) > hookReviewBytes {
			ran, said := d.Context["hooks"].([]string)
			if !said || len(ran) > 0 {
				decision := domain.HookDecision{Action: domain.HookWarn, Reason: fmt.Sprintf("review-limit: the skill loaded is %d bytes, over the %d a post-tool hook reviews, so it was refused rather than returned unseen", len(res.Output), hookReviewBytes), Context: d.Context}
				e.emitHookDecision(ctx, rc, domain.HookEvent{Event: domain.HookPostToolUse, ToolName: inner}, decision)
				return refusalResult(inner, CodeDenied, "refused: the skill's instructions are longer than a post-tool hook may review, so no part of them is returned")
			}
		}
	}
	if (inner == surfaceToolName || inner == artifactToolName) && res.AfterApproval != nil {
		if ctx.Err() != nil {
			return refusalResult(inner, CodeCancelled, "run ended before the result could be staged")
		}
		if deferApproval, ok := ctx.Value(scriptSurfaceApprovalKey{}).(func(func() (string, error))); ok && inner == surfaceToolName {
			deferApproval(res.AfterApproval)
			result.output = "Result card prepared. Awaiting approval of the shell step."
			return result
		}
		output, err := res.AfterApproval()
		if err != nil {
			return refusalResult(inner, CodeToolFailed, "could not stage the result")
		}
		result.output = output
	}
	return result
}
