package eino

import (
	"strings"
	"sync"

	"zbot/zh/domain"
)

func qualifyingWorkTool(name string) bool {
	if name == "karta_fetch_url" {
		return true
	}
	return !delegationToolName(name) && !strings.HasPrefix(name, reservedToolPrefix)
}

// hasRequiredWorkTool checks actual mounted work tools, not the names in
// frontmatter. Ward-only tools cannot run until a ward has been entered.
func (d delegateTool) hasRequiredWorkTool(in runInput) bool {
	if in.wardHost != nil && in.wardHost.Active() == nil {
		in.wardHost = nil
	}
	available := make(map[string]bool)
	work := false
	for _, tool := range d.adapter.offeredTools(d.ctx, d.events, in) {
		available[tool.Def().Name] = true
		if qualifyingWorkTool(tool.Def().Name) {
			work = true
		}
	}
	return (!in.requireToolUse || work) && (in.capabilities == nil || in.capabilities.available(available))
}

func childOutcome(status string, child runInput) string {
	if status == "completed" {
		if child.finishReason != nil && (*child.finishReason == "length" || *child.finishReason == "content_filter") {
			return "UNVERIFIED"
		}
		if (child.toolEvidence != nil && !child.toolEvidence.Load()) || (child.capabilities != nil && !child.capabilities.satisfied()) {
			return "UNVERIFIED"
		}
		return "SUCCEEDED"
	}
	if status == "cancelled" {
		return "CANCELLED"
	}
	return "FAILED"
}

// requiredCapabilities records only successful, post-hook-approved operations.
type requiredCapabilities struct {
	mu     sync.Mutex
	groups [][]string
	seen   map[string]bool
}

func newRequiredCapabilities(groups [][]string) *requiredCapabilities {
	return &requiredCapabilities{groups: groups, seen: make(map[string]bool)}
}

func (c *requiredCapabilities) available(names map[string]bool) bool {
	for _, group := range c.groups {
		found := false
		for _, name := range group {
			found = found || names[name]
		}
		if !found {
			return false
		}
	}
	return true
}

func (c *requiredCapabilities) record(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seen[name] = true
}

func (c *requiredCapabilities) satisfied() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.available(c.seen)
}

func (d delegateTool) refuseRequiredWork(child runInput, task string) domain.Result {
	const reason = "required tool use cannot be satisfied: no permitted work tools are available"
	d.adapter.finishRun(d.ctx, d.events, child, "failed", reason, 0, 0)
	return domain.Result{Output: reason, Delegation: &domain.DelegationResult{
		BodyBytes: len(reason), Status: "failed", Outcome: "BLOCKED",
		Completion: &domain.DelegationPayload{ChildAgent: child.agent(), Task: task, ExecutionID: child.execID, Status: "failed"},
	}}
}

// narrowToolAllowlist composes name policies without snapshotting dynamic ward
// and MCP inventory. Nil leaves the plane open; an empty list closes it.
func narrowToolAllowlist(parent, child []string) []string {
	if parent == nil {
		return child
	}
	if child == nil {
		return parent
	}
	allowed := make(map[string]struct{}, len(parent))
	for _, name := range parent {
		allowed[name] = struct{}{}
	}
	out := make([]string, 0, min(len(parent), len(child)))
	for _, name := range child {
		if _, ok := allowed[name]; ok {
			out = append(out, name)
		}
	}
	return out
}
