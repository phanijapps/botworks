package modelrouting

import (
	"testing"

	"zbot/engine/einohand/lib/config"
	"zbot/zh/domain"
)

// Legacy daemon time limits stay readable in config but never reach a run;
// only the observation threshold, retrieval bounds and an operator's model-call
// limit become defaults, and a run's own limits override them.
func TestExecutionDefaultsIgnoreLegacyTimeLimits(t *testing.T) {
	t.Parallel()
	cfg := config.ExecutionConfig{
		GoalTimeoutMS: 180_000, ChildTimeoutMS: 20_000, ModelTimeoutMS: 180_000, // the former three-minute and 20-second defaults
		SlowObservationMS: 5_000, RetrievalTimeoutMS: 10_000, RetrievalAttemptsPerHost: 4, MaxModelCalls: 40,
	}
	defaults := ExecutionDefaults(cfg)
	if defaults.GoalTimeoutMS != 0 || defaults.ChildTimeoutMS != 0 || defaults.ModelTimeoutMS != 0 {
		t.Fatalf("legacy time limits leaked into run defaults: %+v", defaults)
	}
	if defaults.SlowObservationMS != 5_000 || defaults.RetrievalTimeoutMS != 10_000 || defaults.RetrievalAttemptsPerHost != 4 || defaults.MaxModelCalls != 40 {
		t.Fatalf("bounded retrieval, observation and the model-call limit must be kept: %+v", defaults)
	}
	resolved := defaults.Override(domain.GoalExecutionBudget{ModelTimeoutMS: 2_000, MaxModelCalls: 5})
	if resolved.ModelTimeoutMS != 2_000 || resolved.MaxModelCalls != 5 || resolved.GoalTimeoutMS != 0 || resolved.ChildTimeoutMS != 0 {
		t.Fatalf("an explicit run limit must win without reviving a legacy one: %+v", resolved)
	}
}
