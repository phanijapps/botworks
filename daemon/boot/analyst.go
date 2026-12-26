package boot

// The intent analyst's model caller (the llmCaller the recipe hands the
// intent wrapper) and the analysis window it is given.
// Split from boot.go for the 500-LOC budget; behaviour unchanged.

import (
	"fmt"
	"net"
	"slices"
	"sort"
	"strings"

	"zbot/shard/engine/modelsdev"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// analysisWindow is the wrapper's limits seam: the catalog's window for
// the model (Ollama-discovered or persisted), the limits table, then
// the fallback — the one resolution chain, with its source.
func analysisWindow(store *providers.Store, catalog *providers.Catalog) func(provider, model string) (int, domain.IntentWindowSource) {
	return func(provider, model string) (int, domain.IntentWindowSource) {
		window, source := providers.ResolveWindow(catalog.ModelOrID(provider, model), store.Limits())
		return window, domain.IntentWindowSource(source)
	}
}

// analysisEffortLevels is the wrapper's effort seam: the levels the
// bound model-metadata vendor declares for the model (nil = unknown, or
// only a cross-vendor match — the smallest answer is not a capability).
func analysisEffortLevels(catalog *providers.Catalog) func(provider, model string) []string {
	return func(provider, model string) []string {
		if m := catalog.ModelOrID(provider, model); m.CatalogScope == modelsdev.ScopeBound {
			return m.CatalogEffortLevels
		}
		return nil
	}
}

// analysisOutputLimit is the wrapper's output seam: the max output the
// bound model-metadata vendor declares for the model (0 = unknown, or
// only a cross-vendor match — the smallest answer could be too small for
// the decision itself). The analyst asks for it as max_tokens instead of
// the context window, an input bound.
func analysisOutputLimit(catalog *providers.Catalog) func(provider, model string) int {
	return func(provider, model string) int {
		if m := catalog.ModelOrID(provider, model); m.CatalogScope == modelsdev.ScopeBound {
			return m.CatalogOutput
		}
		return 0
	}
}

// agentEffortWarnings compares every agent's declared reasoning_effort
// with the levels its pinned model lists, and names each agent whose
// level the model does not — the agent still loads, the value is still
// sent as declared; nothing known is nothing said.
func agentEffortWarnings(agents map[string]registry.AgentSpec, levels func(string, string) []string) []string {
	var out []string
	names := make([]string, 0, len(agents))
	for name := range agents {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		spec := agents[name]
		provider, model, ok := strings.Cut(spec.Model, "/")
		if spec.ReasoningEffort == "" || !ok || provider == "" || model == "" || levels == nil {
			continue
		}
		accepted := levels(provider, model)
		if len(accepted) == 0 || slices.Contains(accepted, spec.ReasoningEffort) {
			continue
		}
		out = append(out, fmt.Sprintf("agent %s: reasoning_effort %q is not among the levels %s lists (%s); it is sent as declared", name, spec.ReasoningEffort, spec.Model, strings.Join(accepted, ", ")))
	}
	return out
}

// effortReporter returns a function that reports the effort warnings for
// a set of agents — each warning once, until it is resolved and comes
// back. Pure: the root calls it with the registry's agents at mount and
// again on every agent entry change.
func effortReporter(levels func(string, string) []string, logf func(string, ...any)) func(agents map[string]registry.AgentSpec) {
	seen := map[string]bool{}
	return func(agents map[string]registry.AgentSpec) {
		current := map[string]bool{}
		for _, w := range agentEffortWarnings(agents, levels) {
			current[w] = true
			if !seen[w] {
				logf("%s", w)
			}
		}
		seen = current
	}
}

// watchAgentEffort reports the effort warnings at mount and again
// whenever an agent entry changes (edits, adds, removes — the
// registry's change feed). It returns the report for the root to call
// again when the active snapshot changes (a refresh may bring levels).
func watchAgentEffort(reg *registry.Registry, levels func(string, string) []string, logf func(string, ...any)) func() {
	report := effortReporter(levels, logf)
	report(reg.Snapshot().Agents)
	reg.Subscribe(func(ch registry.Change) {
		if ch.Kind == registry.KindAgent {
			report(reg.Snapshot().Agents)
		}
	})
	return func() { report(reg.Snapshot().Agents) }
}

// exposedBindFor reports whether a bind host puts the daemon beyond the
// loopback — and FAILS CLOSED: a wildcard ("0.0.0.0", "::"), the empty
// host of ":port" (every interface), any non-loopback IP, and anything the
// daemon cannot prove is loopback (a hostname, a scoped IPv6 address) read
// as exposed (memory-browse G1b, G2 P1-1).
func exposedBindFor(host string) bool {
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}
