package config

import "testing"

func TestExecutionConfigDefaultsAndValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cfg   ExecutionConfig
		valid bool
		goal  int
	}{
		{"legacy", ExecutionConfig{}, true, 0},
		{"override", ExecutionConfig{GoalTimeoutMS: 12_000}, true, 12_000},
		{"negative", ExecutionConfig{ChildTimeoutMS: -1}, false, 0},
		{"too many attempts", ExecutionConfig{RetrievalAttemptsPerHost: 11}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := applyExecutionDefaults(&tc.cfg, "config.yaml")
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%t err=%v", tc.valid, err)
			}
			if tc.valid && (tc.cfg.GoalTimeoutMS != tc.goal || tc.cfg.ChildTimeoutMS != 0 || tc.cfg.ModelTimeoutMS != 0 || tc.cfg.SlowObservationMS != 60_000 || tc.cfg.RetrievalTimeoutMS != 30_000 || tc.cfg.RetrievalAttemptsPerHost != 10) {
				t.Fatalf("defaults: %+v", tc.cfg)
			}
		})
	}
}

func TestDelegationParallelLimitDefaultsAndValidation(t *testing.T) {
	paths := NewPaths(t.TempDir())
	writeConfig(t, paths, "engine: eino\nserver:\n  address: 127.0.0.1:9999\n")
	cfg, err := Load(paths)
	if err != nil || cfg.Delegation.MaxParallelChildren != 3 {
		t.Fatalf("legacy default: %+v %v", cfg.Delegation, err)
	}
	writeConfig(t, paths, "engine: eino\nserver:\n  address: 127.0.0.1:9999\ndelegation:\n  max_parallel_children: 1\n")
	cfg, err = Load(paths)
	if err != nil || cfg.Delegation.MaxParallelChildren != 1 {
		t.Fatalf("rollback switch: %+v %v", cfg.Delegation, err)
	}
	writeConfig(t, paths, "engine: eino\nserver:\n  address: 127.0.0.1:9999\ndelegation:\n  max_parallel_children: 17\n")
	if _, err := Load(paths); err == nil {
		t.Fatal("out-of-range limit accepted")
	}
}
