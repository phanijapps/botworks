package config

// The retired keys (30, 38d): parsed so the strict decoder spares the
// homes that carry them, named for the one boot notice, never read. A
// retired knob's old words are not validated — nobody's to refuse.

// IntentConfig is the retired `intent_analysis:` section (38d): parsed so a
// home that still carries it loads, named by RetiredConfigKeys, never read.
type IntentConfig struct {
	Enabled *bool  `yaml:"enabled,omitempty"`
	Model   string `yaml:"model,omitempty"`
}

// RetiredConfigKeys names the retired keys a home still carries, for the
// one boot notice: `engine` and `engine_loop` (30), `intent_analysis` and
// `skills.injection` (38d). Parsed so the strict decoder spares the homes
// that carry them; nothing reads their values.
func (c Config) RetiredConfigKeys() []string {
	var keys []string
	if c.Engine != "" {
		keys = append(keys, "engine")
	}
	if c.EngineLoop != "" {
		keys = append(keys, "engine_loop")
	}
	if c.Intent.Enabled != nil || c.Intent.Model != "" {
		keys = append(keys, "intent_analysis")
	}
	if c.Skills.Injection != "" {
		keys = append(keys, "skills.injection")
	}
	return keys
}
