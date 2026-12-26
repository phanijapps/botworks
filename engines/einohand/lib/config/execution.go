package config

import "fmt"

// ExecutionConfig sets daemon defaults for goal and child deadlines and
// bounded read-only retrieval. Legacy time-limit fields remain readable;
// only limits supplied on a run are enforced. Retrieval defaults still apply.
type ExecutionConfig struct {
	GoalTimeoutMS            int `yaml:"goal_timeout_ms"`
	ChildTimeoutMS           int `yaml:"child_timeout_ms"`
	ModelTimeoutMS           int `yaml:"model_timeout_ms"`
	SlowObservationMS        int `yaml:"slow_observation_ms"`
	RetrievalTimeoutMS       int `yaml:"retrieval_timeout_ms"`
	RetrievalAttemptsPerHost int `yaml:"retrieval_attempts_per_host"`
	MaxModelCalls            int `yaml:"max_model_calls,omitempty"`
}

func defaultExecutionConfig() ExecutionConfig {
	return ExecutionConfig{SlowObservationMS: 60_000, RetrievalTimeoutMS: 30_000, RetrievalAttemptsPerHost: 10}
}

func applyExecutionDefaults(c *ExecutionConfig, path string) error {
	defaults := defaultExecutionConfig()
	fields := []struct {
		name          string
		value         *int
		fallback, max int
	}{
		{"goal_timeout_ms", &c.GoalTimeoutMS, defaults.GoalTimeoutMS, 86_400_000},
		{"child_timeout_ms", &c.ChildTimeoutMS, defaults.ChildTimeoutMS, 86_400_000},
		{"model_timeout_ms", &c.ModelTimeoutMS, defaults.ModelTimeoutMS, 3_600_000},
		{"slow_observation_ms", &c.SlowObservationMS, defaults.SlowObservationMS, 86_400_000},
		{"retrieval_timeout_ms", &c.RetrievalTimeoutMS, defaults.RetrievalTimeoutMS, 3_600_000},
		{"retrieval_attempts_per_host", &c.RetrievalAttemptsPerHost, defaults.RetrievalAttemptsPerHost, 10},
		{"max_model_calls", &c.MaxModelCalls, 0, 1000},
	}
	for _, field := range fields {
		if *field.value < 0 || *field.value > field.max {
			return fmt.Errorf("config: %s: execution.%s must be between 0 and %d", path, field.name, field.max)
		}
		if *field.value == 0 {
			*field.value = field.fallback
		}
	}
	return nil
}
