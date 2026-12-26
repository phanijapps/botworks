package einohand

import (
	"context"
	"errors"
	"log"
	"os"
	"strings"

	"zbot/engine/einohand/bashtool"
	"zbot/engine/einohand/lib/shellroute"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// CommandToolOptions is what a plane hands the command tool: the
// capabilities it may dispatch to (already guarded by the plane), the hook
// runner, the store and bus for durable-first hook decisions, and the
// session the decisions belong to. Description overrides the tool's
// description — a plane whose verbs differ from research's says so.
type CommandToolOptions struct {
	Artifacts   domain.ArtifactPublisher
	WardHost    func(string) domain.WardHost
	Tools       domain.Provider
	Hooks       domain.HookRunner
	Store       *store.Store
	Bus         *eventbus.Bus
	SessionID   string
	Description string
	// RunDir is the chat session's run directory (20): where its shell
	// works when no ward is entered. nil = the product's host policy alone.
	RunDir func(sessionID string) string
	// AttachmentHome pins the daemon home for exchange-local files.
	AttachmentHome os.FileInfo
}

// NewCommandTool returns einohand's model-facing surface as one tool any
// plane can mount (24: the chat exchange on the one engine): `bash`,
// FreeHand's schema; a `karta …` command is parsed once and dispatched to
// the plane's capability under its INNER name through the same seam the
// engine uses — hooks match the inner name — and the result names it
// (Result.ExecutedAs) so the plane records what ran, not the wire word.
func NewCommandTool(opts CommandToolOptions) domain.Tool {
	e := New(Deps{Store: opts.Store, Bus: opts.Bus, Hooks: opts.Hooks, Artifacts: opts.Artifacts, WardHost: opts.WardHost, AttachmentHome: opts.AttachmentHome})
	var dir string
	if opts.RunDir != nil {
		dir = opts.RunDir(opts.SessionID)
	}
	return &commandTool{name: shellroute.Names()[0], e: e, opts: opts, files: &chatFiles{store: opts.Store, session: opts.SessionID, dir: dir, home: opts.AttachmentHome}}
}

// NewCommandTools registers each available interpreter over the same
// exchange facade, sharing attachment ownership and capability authority.
func NewCommandTools(opts CommandToolOptions) []domain.Tool {
	base := NewCommandTool(opts).(*commandTool)
	tools := []domain.Tool{base}
	for _, name := range shellroute.Names()[1:] {
		copy := *base
		copy.name = name
		tools = append(tools, &copy)
	}
	return tools
}

type commandTool struct {
	name  string
	e     *Engine
	opts  CommandToolOptions
	files *chatFiles
}

// CloseAttachments removes the exchange's disposable file copies.
func (c *commandTool) CloseAttachments() { c.files.close() }

func (c *commandTool) Def() domain.Def {
	desc := c.opts.Description
	if desc == "" {
		desc = bashtool.DescriptionFor(c.name)
	} else if c.name == shellroute.PowerShell {
		desc = strings.ReplaceAll(desc, "bash command (bash -lc)", "native PowerShell command")
	}
	if c.opts.Artifacts != nil && c.opts.Artifacts.Enabled() {
		desc += " To publish a generated file run karta artifact publish PATH --json {\"title\":\"Title\"} as a separate command."
	}
	return domain.Def{Name: c.name, Description: desc, ParamsJSON: bashtool.SchemaFor(c.name)}
}

// PrepareRead admits only the explicitly independent operations of the
// resolved command facade. The session identity is checked at execution.
func (c *commandTool) PrepareRead(argsJSON string) func(context.Context) domain.Result {
	inv := inventory(append(toolList(c.opts.Tools), c.files.tools()...), nil, false)
	rc := runScope{sessionID: c.opts.SessionID, agent: "root", losses: &lossLog{}}
	run := c.e.prepareBashRead(rc, inv, c.opts.Hooks, c.name, argsJSON)
	if run == nil {
		return nil
	}
	return func(ctx context.Context) domain.Result {
		scope, ok := domain.RunScopeFrom(ctx)
		if !ok || scope.SessionID != rc.sessionID {
			return domain.Result{Err: errors.New("command scope mismatch")}
		}
		return c.result(run(ctx), rc)
	}
}

func (c *commandTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	inv := inventory(append(toolList(c.opts.Tools), c.files.tools()...), nil, false)
	rc := runScope{artifactAllowed: true, sessionID: c.opts.SessionID, agent: "root", events: nil, losses: &lossLog{}}
	if scope, ok := domain.RunScopeFrom(ctx); ok && scope.SessionID == rc.sessionID {
		rc.execID = scope.ExecutionID
	}
	if c.opts.RunDir != nil {
		rc.rundir = c.opts.RunDir(c.opts.SessionID)
	}
	// the shell needs the session (its run directory when no ward is
	// entered); a chat exchange has no bridge, so `karta` is not reachable
	// from a script here — the description says so
	ctx = domain.WithRunScope(ctx, domain.RunScope{SessionID: c.opts.SessionID, ExecutionID: rc.execID, Agent: "root", Realm: domain.RealmUser}) // chat writes into the user's model (R1)
	res := c.e.resolveBash(domain.WithShellRuntime(ctx, c.name), rc, inv, c.opts.Hooks, argsJSON)
	if res.inner == ToolName {
		res.inner = c.name
	}
	return c.result(res, rc)
}

func (c *commandTool) result(res toolResult, rc runScope) domain.Result {
	// a plane has no run to fail on a lost durable write (the engine's
	// rule): the loss is said, never silent
	if n := rc.losses.count(); n > 0 {
		log.Printf("einohand: command tool: %d durable write(s) failed; first: %s", n, rc.losses.first())
	}
	if res.code != "" {
		// a refusal the model reads as text — the plane shows it as-is
		return domain.Result{Output: res.output, ExecutedAs: res.inner, Refusal: res.code, EvidenceIncomplete: res.partial}
	}
	res2 := domain.Result{Output: res.output, ExecutedAs: res.inner, Recovery: res.recovery, EvidenceIncomplete: res.partial}
	if res.err != "" {
		res2.Err = errors.New(res.err)
	}
	return res2
}
