package boot

import (
	"testing"

	"zbot/engine/einohand/lib/registry"
)

func TestSoleWardOwnerMigration(t *testing.T) {
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{
		"owner":  {Name: "owner", Type: registry.AgentWard, Ward: "solo", WardPrompt: true},
		"writer": {Name: "writer", Type: registry.AgentWard, Ward: "shared", WardPrompt: true},
		"reader": {Name: "reader", Type: registry.AgentWard, Ward: "shared"},
		"inline": {Name: "inline", Type: registry.AgentWard, Ward: "inline"},
	}}
	owners := soleWardOwners(snap)
	if len(owners) != 1 || owners[0].Name != "owner" {
		t.Fatalf("unexpected ward prompt migration candidates: %+v", owners)
	}
}
