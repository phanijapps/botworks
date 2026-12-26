// The tool contract — what every shard's tools and the engine's dispatch
// name. Copied by reference when the harness was rebuilt (02); nothing
// here was copied ahead of a caller.

package domain

import (
	"context"
	"fmt"
	"time"
)

// Tool is the one tool contract: a definition the model sees and an exec the
// harness runs. Shards implement it; zh never does.
type Tool interface {
	Def() Def
	Exec(ctx context.Context, argsJSON string) Result
}

// Def is what a tool advertises: its name, description and JSON schema.
type Def struct {
	Name        string
	Description string
	// ParamsJSON is an OpenAI-style JSON-schema object for arguments.
	ParamsJSON string
}

// MCPOrigin identifies the MCP server a tool came from, by name and
// generation, so a roster refresh can tell stale from live.
type MCPOrigin struct {
	Server, Tool, ExternalName, Generation string
}

// Result is a tool's output for the model.
type Result struct {
	Output string
	// Recovery revalidates the locally saved evidence for this call. It is never serialized or reconstructed from tool text.
	Recovery           func() string `json:"-"`
	MCPOrigin          *MCPOrigin    `json:"-"` // host-only capability identity
	Err                error
	EvidenceIncomplete bool                   `json:"-"` // host-only flag for clipped presentation
	Refusal            string                 `json:"-"` // host-only typed refusal from a command facade
	Failed             bool                   // The tool ran and returned output, but its operation did not succeed.
	WardWrite          string                 // Host-observed ward-relative write; empty for ordinary results.
	SourceCacheable    bool                   // An HTTP response permits session-local reuse.
	SourceCached       bool                   // A prior approved source was reused; do not refresh its age.
	SourceFetchedAt    time.Time              // Actual HTTP completion time, not approval time.
	NativeFetch        bool                   `json:"-"` // Set by the engine only after dispatching its run-owned retriever.
	ControlOrigin      string                 `json:"-"` // Host-stamped builtin class; tool-supplied claims are discarded.
	WardRead           bool                   `json:"-"` // Host-stamped read from this run's ward; not itself authorization.
	WardReadIdentity   *WardSourceIdentity    `json:"-"` // Ward identity captured before the dispatched read.
	Delegation         *DelegationResult      // set only by the engine's delegate tools
	ExecutedAs         string                 `json:"-"` // a facade tool's inner capability (the verb it dispatched to); empty for a direct call — recorded on the row and the event
	AfterApproval      func() (string, error) `json:"-"` // host-only staged mutation; never serialized
}

// DelegationResult is the structured outcome of a sub-agent run, from its
// receipts to its handoff report.
type DelegationResult struct {
	BodyBytes    int
	Status       string
	Outcome      string
	Receipts     string
	Advisory     string
	Summary      string
	Model        *string
	FinishReason string
	ModelSource  string
	ModelReason  string
	NextSteps    []DelegationHandoffStep
	Artifacts    []DelegationHandoffArtifact
	Completion   *DelegationPayload
	FinalizePlan func(bool) `json:"-"` // host-only: settle plan after handoff approval
}

// Provider is anything that offers tools.
type Provider interface {
	Tools() []Tool
}

// Execute runs the named tool from p with raw JSON args; an unknown name
// is an error result, never a panic.
func Execute(ctx context.Context, p Provider, name, argsJSON string) Result {
	for _, tool := range p.Tools() {
		if tool.Def().Name == name {
			return tool.Exec(ctx, argsJSON)
		}
	}
	return Result{Err: fmt.Errorf("unknown tool %q", name)}
}

// Lookup returns the named tool's definition, or nil.
func Lookup(p Provider, name string) *Def {
	for _, tool := range p.Tools() {
		if tool.Def().Name == name {
			d := tool.Def()
			return &d
		}
	}
	return nil
}

func (m multiProvider) Tools() []Tool {
	seen := map[string]bool{}
	var out []Tool
	for _, p := range m.providers {
		for _, t := range p.Tools() {
			name := t.Def().Name
			if seen[name] {
				panic("tools: duplicate tool name in Multi: " + name)
			}
			seen[name] = true
			out = append(out, t)
		}
	}
	return out
}

// Multi merges providers into one roster; a duplicate tool name panics at
// construction, not at dispatch.
func Multi(providers ...Provider) Provider {
	m := multiProvider{providers: append([]Provider(nil), providers...)}
	_ = m.Tools() // eager duplicate-name validation
	return m
}

// Children returns a Multi's members, or nil when p is not one.
func Children(p Provider) []Provider {
	if m, ok := p.(multiProvider); ok {
		return m.providers
	}
	return nil
}

// StableBuiltinClass is implemented by a tool whose capability is an
// immutable daemon builtin. It returns the versioned class name the
// engine stamps on results ("builtin.echo.v1", "builtin.clock.v1") so a
// later policy check can trust the origin — a tool merely NAMED like a
// builtin cannot claim it, because it does not implement this with the
// right class. The engine reads the class through this interface and
// never names the builtin's Go type (rule 6.2: the engine may not import
// the tools shard).
type StableBuiltinClass interface {
	BuiltinClass() string
}
