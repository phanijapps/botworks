package eino

import (
	"testing"

	"zbot/shard/engine/store"
)

func TestFixedRefusalOnlyRequiresNoOtherToolState(t *testing.T) {
	t.Parallel()
	policy := &historyPolicy{controlRefusals: map[string]store.ControlRefusalReference{"refusal": {MessageID: "refusal"}}}
	if !policy.onlyFixedRefusalsLocked(0) {
		t.Fatal("fixed refusal alone was not recognized")
	}
	policy.currentTools = map[string]struct{}{"other": {}}
	if policy.onlyFixedRefusalsLocked(0) {
		t.Fatal("unrecorded current tool state was ignored")
	}
	policy.currentTools = nil
	policy.unprovenChildren = map[string]struct{}{"child": {}}
	if policy.onlyFixedRefusalsLocked(0) {
		t.Fatal("unproven child state was ignored")
	}
}
