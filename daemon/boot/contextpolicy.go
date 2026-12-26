package boot

// The context-policy seam, wired (37): the composition root maps the models
// `compaction.freehand_models` names to the policies that exist (today the
// standard policy, `compaction.One` since 39), and both planes — the engine
// before every send, Quick Chat before every round — ask that mapping.
// A name that is no policy yet is said once at boot; the default policy applies.

import (
	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/config"
)

func contextPoliciesFor(cfg config.CompactionConfig, known map[string]compaction.ContextPolicy, logf func(string, ...any)) func(provider, modelID string) compaction.ContextPolicy {
	return compaction.PoliciesFromConfig(cfg, known, logf).For
}
