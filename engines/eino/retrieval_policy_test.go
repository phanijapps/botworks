package eino

import (
	"testing"
	"time"
	"zbot/shard/engine/retrieval"

	"zbot/zh/domain"
)

func TestRetrievalRespectsWorkToolAllowlist(t *testing.T) {
	a := newADKDelegating(t, noUsageGenerator{}, agentSnap)
	reader := retrieval.NewRetrieval(time.Second, 2)
	for _, tc := range []struct {
		name    string
		allow   []string
		offered bool
	}{
		{"inherited", nil, true}, {"explicit allow", []string{"karta_fetch_url"}, true},
		{"explicit deny", []string{}, false}, {"different allow", []string{"echo"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := runInput{sessionID: "test", execID: "test", retrieval: reader, toolAllow: tc.allow}
			set, _, _ := a.inventory(t.Context(), make(chan domain.TimelineEvent, 1), in)
			found := false
			for _, tool := range set {
				if tool.Def().Name == "karta_fetch_url" {
					found = true
				}
			}
			if found != tc.offered {
				t.Fatalf("offered=%t, want %t", found, tc.offered)
			}
		})
	}
	if !qualifyingWorkTool("karta_fetch_url") {
		t.Fatal("a successful source read must count as work")
	}
}
