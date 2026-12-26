package boot

import (
	"context"
	"log"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

func migrateWardInstructions(ctx context.Context, vault domain.WardVault, snap registry.Snapshot) {
	migrator, ok := vault.(interface{ MigrateWardInstructions(string, string) error })
	if !ok {
		return
	}
	for _, agent := range soleWardOwners(snap) {
		if ctx.Err() != nil {
			return
		}
		if err := migrator.MigrateWardInstructions(agent.Ward, agent.Name); err != nil {
			log.Printf("zbotd: ward %s instructions migration: %v", agent.Ward, err)
		}
	}
}

// compileWardInstructions writes each ward's agent definition into its
// SYSTEM_INSTRUCTIONS.md (the vault's CompileWardInstructions — never over an
// operator's own ward rules). Run at boot and on every agent change, so an
// edit in ~/.zbot/agents reaches the ward's file. Before this a ward set up
// for an authored agent carried the setup placeholder forever.
func compileWardInstructions(ctx context.Context, vault domain.WardVault, snap registry.Snapshot) {
	compiler, ok := vault.(interface {
		CompileWardInstructions(ward, agent, prompt string) (bool, error)
	})
	if !ok {
		return
	}
	for ward, agent := range wardInstructionOwners(snap) {
		if ctx.Err() != nil {
			return
		}
		if written, err := compiler.CompileWardInstructions(ward, agent.Name, agent.AuthoredPrompt()); err != nil {
			log.Printf("zbotd: ward %s: compile instructions from agent %s: %v", ward, agent.Name, err)
		} else if written {
			log.Printf("zbotd: ward %s: instructions compiled from agent %s", ward, agent.Name)
		}
	}
}

// wardInstructionOwners names the agent each ward's instructions compile from:
// the ward's default agent, else its only agent. Authored agents only — a
// file-backed (WardPrompt) agent's instructions ARE the ward file already.
func wardInstructionOwners(snap registry.Snapshot) map[string]registry.AgentSpec {
	byWard := make(map[string][]registry.AgentSpec)
	for _, agent := range snap.Agents {
		if agent.EffectiveType() == registry.AgentWard && agent.Ward != "" && !registry.IsSystemAgent(agent.Name) && !agent.WardPrompt {
			byWard[agent.Ward] = append(byWard[agent.Ward], agent)
		}
	}
	owners := make(map[string]registry.AgentSpec)
	for ward, agents := range byWard {
		var defaults []registry.AgentSpec
		for _, agent := range agents {
			if agent.WardDefault {
				defaults = append(defaults, agent)
			}
		}
		switch {
		case len(defaults) == 1:
			owners[ward] = defaults[0]
		case len(agents) == 1:
			owners[ward] = agents[0]
		}
	}
	return owners
}

func soleWardOwners(snap registry.Snapshot) []registry.AgentSpec {
	byWard := make(map[string][]registry.AgentSpec)
	for _, agent := range snap.Agents {
		if agent.EffectiveType() == registry.AgentWard && agent.Ward != "" && !registry.IsSystemAgent(agent.Name) {
			byWard[agent.Ward] = append(byWard[agent.Ward], agent)
		}
	}
	var owners []registry.AgentSpec
	for _, agents := range byWard {
		if len(agents) == 1 && agents[0].WardPrompt {
			owners = append(owners, agents[0])
		}
	}
	return owners
}
