package einohand

import (
	"context"
	"fmt"
	"strings"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	handmcp "zbot/engine/einohand/mcp"
	"zbot/zh/domain"
)

func effectiveChildSteps(spec registry.AgentSpec) int {
	if spec.MaxSteps > 0 && spec.MaxSteps < childSteps {
		return spec.MaxSteps
	}
	return childSteps
}

// startChild binds the child's model — the parent's binding: the same
// provider and model id, a model of its own — and starts its loop. The
// child's request is its agent's body and the task (plus the footer that
// says what its words become); its inventory is the parent's effective one
// through the agent's own `tools` allowlist, and never a delegate verb.
func (e *Engine) startChild(ctx context.Context, scope runScope, run *liveRun, parent driveInput, spec registry.AgentSpec, task string) error {
	prov, token, err := e.deps.Providers.ResolvedLookup(ctx, parent.provider.Name)
	if err != nil {
		return fmt.Errorf("provider %q: %w", parent.provider.Name, err)
	}
	if (parent.req.localOnly || parent.provider.IsAccountBacked()) && providers.RoutingFingerprint(parent.provider) != providers.RoutingFingerprint(prov) {
		if parent.req.localOnly {
			return fmt.Errorf("local-only provider changed before delegation")
		}
		return fmt.Errorf("account provider changed before delegation")
	}
	chat, err := e.newModel(ctx, prov, token, parent.req.modelID, parent.req.localOnly)
	if err != nil {
		return fmt.Errorf("chat model: %w", err)
	}
	info, err := shellToolInfos(ctx)
	if err != nil {
		return err
	}
	bound, err := bindTools(chat, info...)
	if err != nil {
		return fmt.Errorf("bind shell tools: %w", err)
	}
	if err := e.inheritAgentSoul(&spec); err != nil {
		return err
	}
	system := spec.AuthoredPrompt()
	if system == "" {
		system = "You are " + spec.Name + "."
	}
	rules, err := e.currentWardRules(parent.req)
	if err != nil {
		return err
	}
	system = withWardRules(rules, system)
	steps := effectiveChildSteps(spec)
	if scope.workDir == "" {
		hosted := false
		if e.deps.WardHost != nil {
			host := e.deps.WardHost(scope.sessionID)
			hosted = host != nil && host.Active() != nil
		}
		if !hosted {
			scope.workDir = spec.Folder
		}
	}
	req := resolvedRequest{
		sessionID: run.sessionID, goal: task, system: system + childFooter,
		provider: parent.req.provider, modelID: parent.req.modelID, agent: spec.Name, allow: spec.Tools,
		localOnly: parent.req.localOnly, ward: spec.Ward, maxSteps: steps, maxCalls: childCalls,
		modelTimeout: parent.req.modelTimeout, workDir: scope.workDir, compaction: spec.Compaction,
		mcps: spec.MCPs, wantSkills: spec.WantSkills(), child: true,
	}
	if !spec.WantAlaya() && e.deps.Store != nil {
		if err := e.deps.Store.ExcludeSessionFromDistillation(run.sessionID); err != nil {
			return err
		}
	}
	childTools := handmcp.FilterByServers(withoutWardTransitions(withoutDelegation(parent.tools)), spec.MCPs)
	if !spec.WantAlaya() {
		childTools = withoutAlaya(childTools)
	}
	if !spec.WantSkills() {
		childTools = withoutSkills(childTools)
	}
	in := driveInput{scope: scope, req: req, chat: bound, chatFree: chat, provider: prov, toolBytes: requestBytes(nil, info),
		tools: inventory(childTools, spec.Tools, parent.req.localOnly)}
	go e.drive(run.ctx, in, run)
	return nil
}

func withoutSkills(tools []domain.Tool) []domain.Tool {
	var out []domain.Tool
	for _, t := range tools {
		if n := t.Def().Name; n != SkillListName && n != SkillSearchName && n != SkillLoadName && n != SkillReadName { // skills: false takes the verbs too (S6, S8)
			out = append(out, t)
		}
	}
	return out
}

// withoutDelegation removes the delegate verbs from an inventory: a child
// is never offered them.
func withoutDelegation(tools []domain.Tool) []domain.Tool {
	var out []domain.Tool
	for _, t := range tools {
		if !isDelegationTool(t.Def().Name) {
			out = append(out, t)
		}
	}
	return out
}

// Conversation owners and delegated workers stay in the session's ward.
func withoutWardTransitions(tools []domain.Tool) []domain.Tool {
	var allowed []domain.Tool
	for _, tool := range tools {
		if name := tool.Def().Name; name != "ward_use" && name != "ward_create" {
			allowed = append(allowed, tool)
		}
	}
	return allowed
}

func withoutAlaya(tools []domain.Tool) []domain.Tool {
	var out []domain.Tool
	for _, tool := range tools {
		name := tool.Def().Name
		if name != "memory" && name != "knowledge" && !strings.HasPrefix(name, "memory_") && !strings.HasPrefix(name, "knowledge_") {
			out = append(out, tool)
		}
	}
	return out
}
