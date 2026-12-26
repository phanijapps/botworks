package wards

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"zbot/zh/domain"
)

// A ward's SYSTEM_INSTRUCTIONS.md is its agent's definition, compiled — unless
// the operator has written ward rules of their own there.
//
// Before this (2026-12-22): setup seeded the file with a placeholder for an
// authored agent ("Use the selected agent's operating instructions…") because
// the instructions live in the registry, and nothing ever replaced it — the
// legacy migration (runtime_migration.go) is for file-backed agents only. So
// one ward carried a 97-byte placeholder next to a 2.5 KB agent
// definition, and every run's prompt handed the model that placeholder back
// as "ward rules" to follow. Now the ward's agent is compiled into the file
// at setup, at boot and whenever the agent changes; the daemon writes only
// what is its to write (domain.WardInstructionsReplaceable); and a compiled
// file — or the placeholder — contributes nothing to a prompt.

// CompileWardInstructions writes the agent's compiled definition into the
// ward's SYSTEM_INSTRUCTIONS.md when the file is the daemon's to write:
// absent, the setup placeholder, or a previous compile. An operator-edited
// file is left exactly as it is. Reports whether it wrote.
func (v *Vault) CompileWardInstructions(ward, agent, prompt string) (bool, error) {
	if strings.TrimSpace(prompt) == "" {
		return false, nil // nothing to compile: a ward with no authored agent keeps what it has
	}
	if _, known := v.WardDir(ward); !known {
		return false, nil // a ward the vault does not know has nothing to compile
	}
	root, err := v.runtimeRoot(ward, false)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil // no runtime dir yet: setup seeds it
	}
	if err != nil {
		return false, err
	}
	defer root.Close()
	current, err := readRuntimeFile(root, wardInstructionsFile, wardPromptLimit)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if !domain.WardInstructionsReplaceable(string(current)) {
		return false, nil // the operator's ward rules: never overwritten
	}
	body := domain.CompiledWardInstructions(agent, prompt)
	if body == string(current) {
		return false, nil
	}
	if err := writeRuntimeFile(root, wardInstructionsFile, []byte(body), false); err != nil {
		return false, fmt.Errorf("ward %s: compile instructions from agent %s: %w", ward, agent, err)
	}
	return true, nil
}
