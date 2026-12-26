package domain

import (
	"sync"
)

// Planes a capability can be for. A plane is a place tools are offered to a
// model: the research run, the lean chat exchange, a delegation child.
const (
	PlaneResearch   = "research"
	PlaneChat       = "chat"
	PlaneDelegation = "delegation"
)

// AllPlanes is every plane a capability can name today.
var AllPlanes = []string{PlaneResearch, PlaneChat, PlaneDelegation}

// Capability is what a piece that provides tools publishes about them: the
// piece's own account, in one place, of what it offers and where (the
// model-facing text fields left in 38d — a tool describes itself). It is a
// pure value — the piece that implements the
// tools writes it, the composition root never does.
//
// Before this existed, four lists described Karta's tools (the providers,
// the root's per-plane wiring, the prompt seed file, the guards) and
// nothing tied them together: the chat prompt promised memory_remember
// while the chat roster withheld it (14's "unknown tool"). With it, a
// plane's tools come from the one list the model is offered (the prompt
// roster section that once repeated it left with the eino engine, 31); the
// source and cannot disagree (15).
type Capability struct {
	// Name is the capability's identity: "builtin", "memory", "knowledge",
	// "ward", "mcp".
	Name string
	// Provider is the capability's tools. It may be live (an MCP roster
	// read at call time); Tools() must be safe to call from any plane.
	Provider Provider
	// Planes names where the capability is offered. Empty means every plane.
	Planes []string
	// Policies the capability declares for its tools (follow-up C applies
	// them; today the planes apply the ward and memory guards themselves).
	Policies []string
	// PlaneOwned marks a capability whose tools are bound per plane
	// instance — a session's ward host — so its Provider is a DECLARATION
	// (the names and descriptions every instance shares), never a tool set a
	// plane may execute: ProviderFor skips it, and a plane that offers it
	// builds its own instance (the engine's ward seam per run, the chat
	// plane's sticky host). Without this, the declaration's throwaway tools
	// entered the research roster ahead of the sticky, guarded ones and the
	// unguarded copy executed (15's review).
	PlaneOwned bool
}

// ForPlane reports whether the capability is offered on plane.
func (c Capability) ForPlane(plane string) bool {
	if len(c.Planes) == 0 {
		return true
	}
	for _, p := range c.Planes {
		if p == plane {
			return true
		}
	}
	return false
}

// CapabilityRegistry is the plate-level set of published capabilities: the
// pieces publish into it at mount, the planes read it when they compose an
// exchange. Safe for concurrent use — pieces mount on their own goroutines
// and planes run concurrently.
type CapabilityRegistry struct {
	mu   sync.RWMutex
	caps []Capability
}

// NewCapabilityRegistry returns an empty registry.
func NewCapabilityRegistry() *CapabilityRegistry { return &CapabilityRegistry{} }

// Publish adds a capability. A later publish with the same Name replaces
// the earlier one (a piece remounting republishes).
func (r *CapabilityRegistry) Publish(c Capability) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, e := range r.caps {
		if e.Name == c.Name {
			r.caps[i] = c
			return
		}
	}
	r.caps = append(r.caps, c)
}

// For returns the capabilities offered on plane, in publish order (a nil
// registry offers nothing — a product that mounted no pieces offers no
// tools, which is the honest answer).
func (r *CapabilityRegistry) For(plane string) []Capability {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Capability
	for _, c := range r.caps {
		if c.ForPlane(plane) {
			out = append(out, c)
		}
	}
	return out
}

// ProviderFor is the plane's tool roster as one provider: every tool of
// every capability offered on the plane, live. It is the only provider a
// plane should need; the composition root never builds one by hand.
func (r *CapabilityRegistry) ProviderFor(plane string) Provider {
	return &planeProvider{r: r, plane: plane}
}

type planeProvider struct {
	r     *CapabilityRegistry
	plane string
}

func (p *planeProvider) Tools() []Tool {
	var out []Tool
	for _, c := range p.r.For(p.plane) {
		if c.Provider == nil || c.PlaneOwned {
			continue // a declaration (or an empty publish) executes nothing
		}
		out = append(out, c.Provider.Tools()...)
	}
	// Two capabilities may share one provider (memory and knowledge are
	// both the alaya system's tools): a tool appears once, under its name.
	return DedupeTools(out)
}

// DedupeTools keeps the first tool of each name — a plane's roster never
// offers the same name twice (Multi refuses duplicates at construction).
func DedupeTools(tools []Tool) []Tool {
	seen := map[string]bool{}
	var out []Tool
	for _, t := range tools {
		if t == nil {
			continue
		}
		n := t.Def().Name
		if seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, t)
	}
	return out
}
