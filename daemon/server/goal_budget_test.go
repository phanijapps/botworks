package server

import (
	"testing"

	"zbot/daemon/server/apigen"
)

func TestGoalBudgetInputValidation(t *testing.T) {
	zero, valid, large := 0, 2000, 86_400_001
	for _, tc := range []struct {
		name  string
		in    *apigen.GoalExecutionBudget
		valid bool
	}{
		{"legacy", nil, true},
		{"valid", &apigen.GoalExecutionBudget{GoalTimeoutMs: &valid, ModelTimeoutMs: &valid}, true},
		{"zero model timeout", &apigen.GoalExecutionBudget{ModelTimeoutMs: &zero}, false},
		{"explicit zero", &apigen.GoalExecutionBudget{GoalTimeoutMs: &zero}, false},
		{"over limit", &apigen.GoalExecutionBudget{GoalTimeoutMs: &large}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := goalBudget(tc.in)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%t err=%v", tc.valid, err)
			}
		})
	}
}
