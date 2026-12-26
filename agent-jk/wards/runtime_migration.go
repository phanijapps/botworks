package wards

import (
	"errors"
	"os"
	"path/filepath"
)

// MigrateWardInstructions moves the single active agent's old prompt to its
// ward-wide location. The daemon establishes that the agent owns the ward.
func (v *Vault) MigrateWardInstructions(ward, agent string) error {
	if v.locations == nil || v.locations.move == nil {
		return nil
	}
	if _, available := v.WardDir(ward); !available {
		return nil
	}
	legacy, err := legacyAgentPromptPath(agent)
	if err != nil {
		return err
	}
	root, err := v.runtimeRoot(ward, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Lstat(wardInstructionsFile); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := readRuntimeFile(root, legacy, wardPromptLimit); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := ensureRuntimeDir(root, "skills"); err != nil {
		return err
	}
	if err := v.locations.move(filepath.Join(root.Name(), legacy), filepath.Join(root.Name(), wardInstructionsFile)); !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}
