package eino

import "testing"

func TestReviewVerdictRequiresCompleteSupportedGoal(t *testing.T) {
	packet := EvidenceReviewPacket{Criteria: []EvidenceReviewCriterion{{ID: "c1", EvidenceRefs: []string{"source"}}}}
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{`{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":["source"]}]}`, true},
		{`{"goal_covered":false,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":["source"]}]}`, false},
		{`{"goal_covered":true,"no_conflicts":false,"criteria":[{"id":"c1","supported":true,"evidence_refs":["source"]}]}`, false},
		{`{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":["other"]}]}`, false},
		{`{"goal_covered":true,"no_conflicts":true,"criteria":[]}`, false},
		{`{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":["source"]}]} {}`, false},
	} {
		if (validateReviewVerdict(tc.raw, packet) == nil) != tc.valid {
			t.Fatalf("verdict=%s", tc.raw)
		}
	}
}
