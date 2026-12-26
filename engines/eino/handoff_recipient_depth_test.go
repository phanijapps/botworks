package eino

import (
	"strings"
	"testing"
	"zbot/zh/domain"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
)

// An exact occurrence alone does not prove that all same-name historical
// delegation results in the recipient's context have complete provenance.
func TestRecipientDepthNotRelaxedByOneProvenOccurrence(t *testing.T) {
	t.Parallel()
	exact := store.ExactDelegationReference{MessageID: "proven", ToolName: "delegate_researcher"}
	ref := store.HandoffManifestReference{Delegation: exact}
	p := &historyPolicy{
		names:        map[string]struct{}{"delegate_researcher": {}},
		delegations:  map[string]store.ExactDelegationReference{"proven": exact},
		fullHandoffs: map[string]store.HandoffManifestReference{"proven": ref},
	}
	snapshot := registry.Snapshot{Agents: map[string]registry.AgentSpec{"researcher": {Name: "researcher", MaxDepth: 2}}}
	a := &Adapter{depthCap: 1, snapFn: func() registry.Snapshot { return snapshot }}
	a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot) })
	a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
	bound := false
	err := a.admitHistoryHooks(t.Context(), p, []historyActor{{name: "researcher", depth: 1}}, func() { bound = true })
	if err == nil || !strings.Contains(err.Error(), "delegation policy") || bound {
		t.Fatalf("recipient depth was bypassed: bound=%t err=%v", bound, err)
	}
}
