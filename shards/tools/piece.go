// Package tools is the tools shard: the built-in tools and MCP tools
// composed into one provider and published on the "tools" slot.
//
// It is the first real shard and the proof the plate works: it imports
// zbot/zh and itself, nothing else. A consumer (the engine, later)
// obtains the tools through the slot without importing this package.
//
// The Piece's lifecycle is the plate's (zh/compose). It NEEDS a
// "registry" slot for the MCP manifests and composes reactively: the
// executor is built in On against the committed manifests, so a
// registry that is replaced re-forms the whole provider. No registry
// mounted means no MCP tools — but a consumer that Needs the tools slot
// must not be starved by that, so the registry piece (a later proposal)
// publishes a possibly-EMPTY map rather than leaving the slot unbound.
package tools

import (
	"context"

	"zbot/zh/compose"
	"zbot/zh/domain"

	"zbot/shard/tools/core"
	"zbot/shard/tools/mcp"
)

// SlotName is the slot the shard publishes its composed provider on.
const SlotName = "tools"

// RegistrySlotName is the slot whose manifests the MCP executor reads.
const RegistrySlotName = "registry"

// Piece is the tools shard on the plate.
type Piece struct {
	// Slot publishes the composed provider on activation.
	Slot *compose.Slot[domain.Provider]
	// Registry carries the live MCP manifests (a registry piece publishes
	// it; read through the committed view at activation).
	Registry *compose.Slot[map[string]domain.MCPSpec]
	// Log receives the MCP executor's log lines.
	Log func(format string, args ...any)
	// Specs, when set, is a LIVE roster source (read on every refresh —
	// the registry as it is now); the Registry slot stays the dependency
	// edge that orders the mount. When nil, the slot's map is a fixed
	// roster.
	Specs func() map[string]domain.MCPSpec
	// ExecutorSlot, when set, also publishes the live MCP executor — for
	// composers that need its capabilities (the engine's MCP admission,
	// the chat plane's MCP-only tool set). The piece still owns its
	// lifecycle; the "tools" slot stays the engine-facing plane.
	ExecutorSlot *compose.Slot[*mcp.Executor]
	// Capabilities, when set, receives the shard's two capabilities at On —
	// the builtins and the live MCP roster — so the planes derive their
	// rosters and prompts from the registry instead of the root's lists (15).
	Capabilities *domain.CapabilityRegistry
}

// Name identifies the piece on the plate.
func (p *Piece) Name() string { return SlotName }

// Needs lists the registry slot: the composed provider depends on the
// live manifests, and re-forms when the registry does. A nil slot is a
// misconfiguration and must not be advertised as a need (the plate would
// dereference it); On reports it.
func (p *Piece) Needs() []compose.Binding {
	if p.Registry == nil {
		return nil
	}
	return []compose.Binding{p.Registry}
}

// On composes the builtins with the MCP executor built against the
// committed manifests and publishes the provider on the slot.
func (p *Piece) On(ctx context.Context, view compose.View, scope *compose.Scope) (func(), error) {
	if p.Slot == nil || p.Registry == nil || p.Log == nil {
		return nil, errNotConfigured
	}
	specs, _, _ := compose.Value(view, p.Registry)
	var exec *mcp.Executor
	if p.Specs != nil {
		exec = mcp.NewExecutorFromSource(ctx, p.Specs, p.Log)
	} else {
		exec = mcp.NewExecutor(ctx, specs, p.Log)
	}
	exec.Refresh(ctx)
	provider := domain.Multi(core.BuiltinProvider{}, exec)
	if _, err := p.Slot.Provide(scope, provider); err != nil {
		exec.Close()
		return nil, err
	}
	if p.ExecutorSlot != nil {
		if _, err := p.ExecutorSlot.Provide(scope, exec); err != nil {
			exec.Close()
			return nil, err
		}
	}
	// Undo: withdraw is the scope's (a binding effect); then stop every
	// MCP server child the executor owns.
	// Publish the shard's capabilities (15): the planes read these; the
	// composition root names none of this. The MCP provider is the live
	// executor — its Tools() answers for the roster it holds right now.
	if p.Capabilities != nil {
		p.Capabilities.Publish(core.Capabilities())
		if exec != nil {
			p.Capabilities.Publish(domain.Capability{
				Name: "mcp", Title: "MCP servers", Provider: exec,
				Planes: []string{domain.PlaneResearch, domain.PlaneChat},
				Prompt: "Tools from the operator's MCP servers; each carries its server's description. A server that is not live offers nothing.",
			})
		}
	}

	return exec.Close, nil
}
