package domain

import (
	"context"
	"time"
)

// Run scope and run bridge (20): the two things a tool needs to know about
// the run that called it, carried on the call's context — stdlib only, no
// socket code in the kernel. The engine sets them before a `shell` call; the
// product's shell tool reads them to pick the working directory and to put
// the `karta` shim on the script's PATH.

// RunScope is the calling run's identity.
type RunScope struct {
	SessionID   string
	ExecutionID string
	Agent       string
	// Realm is the memory realm the run's memory tool calls write to and
	// may read (R1): a ward's, or the user's for chat. The memory tool
	// plane reads it from the context; a scope is never the agent's to
	// choose.
	Realm MemoryRealm
}

type runScopeKey struct{}

// WithRunScope puts the run's identity on the context.
func WithRunScope(ctx context.Context, s RunScope) context.Context {
	return context.WithValue(ctx, runScopeKey{}, s)
}

// RunScopeFrom reads the run's identity; ok is false outside a run.
func RunScopeFrom(ctx context.Context) (RunScope, bool) {
	s, ok := ctx.Value(runScopeKey{}).(RunScope)
	return s, ok
}

// RunBridge is the run's `karta` bridge: the Unix socket a script's `karta`
// calls go to (the engine listens; the product's client mode dials).
type RunBridge struct {
	Socket string
	StepID string // binds step-scoped bridge operations to the originating shell call
}

type runBridgeKey struct{}

// WithRunBridge puts the bridge's socket on the context.
func WithRunBridge(ctx context.Context, b RunBridge) context.Context {
	return context.WithValue(ctx, runBridgeKey{}, b)
}

// RunBridgeFrom reads the bridge; ok is false when the run has none.
func RunBridgeFrom(ctx context.Context) (RunBridge, bool) {
	b, ok := ctx.Value(runBridgeKey{}).(RunBridge)
	return b, ok
}

type workDirKey struct{}

// WithWorkDir binds an explicit local working directory for a run (used when
// an agent definition owns its own folder outside ~/.zbot). The shell tool
// runs in this directory while keeping the `karta` shim in the session's run
// directory so user folders stay clean.
func WithWorkDir(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, workDirKey{}, dir)
}

// WorkDirFrom reads the explicit run working directory, if one was bound.
func WorkDirFrom(ctx context.Context) (string, bool) {
	d, ok := ctx.Value(workDirKey{}).(string)
	return d, ok && d != ""
}

// WithShellRuntime selects the detected interpreter for an inner shell call.
// The product admits it against the same startup routes as the engine.
func WithShellRuntime(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, shellRuntimeKey{}, name)
}

type shellRuntimeKey struct{}

type shellProgressKey struct{}

// WithShellProgress carries a host-only elapsed-time observer for one tool call.
func WithShellProgress(ctx context.Context, notify func(context.Context, time.Duration)) context.Context {
	return context.WithValue(ctx, shellProgressKey{}, notify)
}

// ShellProgressFrom returns the observer when this command has a timeline.
func ShellProgressFrom(ctx context.Context) func(context.Context, time.Duration) {
	notify, _ := ctx.Value(shellProgressKey{}).(func(context.Context, time.Duration))
	return notify
}

// ShellRuntimeFrom returns the model-facing shell name, or empty for legacy calls.
func ShellRuntimeFrom(ctx context.Context) string {
	name, _ := ctx.Value(shellRuntimeKey{}).(string)
	return name
}
