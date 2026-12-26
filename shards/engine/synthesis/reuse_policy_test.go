package synthesis

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"testing"
	"time"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func TestSynthesisReuseRespectsCurrentHooksAndAgentDenies(t *testing.T) {
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{"worker": {Name: "worker", Tools: []string{"karta_fetch_url"}}}, Hooks: map[string]registry.HookSpec{}}
	policy := ReusePolicy(func() registry.Snapshot { return snap })
	evidence := []store.SynthesisEvidence{testRecoveryEvidence("id", "worker", "approved")}
	if err := policy("s", "worker", evidence); err != nil {
		t.Fatal(err)
	}
	snap.Hooks["deny-search"] = registry.HookSpec{Event: domain.HookPreToolUse, Matcher: regexp.MustCompile(`^karta_fetch_url$`)}
	if err := policy("s", "worker", evidence); err == nil {
		t.Fatal("new matching policy ignored")
	}
	delete(snap.Hooks, "deny-search")
	snap.Agents["worker"] = registry.AgentSpec{Name: "worker", Tools: []string{}}
	if err := policy("s", "worker", evidence); err == nil {
		t.Fatal("explicit agent deny ignored")
	}
	snap.Agents["worker"] = registry.AgentSpec{Name: "worker"}
	snap.Hooks["unrelated"] = registry.HookSpec{Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^shell$`)}
	if err := policy("s", "worker", evidence); err != nil {
		t.Fatal(err)
	}
	if err := policy("s", "worker", []store.SynthesisEvidence{{Tool: "delegate_worker"}}); err == nil {
		t.Fatal("uninspectable delegated work admitted with current hooks")
	}
	for _, source := range []store.SynthesisEvidence{
		{Tool: "karta_fetch_url", FetchedAt: time.Now(), Reusable: false},
		{Tool: "karta_fetch_url", FetchedAt: time.Now().Add(-store.SourceReuseTTL), Reusable: true},
		{Tool: "karta_fetch_url", FetchedAt: time.Now().Add(time.Minute), Reusable: true},
		{Tool: "karta_fetch_url"},
	} {
		if err := policy("s", "worker", []store.SynthesisEvidence{source}); err == nil {
			t.Fatal("unusable source admitted")
		}
	}
}

func testRecoveryEvidence(id, agent, text string) store.SynthesisEvidence {
	now := time.Now().UTC()
	hash := sha256.Sum256([]byte(text))
	return store.SynthesisEvidence{ID: id, Tool: "karta_fetch_url", Text: text, FetchedAt: now, Reusable: true, NativeRef: &store.NativeFetchHistoryReference{MessageID: id, Agent: agent, ViewDigest: hex.EncodeToString(hash[:]), Bytes: int64(len(text)), FetchedAt: now.Format(time.RFC3339Nano), Reusable: true}}
}

func TestRecoveryRejectsLegacyFetchWithoutHostReceipt(t *testing.T) {
	item := testRecoveryEvidence("legacy", "root", "approved")
	item.NativeRef = nil
	if err := ReusePolicy(func() registry.Snapshot { return registry.Snapshot{} })("s", "root", []store.SynthesisEvidence{item}); err == nil {
		t.Fatal("legacy metadata was accepted as fetch provenance")
	}
}

func TestRecoveryRechecksNamedRootPolicy(t *testing.T) {
	item := testRecoveryEvidence("source", "root", "approved")
	item.NativeRef.SourceNamed = true
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{"root": {Name: "root", Tools: []string{"karta_fetch_url"}}}}
	if err := CheckRecoveryProvenance(snap, "root", []store.SynthesisEvidence{item}); err != nil {
		t.Fatalf("allowed named root rejected: %v", err)
	}
	snap.Agents["root"] = registry.AgentSpec{Name: "root", Tools: []string{}}
	if err := CheckRecoveryProvenance(snap, "root", []store.SynthesisEvidence{item}); err == nil {
		t.Fatal("revoked named root accepted")
	}
	delete(snap.Agents, "root")
	if err := CheckRecoveryProvenance(snap, "root", []store.SynthesisEvidence{item}); err == nil {
		t.Fatal("removed named root accepted")
	}
}
