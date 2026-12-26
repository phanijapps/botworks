package skillhub

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"zbot/engine/einohand/lib/registry"
)

//go:embed starter-pack.json
var starterPack []byte

// StarterSkill is an original, bundled Botworks workflow with a source reference.
type StarterSkill struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Source      string `json:"source"`
	RuntimeNote string `json:"runtime_note"`
	Workflow    string `json:"workflow"`
}

// StarterCollection groups the starter workflows for initial selection.
type StarterCollection struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Icon        string         `json:"icon"`
	Recommended bool           `json:"recommended"`
	Skills      []StarterSkill `json:"skills"`
}

// StarterCollections returns the embedded release catalog without external I/O.
func StarterCollections() ([]StarterCollection, error) {
	var collections []StarterCollection
	if err := json.Unmarshal(starterPack, &collections); err != nil {
		return nil, err
	}
	return collections, nil
}

// StarterFiles constructs the exact local bundle consumed by InstallSkill.
func StarterFiles(skill StarterSkill) []registry.SkillFile {
	body := fmt.Sprintf("---\nname: %s\ndescription: %q\n---\n\n# %s\n\n%s\n\n", skill.Name, skill.Description, skill.Label, skill.Workflow)
	if skill.RuntimeNote != "" {
		body += "Runtime: " + skill.RuntimeNote + " Check availability before work. Do not install or download dependencies without explicit approval.\n\n"
	}
	body += "Use only the current authorized inputs and workspace. For a requested deliverable, save a new file and use the existing `karta artifact publish PATH --json '{\"title\":\"Title\"}'` capability when available. Do not overwrite originals, silently perform external actions, or claim success without verification.\n\n"
	body += "Provenance: original Botworks starter workflow, version 1. Source checked for capability inspiration: " + strings.TrimSpace(skill.Source) + ".\n"
	return []registry.SkillFile{{Path: "SKILL.md", Mode: 0o644, Data: []byte(body)}}
}
