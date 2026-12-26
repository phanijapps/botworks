package registry

// The agent mutation family: strict validation, canonical YAML marshaling
// preserving tri-state `tools` and `mcps` (`nil` = all, `[]` = none), and
// atomic create / update (immutable name) / delete write paths serialized
// under reloadMu.

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"zbot/zh/domain"
)

// agentFileSpec is the canonical YAML file layout written to
// `~/.zbot/agents/<name>.yaml`. Using `*[]string` for Tools and MCPs ensures
// explicit empty slices (`tools: []`, `mcps: []`) serialize explicitly instead
// of being omitted and widening to "all" on reload.
type agentFileSpec struct {
	Type                  AgentType              `yaml:"type,omitempty"`
	WardDefault           bool                   `yaml:"ward_default,omitempty"`
	Name                  string                 `yaml:"name"`
	DisplayName           string                 `yaml:"display_name,omitempty"`
	Description           string                 `yaml:"description,omitempty"`
	Model                 string                 `yaml:"model,omitempty"`
	Ward                  string                 `yaml:"ward,omitempty"`
	Folder                string                 `yaml:"folder,omitempty"`
	PromptKind            string                 `yaml:"prompt_kind,omitempty"`
	Tools                 *[]string              `yaml:"tools,omitempty"`
	MCPs                  *[]string              `yaml:"mcps,omitempty"`
	Skills                *bool                  `yaml:"skills,omitempty"`
	MemoryRecall          *bool                  `yaml:"memory_recall,omitempty"`
	MemoryRecallLimit     int                    `yaml:"memory_recall_limit,omitempty"`
	Compaction            string                 `yaml:"compaction,omitempty"`
	MaxSteps              int                    `yaml:"max_steps,omitempty"`
	MaxParallel           int                    `yaml:"max_parallel,omitempty"`
	AllowedSubagents      []string               `yaml:"allowed_subagents,omitempty"`
	SystemPrompt          string                 `yaml:"system_prompt,omitempty"`
	SoulRevision          string                 `yaml:"soul_revision,omitempty"`
	OperatingInstructions *OperatingInstructions `yaml:"operating_instructions,omitempty"`
	RegistrationID        string                 `yaml:"registration_id,omitempty"`
	GenerativeUI          bool                   `yaml:"generative_ui,omitempty"`
	WardPrompt            bool                   `yaml:"ward_prompt,omitempty"`
	AlayaEnabled          *bool                  `yaml:"alaya_enabled,omitempty"`
	Prompt                string                 `yaml:"prompt,omitempty"`
	MaxDepth              int                    `yaml:"max_depth,omitempty"`
	RequireToolUse        bool                   `yaml:"require_tool_use,omitempty"`
	RequiredToolGroups    [][]string             `yaml:"required_tool_groups,omitempty"`
	MaxOutputTokens       int                    `yaml:"max_output_tokens,omitempty"`
	ReasoningEffort       string                 `yaml:"reasoning_effort,omitempty"`
}

func marshalAgentYAML(spec AgentSpec) ([]byte, error) {
	f := agentFileSpec{
		Type: spec.Type, WardDefault: spec.WardDefault,
		Name:                  spec.Name,
		DisplayName:           spec.DisplayName,
		Description:           spec.Description,
		Model:                 spec.Model,
		Ward:                  spec.Ward,
		Folder:                spec.Folder,
		PromptKind:            spec.PromptKind,
		Skills:                spec.Skills,
		MemoryRecall:          spec.MemoryRecall,
		MemoryRecallLimit:     spec.MemoryRecallLimit,
		Compaction:            spec.Compaction,
		MaxSteps:              spec.MaxSteps,
		MaxParallel:           spec.MaxParallel,
		AllowedSubagents:      spec.AllowedSubagents,
		SystemPrompt:          spec.SystemPrompt,
		SoulRevision:          spec.SoulRevision,
		OperatingInstructions: spec.OperatingInstructions,
		WardPrompt:            spec.WardPrompt,
		GenerativeUI:          spec.GenerativeUI,
		RegistrationID:        spec.RegistrationID,
		AlayaEnabled:          spec.AlayaEnabled,
		Prompt:                spec.Prompt,
		MaxDepth:              spec.MaxDepth,
		RequireToolUse:        spec.RequireToolUse,
		RequiredToolGroups:    spec.RequiredToolGroups,
		MaxOutputTokens:       spec.MaxOutputTokens,
		ReasoningEffort:       spec.ReasoningEffort,
	}
	if spec.SoulRevision == "" && spec.Soul != "" {
		body := OperatingInstructions{}
		if f.OperatingInstructions != nil {
			body = *f.OperatingInstructions
		}
		body.SoulFileValue = &spec.Soul
		f.OperatingInstructions = &body
	}
	if spec.Tools != nil {
		cp := make([]string, len(spec.Tools))
		copy(cp, spec.Tools)
		f.Tools = &cp
	}
	if spec.MCPs != nil {
		cp := make([]string, len(spec.MCPs))
		copy(cp, spec.MCPs)
		f.MCPs = &cp
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&f); err != nil {
		_ = enc.Close()
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	raw := buf.Bytes()
	if len(raw) > agentFileLimit {
		return nil, mutationErr(ErrInvalidManifest, "rendered agent YAML exceeds %d bytes", agentFileLimit)
	}
	return raw, nil
}

// AgentSetupManifestDigest binds a ward setup journal to the exact manifest
// the registry will publish. Call inside the validated prompt writer.
func AgentSetupManifestDigest(spec AgentSpec) (string, error) {
	if spec.WardPrompt {
		spec.SystemPrompt = ""
	}
	raw, err := marshalAgentYAML(spec)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}

// CreateAgent writes ~/.zbot/agents/<name>.yaml atomically with no-clobber
// semantics and publishes it immediately to the registry snapshot.
func (r *Registry) CreateAgent(spec AgentSpec) (AgentSpec, error) {
	return r.CreateAgentWithPrompt(spec, nil)
}

// AgentPromptWriter saves the instructions and returns a rollback for a failed manifest write.
type AgentPromptWriter func(AgentSpec) (func() error, error)

// CreateAgentWithPrompt persists ward-owned instructions before publishing the manifest.
func (r *Registry) CreateAgentWithPrompt(spec AgentSpec, writePrompt AgentPromptWriter) (AgentSpec, error) {
	return r.createAgent(spec, writePrompt, false)
}

// CreateAgentWithSetup runs the ward setup transaction even when the agent
// owns its instructions and has no ward-owned prompt.
func (r *Registry) CreateAgentWithSetup(spec AgentSpec, setup AgentPromptWriter) (AgentSpec, error) {
	return r.createAgent(spec, setup, true)
}

func (r *Registry) createAgent(spec AgentSpec, writePrompt AgentPromptWriter, setup bool) (AgentSpec, error) {
	if IsSystemAgent(spec.Name) {
		return AgentSpec{}, mutationErr(ErrProtected, "agent %q is a reserved system agent", spec.Name)
	}
	if !validManagedAgentName(spec.Name) {
		return AgentSpec{}, mutationErr(ErrInvalidName, "agent name %q must start with a lowercase letter and use only [a-z0-9-] (1-64 chars, not reserved)", spec.Name)
	}

	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	dir, err := r.kindDirLocked(KindAgent)
	if err != nil {
		return AgentSpec{}, err
	}
	if err := validateAgentSpec(&spec, filepath.Dir(dir)); err != nil {
		return AgentSpec{}, mutationErr(ErrInvalidManifest, "%v", err)
	}
	curSnap := r.snap.Load()
	if spec.DefaultIfMissing {
		spec.WardDefault = true
		for _, agent := range curSnap.Agents {
			if agent.Ward == spec.Ward && agent.WardDefault {
				spec.WardDefault = false
				break
			}
		}
	}
	if err := curSnap.checkAgentDefault(spec); err != nil {
		return AgentSpec{}, err
	}
	if spec.WardPrompt {
		for _, agent := range curSnap.Agents {
			if agent.Name != spec.Name && agent.Ward == spec.Ward && agent.WardPrompt {
				return AgentSpec{}, mutationErr(ErrInvalidManifest, "ward %q already has an agent using its system instructions", spec.Ward)
			}
		}
	}
	if len(curSnap.Agents) >= agentCapacity {
		return AgentSpec{}, mutationErr(ErrCapacity, "the agent list is full (%d)", agentCapacity)
	}
	if _, dup := curSnap.Agents[spec.Name]; dup {
		return AgentSpec{}, mutationErr(ErrDuplicateName, "an agent named %q already exists", spec.Name)
	}
	if paths := curSnap.AgentConflicts[spec.Name]; len(paths) > 0 {
		return AgentSpec{}, mutationErr(ErrDuplicateName, "agent %q has conflicting definitions on disk (%s)", spec.Name, strings.Join(paths, ", "))
	}
	spec.RegistrationID = rand.Text()
	var rollback func() error
	if spec.WardPrompt {
		rollback, err = prepareWardPrompt(&spec, writePrompt)
		if err != nil {
			return AgentSpec{}, err
		}
	} else if setup {
		rollback, err = writePrompt(spec)
		if err != nil {
			return AgentSpec{}, err
		}
	}
	raw, err := marshalAgentYAML(spec)
	if err != nil {
		var me *MutationError
		if errors.As(err, &me) {
			return AgentSpec{}, undoAgentPrompt(rollback, me)
		}
		return AgentSpec{}, undoAgentPrompt(rollback, mutationErr(ErrInvalidManifest, "encode: %v", err))
	}
	target, err := installNoClobber(dir, spec.Name+".yaml", raw)
	if err != nil {
		if errors.Is(err, errFileExists) {
			return AgentSpec{}, undoAgentPrompt(rollback, mutationErr(ErrDuplicateName, "the target file %s already exists", target))
		}
		return AgentSpec{}, undoAgentPrompt(rollback, r.ioFail(KindAgent, err))
	}
	newSnap := r.reloadKindLocked(KindAgent)
	created, ok := newSnap.Agents[spec.Name]
	if !ok {
		return AgentSpec{}, mutationErr(ErrIO, "agent written but did not load (see registry errors)")
	}
	return created, nil
}

// AgentUpdateOptions controls fields that must be resolved under the mutation lock.
type AgentUpdateOptions struct {
	PromptPatch           *AgentPromptPatch
	OperatingInstructions *OperatingInstructionsPatch
	Soul                  *string
	Revision              string
	GenerativeUI          *bool
	WardDefault           *bool
	ReasoningEffort       *string
	ValidateAssignment    func(AgentSpec) error
	WritePrompt           AgentPromptWriter
	KeepPrompt            bool
}

// UpdateAgent replaces the named agent's runtime-enforced fields wholesale at
// its existing YAML path while preserving any legacy read-only keys on disk.
// Agent names are immutable.
func (r *Registry) UpdateAgent(name string, next AgentSpec, options AgentUpdateOptions) (AgentSpec, error) {
	if IsSystemAgent(name) {
		return AgentSpec{}, mutationErr(ErrProtected, "agent %q is a protected system agent", name)
	}

	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	dir, err := r.kindDirLocked(KindAgent)
	if err != nil {
		return AgentSpec{}, err
	}
	if options.Revision != "" {
		r.reloadKindLocked(KindAgent)
	}
	curSnap := r.snap.Load()
	if paths := curSnap.AgentConflicts[name]; len(paths) > 0 {
		return AgentSpec{}, mutationErr(ErrDuplicateName, "agent %q is declared in multiple files (%s); resolve the duplicate on disk before updating", name, strings.Join(paths, ", "))
	}
	cur, ok := curSnap.Agents[name]
	if !ok {
		return AgentSpec{}, mutationErr(ErrNotFound, "agent %q does not exist", name)
	}
	if options.Revision != "" && options.Revision != AgentRevision(cur) {
		return AgentSpec{}, ErrAgentRevision
	}
	// Preserve immutable name and any legacy read-only keys not exposed on AgentUpdate.
	next.Name = cur.Name
	next.RegistrationID = cur.RegistrationID
	if next.RegistrationID == "" {
		next.RegistrationID = rand.Text()
	}
	if next.Type == "" {
		next.Type = cur.Type
	}
	if options.WardDefault != nil {
		next.WardDefault = *options.WardDefault
	} else {
		next.WardDefault = next.EffectiveType() == AgentWard && cur.WardDefault
	}
	next.Prompt = cur.Prompt
	next.WardPrompt = cur.WardPrompt
	if options.OperatingInstructions != nil {
		next.OperatingInstructions = options.OperatingInstructions.apply(cur.OperatingInstructions)
	} else if next.OperatingInstructions == nil {
		next.OperatingInstructions = cur.OperatingInstructions
	}
	if options.KeepPrompt && options.Revision != "" {
		next.SystemPrompt = cur.SystemPrompt
	}
	next.Soul, next.SoulRevision = cur.Soul, cur.SoulRevision
	if options.Soul != nil {
		next.Soul = *options.Soul
	}
	if options.PromptPatch != nil {
		prompt := options.PromptPatch.Apply(cur)
		if prompt.Soul != cur.Soul || prompt.PromptKind != cur.PromptKind ||
			(!cur.WardPrompt && prompt.SystemPrompt != cur.SystemPrompt) ||
			!sameInstructions(prompt.OperatingInstructions, cur.OperatingInstructions) {
			next.SoulRevision = ""
		}
		next.PromptKind, next.Soul, next.OperatingInstructions = prompt.PromptKind, prompt.Soul, prompt.OperatingInstructions
		if !options.KeepPrompt {
			next.SystemPrompt = prompt.SystemPrompt
		}
	} else if options.Soul != nil && next.Soul != cur.Soul {
		next.SoulRevision = ""
	}
	if options.GenerativeUI == nil {
		next.GenerativeUI = cur.GenerativeUI
	}
	if next.AlayaEnabled == nil {
		next.AlayaEnabled = cur.AlayaEnabled
	}
	if next.WardPrompt && next.Ward != cur.Ward {
		return AgentSpec{}, fmt.Errorf("%w: move the ward to change this agent's folder location", ErrAgentAssignment)
	}
	next.MaxDepth = cur.MaxDepth
	next.RequireToolUse = cur.RequireToolUse
	next.RequiredToolGroups = cur.RequiredToolGroups
	next.MaxOutputTokens = cur.MaxOutputTokens
	if options.ReasoningEffort == nil && next.Model == cur.Model {
		next.ReasoningEffort = cur.ReasoningEffort
	}

	if err := validateAgentSpec(&next, filepath.Dir(dir)); err != nil {
		return AgentSpec{}, mutationErr(ErrInvalidManifest, "%v", err)
	}
	if options.ValidateAssignment != nil {
		if err := options.ValidateAssignment(next); err != nil {
			return AgentSpec{}, err
		}
	}
	if err := curSnap.checkAgentDefault(next); err != nil {
		return AgentSpec{}, err
	}
	var rollback func() error
	if next.WardPrompt && !options.KeepPrompt {
		rollback, err = prepareWardPrompt(&next, options.WritePrompt)
		if err != nil {
			return AgentSpec{}, err
		}
	}
	raw, err := marshalAgentYAML(next)
	if err != nil {
		var me *MutationError
		if errors.As(err, &me) {
			return AgentSpec{}, undoAgentPrompt(rollback, me)
		}
		return AgentSpec{}, undoAgentPrompt(rollback, mutationErr(ErrInvalidManifest, "encode: %v", err))
	}
	if err := replaceFile(cur.Path, raw); err != nil {
		return AgentSpec{}, undoAgentPrompt(rollback, r.ioFail(KindAgent, err))
	}
	newSnap := r.reloadKindLocked(KindAgent)
	updated, ok := newSnap.Agents[name]
	if !ok {
		return AgentSpec{}, mutationErr(ErrIO, "agent updated but did not load (see registry errors)")
	}
	return updated, nil
}

// DeleteAgent removes the named agent's YAML file on disk and publishes
// immediately. Refuses system agents and ambiguous duplicate declarations.
func (r *Registry) DeleteAgent(name string) error {
	if IsSystemAgent(name) {
		return mutationErr(ErrProtected, "agent %q is a protected system agent", name)
	}

	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	if _, err := r.kindDirLocked(KindAgent); err != nil {
		return err
	}
	curSnap := r.snap.Load()
	if paths := curSnap.AgentConflicts[name]; len(paths) > 0 {
		return mutationErr(ErrDuplicateName, "agent %q is declared in multiple files (%s); resolve the duplicate on disk before deleting", name, strings.Join(paths, ", "))
	}
	cur, ok := curSnap.Agents[name]
	if !ok {
		return mutationErr(ErrNotFound, "agent %q does not exist", name)
	}
	if err := os.Remove(cur.Path); err != nil {
		if os.IsNotExist(err) {
			r.reloadKindLocked(KindAgent)
			return mutationErr(ErrNotFound, "agent %q was already removed on disk", name)
		}
		return r.ioFail(KindAgent, fmt.Errorf("remove %s: %w", cur.Path, err))
	}
	r.reloadKindLocked(KindAgent)
	return nil
}

func prepareWardPrompt(spec *AgentSpec, writer AgentPromptWriter) (func() error, error) {
	if writer == nil {
		return nil, mutationErr(ErrInvalidManifest, "ward prompt storage is unavailable")
	}
	rollback, err := writer(*spec)
	if errors.Is(err, domain.ErrWardPromptRevision) {
		return nil, err
	}
	if err != nil {
		return nil, mutationErr(ErrIO, "save ward prompt: %v", err)
	}
	spec.SystemPrompt = ""
	return rollback, nil
}

func undoAgentPrompt(rollback func() error, err error) error {
	if rollback != nil {
		return errors.Join(err, rollback())
	}
	return err
}
