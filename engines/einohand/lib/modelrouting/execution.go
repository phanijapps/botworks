package modelrouting

import (
	"zbot/engine/einohand/lib/config"
	"zbot/zh/domain"
)

// ExecutionDefaults keeps retrieval bounded without applying legacy daemon time
// limits to model or agent work. Per-run overrides are applied by the wrapper.
func ExecutionDefaults(cfg config.ExecutionConfig) domain.GoalExecutionBudget {
	return domain.GoalExecutionBudget{SlowObservationMS: cfg.SlowObservationMS, RetrievalTimeoutMS: cfg.RetrievalTimeoutMS,
		RetrievalAttemptsPerHost: cfg.RetrievalAttemptsPerHost, MaxModelCalls: cfg.MaxModelCalls}
}
