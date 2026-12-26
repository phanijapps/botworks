package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The intent-analyst's settings: a daemon-managed file the card writes
// (Settings → Advanced → Intent Analysis) — the model selection plus the
// advanced fields edited there. It lives in config because the server
// reads and exposes it and the harness owns the file; the analyzer (in the
// engine shard) consumes it. No token knobs.

// IntentSettingsFileName is the daemon-managed settings file the card
// writes (Settings → Advanced → Intent Analysis): the model selection
// plus the advanced fields edited in the file. No token knobs.
const IntentSettingsFileName = "intent-analysis.json"

// IntentSettings are the intent-analyst's settings.
type IntentSettings struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	// ReasoningEffort is sent as reasoning_effort when set. Unset:
	// glm-5.3* gets "low" (the rig-preflight evidence), other models
	// nothing — their provider default.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// DeadlineSeconds optionally bounds the whole decision (default: no deadline).
	DeadlineSeconds int `json:"deadline_seconds,omitempty"`
	// MaxAttempts counts completions including correction retries
	// (default 3).
	MaxAttempts int `json:"max_attempts,omitempty"`
}

// DefaultIntentDeadline and DefaultIntentAttempts are the shipped bounds.
const (
	DefaultIntentDeadline = time.Duration(0)
	DefaultIntentAttempts = 3
)

// Selected reports whether the card names a model.
func (s IntentSettings) Selected() bool { return s.Provider != "" && s.Model != "" }

// Qualified returns the selection as "provider/model" ("" when none).
func (s IntentSettings) Qualified() string {
	if !s.Selected() {
		return ""
	}
	return s.Provider + "/" + s.Model
}

// Deadline bounds the decision (the default when unset or absurd).
func (s IntentSettings) Deadline() time.Duration {
	if s.DeadlineSeconds > 0 {
		return time.Duration(s.DeadlineSeconds) * time.Second
	}
	return DefaultIntentDeadline
}

// Attempts bounds the completions (the default when unset or absurd).
func (s IntentSettings) Attempts() int {
	if s.MaxAttempts > 0 {
		return s.MaxAttempts
	}
	return DefaultIntentAttempts
}

// ReadIntentSettings reads ~/.zbot/config/intent-analysis.json; an absent or
// broken file is the zero value (nothing selected, every default).
func ReadIntentSettings(configDir string) IntentSettings {
	var s IntentSettings
	if raw, err := os.ReadFile(filepath.Join(configDir, IntentSettingsFileName)); err == nil {
		_ = json.Unmarshal(raw, &s)
	}
	s.Provider = strings.TrimSpace(s.Provider)
	s.Model = strings.TrimSpace(s.Model)
	return s
}
