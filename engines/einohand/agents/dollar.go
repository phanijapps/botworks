// Package agents handles declarative agent definitions for einohand:
// `$<agent> <prompt>` command parsing, agent lookup, and `karta agent`
// discovery capabilities (`agent_list`, `agent_show`).
package agents

import "zbot/engine/einohand/lib/registry"

// Sentinel errors for `$<agent>` command parsing and resolution.
var (
	ErrMissingPrompt = registry.ErrMissingAgentPrompt
	ErrUnknownAgent  = registry.ErrUnknownAgent
)

// ParseCommand parses a leading `$<agent> <prompt>` trigger.
func ParseCommand(text string) (agentName, prompt string, ok bool, err error) {
	return registry.ParseAgentCommand(text)
}

// Resolve looks up name in snap.Agents or returns an actionable error.
func Resolve(snap registry.Snapshot, name string) (registry.AgentSpec, error) {
	return registry.ResolveAgent(snap, name)
}

// Names returns all configured agent names in sorted order.
func Names(snap registry.Snapshot) []string {
	return registry.AgentNames(snap)
}
