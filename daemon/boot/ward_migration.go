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
