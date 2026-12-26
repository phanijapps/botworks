package einohand

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"zbot/zh/domain"
)

// The verb table (plan.md §4) and einohand's own tool seam (design D5). A
// verb resolves to an INNER capability name and executes with THAT name, so
// PreToolUse/PostToolUse matchers, the allowlist, the local-only rule and
// the durable rows all see the capability, never the wire word "bash".

// builtin names are never offered under einohand (the owner's decision:
// the model runs `date`); the `karta_` prefix is the first engine's
// reserved namespace and never enters this inventory.
var builtins = map[string]bool{"clock.now": true, "echo": true}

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
}

func positional(field, usage string) func([]string) (map[string]any, error) {
	return func(args []string) (map[string]any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("%w: exactly one argument", ErrInvalidInput)
		}
		return map[string]any{field: args[0]}, nil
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
	"memory recall":           {"memory_recall", positional("query", "QUERY"), "QUERY"},
	"memory history":          {"memory_history", noArgs, ""},
	"knowledge about":         {"knowledge_about", positional("target", "TARGET"), "TARGET"},
	"knowledge find-entities": {"knowledge_find_entities", positional("prefix", "PREFIX"), "PREFIX"},
	"knowledge schema":        {"knowledge_schema", noArgs, ""},
}

// jsonOnly verbs: a JSON object is required; the words are ignored.
var jsonOnly = map[string]string{
	"memory remember": "memory_remember", "memory revise": "memory_revise", "knowledge connect": "knowledge_connect",
}

// laterVerbs name the grammar whose capability lands in a later change
// (plan.md §10): known, refused with the change that brings them.
var laterVerbs = map[string]string{
	"skill": "20", "mcp": "20", "ward": "20",
	"context":  "21",
	"delegate": "22", "session": "22", "post": "22", "repost": "22", "read-feed": "22", "grant-follow": "22", "pin": "22", "close": "22", "plan": "22",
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
	inner   string
	output  string
	err     string
	code    string
	started time.Time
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
	if cmd.Help {
		return helpForVerb(inv, cmd.Verb)
	}
	if cmd.Verb == "help" {
		verb := strings.Join(cmd.Args, " ")
		if cmd.JSON != "" || cmd.Task != "" || (len(cmd.Args) > 0 && printable(verb, 60) == "") {
			return refusalResult(ToolName, CodeInvalidInput, "`karta help` takes a verb, nothing else — run `karta help` or `karta help VERB`")
		}
		return helpForVerb(inv, verb)
	}
	verb := printable(cmd.Verb, 120)
	if spec, ok := verbTable[cmd.Verb]; ok {
		if cmd.JSON != "" {
			if len(cmd.Args) != 0 {
				return refusalResult(ToolName, CodeInvalidInput, fmt.Sprintf("`karta %s --json {…}` takes no positional words; received %d", verb, len(cmd.Args)))
			}
			return e.runInner(ctx, rc, inv, hooks, spec.inner, json.RawMessage(cmd.JSON), started)
		}
		args, err := spec.mapArg(cmd.Args)
		if err != nil {
			return refusalResult(ToolName, CodeInvalidInput, boundTo(err.Error(), 512))
		}
		return e.runInner(ctx, rc, inv, hooks, spec.inner, mustJSON(args), started)
	}
	if inner, ok := jsonOnly[cmd.Verb]; ok {
		if cmd.JSON == "" {
			return refusalResult(ToolName, CodeInvalidInput, fmt.Sprintf("`karta %s` takes --json {…}", verb))
		}
		return e.runInner(ctx, rc, inv, hooks, inner, json.RawMessage(cmd.JSON), started)
	}
	if change, ok := laterVerbs[firstWord(verb)]; ok {
		return refusalResult(ToolName, CodeNotAvailable, fmt.Sprintf("`karta %s` arrives in change %s", verb, change))
	}
	if verbFamilies[cmd.Verb] {
		return refusalResult(ToolName, CodeNotAvailable, fmt.Sprintf("`karta %s` needs a verb — run `karta help %s`", verb, verb))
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
	hookEvent := domain.HookEvent{Event: domain.HookPreToolUse, SessionID: rc.sessionID, ToolName: inner, ToolInput: toolInput(args)}
	if hooks != nil {
		d, err := hooks.Run(ctx, hookEvent)
		if err != nil {
			e.emitHookDecision(ctx, rc, hookEvent, domain.HookDecision{Action: domain.HookWarn, Reason: "hook runner error: " + boundTo(err.Error(), 512)})
			return toolResult{inner: inner, output: refusal(CodeToolFailed, "the pre-tool hook did not run: "+boundTo(err.Error(), 512)), err: CodeToolFailed, code: CodeToolFailed, started: started}
		}
		e.emitHookDecision(ctx, rc, hookEvent, d)
		if d.Action == domain.HookBlock {
			return refusalResult(inner, CodeDenied, "blocked by a pre-tool hook"+reasonSuffix(boundTo(d.Reason, 1024)))
		}
	}
	res := tool.Exec(ctx, string(args))
	result := toolResult{inner: inner, output: boundOutput(res.Output), started: started}
	switch {
	case res.Err != nil:
		result.err = boundTo(res.Err.Error(), maxEventError)
		if strings.TrimSpace(result.output) == "" {
			result.output = refusal(CodeToolFailed, boundTo(res.Err.Error(), 512))
		}
	case res.Failed:
		result.err = "tool operation did not succeed"
		if strings.TrimSpace(result.output) == "" {
			result.output = refusal(CodeToolFailed, "tool operation did not succeed")
		}
	}
	if hooks != nil {
		post := domain.HookEvent{Event: domain.HookPostToolUse, SessionID: rc.sessionID, ToolName: inner, ToolInput: toolInput(args),
			Payload: map[string]any{"output": boundTo(res.Output, hookReviewBytes), "failed": res.Failed || res.Err != nil, "error": boundTo(errText(res), 1024)}}
		d, err := hooks.Run(ctx, post)
		if err != nil {
			d = domain.HookDecision{Action: domain.HookWarn, Reason: "hook runner error: " + boundTo(err.Error(), 512)}
		}
		e.emitHookDecision(ctx, rc, domain.HookEvent{Event: domain.HookPostToolUse, ToolName: inner}, sanitisePost(d))
		if d.Action == domain.HookBlock {
			return refusalResult(inner, CodeDenied, "suppressed by a post-tool hook — tool result not approved")
		}
	}
	return result
}

// sanitisePost is what the person reads of a post-tool decision (the first
// engine never shows a post hook's own words).
func sanitisePost(d domain.HookDecision) domain.HookDecision {
	safe := d
	safe.Context = map[string]any{"result_saved_locally": true}
	switch {
	case d.Action == domain.HookBlock:
		safe.Reason = "tool result not approved"
	case d.Reason != "":
		safe.Reason = "tool review requires attention"
	}
	return safe
}

func errText(res domain.Result) string {
	if res.Err != nil {
		return res.Err.Error()
	}
	return ""
}

func reasonSuffix(reason string) string {
	if reason == "" {
		return ""
	}
	return " — " + reason
}

func toolInput(args json.RawMessage) map[string]any {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return map[string]any{}
	}
	return m
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

var unprintable = regexp.MustCompile(`[^\P{C}\t]+`)

// firstWord is a verb's family word ("" when there is none).
func firstWord(verb string) string {
	if f := strings.Fields(verb); len(f) > 0 {
		return f[0]
	}
	return ""
}

// printable bounds model-authored text that a refusal echoes (a verb, a
// name) and drops control characters.
func printable(s string, max int) string {
	return boundTo(strings.TrimSpace(unprintable.ReplaceAllString(s, " ")), max)
}
