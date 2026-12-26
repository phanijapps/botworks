package config

import "log"

// CompactionConfig carries the token budgets consumed by the compactor.
type CompactionConfig struct {
	// MaxContextTokens and ReserveOutputTokens are DEPRECATED (2026-12-01)
	// and ignored: a model's window comes from model_limits.yaml → the
	// provider → the built-in table → 128K, minus a 64K reserve (or the
	// entry's own). Load() warns when either is still set so the operator
	// can remove them; they no longer fail loading.
	MaxContextTokens    int `yaml:"max_context_tokens"`
	ReserveOutputTokens int `yaml:"reserve_output_tokens"`
	// Summarizer and ToolResultCap: the in-run context budget
	// (context_budget.go).
	Summarizer    string `yaml:"summarizer,omitempty"`
	ToolResultCap int    `yaml:"tool_result_cap,omitempty"`
	// FreehandModels (37) names the context policy per model —
	// `provider/model-id: policy` — the loop consults before every send.
	// Read today; a name that is no policy yet is said once at boot and
	// the input guard applies (the owner's policies join later).
	FreehandModels map[string]string `yaml:"freehand_models,omitempty"`
}

// warnDeprecatedTokenKnobs tells the operator that the two compaction
// token knobs are ignored (2026-12-01): a model's window now comes from
// model_limits.yaml → the provider → the built-in table → 128K, minus a
// 64000 reserve. They still load so an existing config.yaml never fails;
// the warning names what to remove.
func warnDeprecatedTokenKnobs(cfg Config) {
	if cfg.Compaction.MaxContextTokens != 0 || cfg.Compaction.ReserveOutputTokens != 0 {
		log.Printf("config: compaction.max_context_tokens / reserve_output_tokens are deprecated and ignored; a model's window now comes from config/providers/model_limits.yaml (or the built-in table), minus a 64000 output reserve — remove the two keys")
	}
}
