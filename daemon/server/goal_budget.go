package server

import (
	"fmt"

	"zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

func goalBudget(input *apigen.GoalExecutionBudget) (domain.GoalExecutionBudget, error) {
	var out domain.GoalExecutionBudget
	if input == nil {
		return out, nil
	}
	for _, field := range []struct {
		name string
		src  *int
		dst  *int
	}{
		{"goal_timeout_ms", input.GoalTimeoutMs, &out.GoalTimeoutMS},
		{"child_timeout_ms", input.ChildTimeoutMs, &out.ChildTimeoutMS},
		{"model_timeout_ms", input.ModelTimeoutMs, &out.ModelTimeoutMS},
		{"retrieval_timeout_ms", input.RetrievalTimeoutMs, &out.RetrievalTimeoutMS},
		{"retrieval_attempts_per_host", input.RetrievalAttemptsPerHost, &out.RetrievalAttemptsPerHost},
		{"max_model_calls", input.MaxModelCalls, &out.MaxModelCalls},
	} {
		if field.src != nil {
			if *field.src < 1 {
				return out, fmt.Errorf("%s must be positive", field.name)
			}
			*field.dst = *field.src
		}
	}
	return out, out.Validate()
}
