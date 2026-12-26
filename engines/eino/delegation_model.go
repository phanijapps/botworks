package eino

import (
	"fmt"
	"sort"
	"strings"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func completionText(done *domain.DelegationPayload) string {
	return fmt.Sprintf("%s finished (%s) · %d tokens in / %d out · %d ms", done.ChildAgent, done.Status, done.TokensIn, done.TokensOut, done.DurationMS)
}

// firstLine bounds the task text on the started event's line.
func firstLine(task string) string {
	line, _, _ := strings.Cut(task, "\n")
	line = strings.TrimSpace(line)
	if len(line) > 120 {
		line = line[:120] + "…"
	}
	if line == "" {
		line = "(task)"
	}
	return line
}

func agentList(snap registry.Snapshot) string {
	if len(snap.Agents) == 0 {
		return "none configured"
	}
	names := make([]string, 0, len(snap.Agents))
	for n := range snap.Agents {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func (d delegateTool) resolveChildModel(child *runInput, override string) error {
	if override == "" {
		return nil
	}
	provider, model, ok := strings.Cut(override, "/")
	if !ok || provider == "" || model == "" {
		return fmt.Errorf("agent %q: %w %q", child.agent(), ErrInvalidAgentModel, override)
	}
	prov, token, err := d.adapter.provStore.ResolvedLookup(d.ctx, provider)
	if err != nil {
		return fmt.Errorf("agent %q model %q: %w", child.agent(), override, err)
	}
	child.providerName, child.modelID, child.token, child.prov = provider, model, token, prov
	return nil
}
