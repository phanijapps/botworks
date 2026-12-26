package intent

// The intent-analyst agent binding (intent-analyst-agent S1): the
// analyst is a real registry agent — a seeded, user-owned spec whose
// rubric is referenced by prompt name and whose model can be
// overridden per-agent — and a host-run decision step (never a tool
// loop, never delegable). This file holds the binding and the
// daemon-managed settings file the Settings card writes; the wrapper
// composes both into the model precedence chain.

import (
	"strings"

	"zbot/shard/engine/config"
	"zbot/shard/engine/registry"
)

// AnalystAgentName is the reserved roster name of the intent analyst.
const AnalystAgentName = registry.SystemAgentIntentAnalyst

// intentPromptName is the seeded rubric the analyst references
// (config/prompts/intent-analysis.md; the embedded default mirrors it).
const intentPromptName = "intent-analysis"

// Settings aliases the intent-analyst's settings, which live in zh/config:
// the daemon-managed settings file is the harness's to own, the analyzer
// (this shard) consumes it. Aliased so analyzer-side callers keep the name.
type Settings = config.IntentSettings

// ApplySettings wires the settings' bounds and effort onto an analyzer.
// (A plain function: methods cannot be defined on an aliased type.)
func ApplySettings(s Settings, a *Analyzer) {
	a.Deadline = s.Deadline()
	a.MaxAttempts = s.Attempts()
	a.ReasoningEffort = s.ReasoningEffort
}

// cutQualified splits "provider/model" (either may be empty).
func cutQualified(q string) (provider, model string) {
	p, m, _ := strings.Cut(q, "/")
	return strings.TrimSpace(p), strings.TrimSpace(m)
}
