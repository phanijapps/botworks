package domain

import (
	"sort"
	"strings"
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
// piece's own account, in one place, of what it offers, where, and what the
// model should read. It is a pure value — the piece that implements the
// tools writes it, the composition root never does.
//
// Before this existed, four lists described Karta's tools (the providers,
// the root's per-plane wiring, the prompt seed file, the guards) and
// nothing tied them together: the chat prompt promised memory_remember
// while the chat roster withheld it (14's "unknown tool"). With it, a
// plane's roster and its prompt's roster section come from the same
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
	// Title heads the capability's part of the prompt's roster section
	// ("memory (alaya)").
	Title string
	// Prompt is the capability's own guidance for the model, rendered under
	// its title — what the tools are for, when not to use them. Discipline,
	// not a list: the list is rendered from the tools actually offered.
	Prompt string
	// Descriptions is one line per tool, keyed by tool name — what the model
	// reads next to the tool's name in the roster. A tool without an entry
	// is rendered with its Def's description, so nothing is ever offered
	// undescribed.
	Descriptions map[string]string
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

// Describes reports whether the capability provides the named tool, by
// asking its Provider (live rosters answer for what they hold right now).
func (c Capability) Describes(tool string) bool {
	if c.Provider == nil {
		return false
	}
	for _, t := range c.Provider.Tools() {
		if t.Def().Name == tool {
			return true
		}
	}
	return false
}

// Description is the line the model reads for the tool under this
// capability: the piece's own, else the offered tool's Def description,
// else the description the capability's own copy of that tool carries (a
// plane may offer a guarded or narrowed variant whose Def says less).
func (c Capability) Description(t Tool) string {
	name := t.Def().Name
	if d, ok := c.Descriptions[name]; ok && d != "" {
		return d
	}
	if d := t.Def().Description; d != "" {
		return d
	}
	for _, own := range c.Provider.Tools() {
		if own.Def().Name == name {
			return own.Def().Description
		}
	}
	return ""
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

// ToolRosterMarker is the line the prompt composer writes in the Tools
// position when asked to; a plane replaces it with RenderRoster's text
// once it knows what it offers. A composed prompt that still carries the
// marker at model time is a bug the tests catch — never sent as-is: a
// plane that cannot render strips it.
const ToolRosterMarker = "<!-- tool-roster -->"

// RenderRoster writes the prompt's roster section for exactly the tools a
// plane offers: each capability's title, its guidance, and one line per
// offered tool it describes; tools no capability describes (a plane's own
// — the engine's plan and delegation tools) are listed under "engine"
// with their Def descriptions. The names in the result are the names
// offered — nothing more, nothing less.
func RenderRoster(offered []Tool, caps []Capability) string {
	if len(offered) == 0 {
		return ""
	}
	type group struct {
		cap   *Capability
		tools []Tool
	}
	var groups []*group
	engine := &group{}
	// Each capability's tool names, read once: a live provider (the MCP
	// roster) reconciles on every Tools() call, and a roster is rendered per
	// step — tens of reconciles per run would be the cost of asking twice.
	// Which capability owns a tool: the one that DESCRIBES it by name
	// first (memory and knowledge share one provider that lists all seven
	// alaya tools — the description is the piece saying which group a tool
	// belongs to), else the first capability whose provider lists it.
	owner := map[string]*Capability{}
	for i := range caps {
		g := &group{cap: &caps[i]}
		groups = append(groups, g)
		for name := range g.cap.Descriptions {
			if _, taken := owner[name]; !taken && g.cap.Describes(name) {
				owner[name] = g.cap
			}
		}
	}
	for _, g := range groups {
		if g.cap.Provider == nil {
			continue
		}
		for _, own := range g.cap.Provider.Tools() {
			if own != nil {
				if _, taken := owner[own.Def().Name]; !taken {
					owner[own.Def().Name] = g.cap
				}
			}
		}
	}
	seen := map[string]bool{}
	for _, t := range offered {
		name := t.Def().Name
		if seen[name] {
			continue
		}
		seen[name] = true
		if c := owner[name]; c != nil {
			for _, g := range groups {
				if g.cap == c {
					g.tools = append(g.tools, t)
					break
				}
			}
		} else {
			engine.tools = append(engine.tools, t)
		}
	}
	var b strings.Builder
	b.WriteString(rosterHeading + "\n\nThe tools listed here are the ones you have. Use them as described; anything else you remember hearing of is not available now.\n")
	write := func(title, prompt string, tools []Tool, c *Capability) {
		if len(tools) == 0 {
			return
		}
		b.WriteString("\n### " + title + "\n")
		if prompt != "" {
			// Indented, so a line of a piece's prose can never parse as a
			// roster entry.
			b.WriteString("\n" + indentLines(strings.TrimSpace(prompt)) + "\n")
		}
		for _, t := range tools {
			desc := t.Def().Description
			if c != nil {
				desc = c.Description(t)
			}
			b.WriteString("- `" + t.Def().Name + "`: " + strings.TrimSpace(desc) + "\n")
		}
	}
	for _, g := range groups {
		write(g.cap.Title, g.cap.Prompt, g.tools, g.cap)
	}
	write("engine", "", engine.tools, nil)
	return strings.TrimRight(b.String(), "\n")
}

// rosterHeading opens the section RenderRoster writes.
const rosterHeading = "## Tools offered in this exchange"

// RosterNames lists the tool names a rendered roster section mentions, for
// the tests that hold "advertised equals offered" to its word. Only the
// roster section is read — a capability's prose elsewhere in the prompt
// cannot inflate the advertised set — and only the lines the roster writes
// (a "- `name`:" line at column 0).
func RosterNames(prompt string) []string {
	section, ok := strings.CutPrefix(prompt, rosterHeading)
	if !ok {
		if i := strings.Index(prompt, "\n"+rosterHeading); i >= 0 {
			section = prompt[i+1:]
		} else {
			return nil
		}
	}
	if end := strings.Index(section[len(rosterHeading):], "\n## "); end >= 0 {
		section = section[:len(rosterHeading)+end]
	}
	var out []string
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "- `") {
			continue
		}
		rest := strings.TrimPrefix(line, "- `")
		if e := strings.IndexByte(rest, '`'); e > 0 {
			out = append(out, rest[:e])
		}
	}
	sort.Strings(out)
	return out
}

// WithRoster replaces the composer's marker with the rendered roster — or
// strips it when there is nothing to render, so no prompt reaches a model
// with the marker in it.
func WithRoster(prompt string, offered []Tool, caps []Capability) string {
	roster := RenderRoster(offered, caps)
	if roster == "" {
		return strings.ReplaceAll(prompt, ToolRosterMarker, "")
	}
	return strings.Replace(prompt, ToolRosterMarker, roster, 1)
}

// indentLines prefixes every non-empty line with four spaces.
func indentLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			lines[i] = "    " + l
		}
	}
	return strings.Join(lines, "\n")
}
