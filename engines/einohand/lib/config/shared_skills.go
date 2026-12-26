package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"zbot/engine/einohand/lib/noclobber"
)

type sharedSkillPreference struct {
	Enabled bool `json:"enabled"`
}

// SharedSkillDirectory returns the OS-user library independently of its
// discovery setting, for identifying and protecting existing aliases.
func SharedSkillDirectory() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".agents", "skills")
}

// SharedSkillSource resolves the OS user's library; isolated daemon homes
// opt in explicitly rather than inheriting the operator's skills.
func SharedSkillSource(home string) (string, bool, error) {
	osHome, err := os.UserHomeDir()
	if err != nil {
		return "", false, err
	}
	root := filepath.Join(osHome, ".agents", "skills")
	enabled := filepath.Clean(home) == filepath.Join(osHome, ".zbot")
	raw, err := os.ReadFile(filepath.Join(home, "config", "skill-sources.json"))
	if errors.Is(err, os.ErrNotExist) {
		return root, enabled, nil
	}
	if err != nil {
		return root, false, err
	}
	var pref sharedSkillPreference
	if err := json.Unmarshal(raw, &pref); err != nil {
		return root, false, err
	}
	return root, pref.Enabled, nil
}

// SaveSharedSkillSource atomically persists the operator's choice.
func SaveSharedSkillSource(home string, enabled bool) error {
	raw, err := json.Marshal(sharedSkillPreference{Enabled: enabled})
	if err != nil {
		return err
	}
	return noclobber.ReplaceFile(filepath.Join(home, "config", "skill-sources.json"), raw)
}
