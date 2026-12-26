package wards

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// ReadLocalOnly fails closed on an unreadable or malformed existing config.
func ReadLocalOnly(wardDir string) (bool, error) {
	body, err := os.ReadFile(filepath.Join(wardDir, ".zbot", "config.yaml"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("ward model policy: %w", err)
	}
	var cfg struct {
		LocalOnly bool `yaml:"local_only"`
	}
	if err := yaml.Unmarshal(body, &cfg); err != nil {
		return false, fmt.Errorf("ward model policy: %w", err)
	}
	return cfg.LocalOnly, nil
}
