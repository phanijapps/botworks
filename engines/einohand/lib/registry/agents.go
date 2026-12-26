package registry

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var agentPromptKindRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// AgentSpec is a declarative agent definition loaded from ~/.zbot/agents/*.yaml.
type AgentSpec struct {
	InheritedSoul         string                 `yaml:"-"`
	Type                  AgentType              `yaml:"type,omitempty"`
	WardDefault           bool                   `yaml:"ward_default,omitempty"`
	Name                  string                 `yaml:"name"`
	SystemPrompt          string                 `yaml:"system_prompt,omitempty"`
	Soul                  string                 `yaml:"-"`
	SoulRevision          string                 `yaml:"soul_revision,omitempty"`
	OperatingInstructions *OperatingInstructions `yaml:"operating_instructions,omitempty"`
	DefaultIfMissing      bool                   `yaml:"-"`
	RegistrationID        string                 `yaml:"registration_id,omitempty"`
	GenerativeUI          bool                   `yaml:"generative_ui,omitempty"`
	WardPrompt            bool                   `yaml:"ward_prompt,omitempty"`
	AlayaEnabled          *bool                  `yaml:"alaya_enabled,omitempty"`
	Prompt                string                 `yaml:"prompt,omitempty"`
	Model                 string                 `yaml:"model,omitempty"`
	Tools                 []string               `yaml:"tools,omitempty"`
	Description           string                 `yaml:"description,omitempty"`
	DisplayName           string                 `yaml:"display_name,omitempty"`
	MaxDepth              int                    `yaml:"max_depth,omitempty"`
	RequireToolUse        bool                   `yaml:"require_tool_use,omitempty"`
	RequiredToolGroups    [][]string             `yaml:"required_tool_groups,omitempty"`
	MaxOutputTokens       int                    `yaml:"max_output_tokens,omitempty"`
	ReasoningEffort       string                 `yaml:"reasoning_effort,omitempty"`

	// Workspace: each agent may own its own ward in the vault OR its own
	// local folder outside ~/.zbot (mutually exclusive). All agents share
	// Karta's common Alaya memory.
	Ward   string `yaml:"ward,omitempty"`
	Folder string `yaml:"folder,omitempty"`

	// Workflow configuration (strictly typed, zero `any`):
	PromptKind        string   `yaml:"prompt_kind,omitempty"`
	MaxSteps          int      `yaml:"max_steps,omitempty"`
	MaxParallel       int      `yaml:"max_parallel,omitempty"`
	AllowedSubagents  []string `yaml:"allowed_subagents,omitempty"`
	MemoryRecall      *bool    `yaml:"memory_recall,omitempty"`
	MemoryRecallLimit int      `yaml:"memory_recall_limit,omitempty"`
	Skills            *bool    `yaml:"skills,omitempty"`
	MCPs              []string `yaml:"mcps,omitempty"`
	Compaction        string   `yaml:"compaction,omitempty"`

	Path string `yaml:"-"`
}

// WantAlaya reports whether the agent may use shared Alaya memory and knowledge.
func (a AgentSpec) WantAlaya() bool {
	return a.AlayaEnabled == nil || *a.AlayaEnabled
}

// WantMemoryRecall reports whether shared Alaya recall should run for this agent.
func (a AgentSpec) WantMemoryRecall() bool {
	return a.WantAlaya() && (a.MemoryRecall == nil || *a.MemoryRecall)
}

// EffectiveMemoryRecallLimit returns the recall limit (default 8).
func (a AgentSpec) EffectiveMemoryRecallLimit() int {
	if a.MemoryRecallLimit > 0 {
		return a.MemoryRecallLimit
	}
	return 8
}

// WantSkills reports whether `karta skill` verbs are offered to this agent.
func (a AgentSpec) WantSkills() bool {
	return a.Skills == nil || *a.Skills
}

// Reasoning effort levels retained for legacy YAML parse compatibility.
const (
	EffortLow    = "low"
	EffortMedium = "medium"
	EffortHigh   = "high"
	EffortNone   = "none"
)

func validEffort(v string) bool {
	switch v {
	case "", EffortLow, EffortMedium, EffortHigh, EffortNone, "minimal", "xhigh", "max", "on", "off":
		return true
	}
	return false
}

func validAgentCompaction(v string) bool {
	switch v {
	case "", "default", "none", "clear", "input-guard":
		return true
	}
	return false
}

// ValidateAgentFolder expands a leading ~/ and verifies the folder is an
// absolute path strictly outside Karta's home directory AND not an ancestor
// containing Karta's home (blocking ~, /, and symlinks pointing into home).
// Fails closed on missing homeDir, symlink/stat errors, or existing non-dirs.
func ValidateAgentFolder(raw, homeDir string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", nil
	}
	if strings.TrimSpace(homeDir) == "" {
		return "", fmt.Errorf("folder %q cannot be validated without Karta home directory", raw)
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
		uh, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("folder: cannot resolve home directory: %w", err)
		}
		if p == "~" {
			p = uh
		} else {
			p = filepath.Join(uh, p[2:])
		}
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("folder must be an absolute path or start with ~/ (got %q)", raw)
	}
	clean := filepath.Clean(p)
	cleanHome := filepath.Clean(homeDir)
	if insideDir(cleanHome, clean) || insideDir(clean, cleanHome) {
		return "", fmt.Errorf("folder %q must be outside and not an ancestor of Karta home %q", raw, cleanHome)
	}
	realHome, errH := resolveExistingAncestors(cleanHome)
	if errH != nil {
		return "", fmt.Errorf("folder: cannot resolve Karta home %q: %w", cleanHome, errH)
	}
	realTarget, errT := resolveExistingAncestors(clean)
	if errT != nil {
		return "", fmt.Errorf("folder: cannot resolve %q: %w", raw, errT)
	}
	if insideDir(realHome, realTarget) || insideDir(realTarget, realHome) {
		return "", fmt.Errorf("folder %q resolves inside or as an ancestor of Karta home %q", raw, cleanHome)
	}
	// Never permit filesystem root (e.g. "/") or bare OS user home ("~").
	if filepath.Dir(realTarget) == realTarget {
		return "", fmt.Errorf("folder %q must not be the filesystem root", raw)
	}
	if uh, uerr := os.UserHomeDir(); uerr == nil && uh != "" {
		if realUH, rerr := resolveExistingAncestors(uh); rerr == nil && realTarget == realUH {
			return "", fmt.Errorf("folder %q must not be the user's entire home directory", raw)
		}
	}
	if fi, serr := os.Stat(realTarget); serr == nil {
		if !fi.IsDir() {
			return "", fmt.Errorf("folder %q exists and is not a directory", raw)
		}
	} else if !os.IsNotExist(serr) {
		return "", fmt.Errorf("folder %q: %w", raw, serr)
	}
	return realTarget, nil
}

func insideDir(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")
}

// resolveExistingAncestors resolves symlinks (including dangling symlinks
// whose target does not exist yet) for the deepest existing ancestor of path
// and reattaches any non-existent trailing segments.
func resolveExistingAncestors(p string) (string, error) {
	cur := filepath.Clean(p)
	var tail []string
	for hops := 0; hops < 40; hops++ {
		realPath, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				realPath = filepath.Join(realPath, tail[i])
			}
			return filepath.Clean(realPath), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		if target, lerr := os.Readlink(cur); lerr == nil {
			if !filepath.IsAbs(target) {
				base, berr := filepath.EvalSymlinks(filepath.Dir(cur))
				if berr != nil {
					return "", berr
				}
				target = filepath.Join(base, target)
			}
			cur = filepath.Clean(target)
			continue
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p), nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
	return "", fmt.Errorf("folder: too many symlink hops resolving %q", p)
}

// validateAgentSpec validates and normalizes an AgentSpec consistently across
// both YAML loading and daemon API mutations.
func validateAgentSpec(spec *AgentSpec, homeDir string) error {
	if strings.TrimSpace(spec.Name) == "" {
		return fmt.Errorf("agent name is required")
	}
	if len(spec.Name) > 128 {
		return fmt.Errorf("agent name exceeds 128 characters")
	}
	if len(spec.DisplayName) > 256 {
		return fmt.Errorf("display_name exceeds 256 characters")
	}
	if len(spec.Description) > 2048 {
		return fmt.Errorf("description exceeds 2048 characters")
	}
	if len(spec.Model) > 384 {
		return fmt.Errorf("model exceeds 384 characters")
	}
	if spec.WardPrompt && (spec.EffectiveType() != AgentWard || spec.Ward == "" || !validManagedAgentName(spec.Name)) {
		return fmt.Errorf("ward_prompt requires a ward agent with a valid name")
	}
	if len(spec.SystemPrompt) > agentBodyLimit {
		return fmt.Errorf("system_prompt exceeds %d bytes", agentBodyLimit)
	}
	if err := validateAuthoring(spec); err != nil {
		return err
	}
	if !validEffort(spec.ReasoningEffort) {
		return fmt.Errorf("reasoning_effort has unsupported value %q", spec.ReasoningEffort)
	}
	for _, group := range spec.RequiredToolGroups {
		if len(group) == 0 {
			return fmt.Errorf("required_tool_groups must contain nonempty groups of tool names")
		}
		for _, name := range group {
			if strings.TrimSpace(name) == "" {
				return fmt.Errorf("required_tool_groups must contain nonempty groups of tool names")
			}
		}
	}
	if spec.MaxOutputTokens < 0 || spec.MaxOutputTokens > 131072 {
		return fmt.Errorf("max_output_tokens must be between 0 and 131072")
	}
	if spec.MaxDepth < 0 {
		return fmt.Errorf("max_depth must be non-negative")
	}
	ward := strings.TrimSpace(spec.Ward)
	switch spec.Type {
	case "", AgentCompanion:
		if spec.WardDefault {
			return fmt.Errorf("ward_default requires a ward agent")
		}
	case AgentWard:
		if ward == "" {
			return fmt.Errorf("a ward agent requires a ward")
		}
	default:
		return fmt.Errorf("agent type must be ward or companion")
	}
	folder := strings.TrimSpace(spec.Folder)
	if ward != "" && folder != "" {
		return fmt.Errorf("ward and folder are mutually exclusive")
	}
	if ward != "" {
		if !validWardName(ward) {
			return fmt.Errorf("ward %q must be a plain non-hidden directory name (no path separators or control chars)", spec.Ward)
		}
		spec.Ward = ward
	}
	if folder != "" {
		if len(folder) > 1024 {
			return fmt.Errorf("folder exceeds 1024 characters")
		}
		resolved, ferr := ValidateAgentFolder(folder, homeDir)
		if ferr != nil {
			return ferr
		}
		spec.Folder = resolved
	}
	if len(spec.Tools) > 256 {
		return fmt.Errorf("tools exceeds 256 entries")
	}
	for _, t := range spec.Tools {
		if len(t) > 128 {
			return fmt.Errorf("tool name exceeds 128 characters")
		}
	}
	if len(spec.MCPs) > 128 {
		return fmt.Errorf("mcps exceeds 128 entries")
	}
	for _, m := range spec.MCPs {
		if len(m) > 128 {
			return fmt.Errorf("mcp server name exceeds 128 characters")
		}
	}
	if len(spec.AllowedSubagents) > 256 {
		return fmt.Errorf("allowed_subagents exceeds 256 entries")
	}
	for _, s := range spec.AllowedSubagents {
		if len(s) > 128 {
			return fmt.Errorf("allowed_subagents entry exceeds 128 characters")
		}
	}
	if spec.MaxSteps < 0 || spec.MaxSteps > 96 {
		return fmt.Errorf("max_steps must be between 0 and 96")
	}
	if spec.MaxParallel < 0 || spec.MaxParallel > 16 {
		return fmt.Errorf("max_parallel must be between 0 and 16")
	}
	if spec.MemoryRecallLimit < 0 || spec.MemoryRecallLimit > 64 {
		return fmt.Errorf("memory_recall_limit must be between 0 and 64")
	}
	if !validAgentCompaction(spec.Compaction) {
		return fmt.Errorf("compaction must be one of default, none, clear, input-guard (got %q)", spec.Compaction)
	}
	spec.PromptKind = strings.TrimSpace(spec.PromptKind)
	if len(spec.PromptKind) > 128 {
		return fmt.Errorf("prompt_kind exceeds 128 characters")
	}
	if spec.PromptKind != "" && !agentPromptKindRe.MatchString(spec.PromptKind) {
		return fmt.Errorf("prompt_kind must match [a-z][a-z0-9_]* (got %q)", spec.PromptKind)
	}
	return nil
}

// decodeAgentYAML strictly decodes one canonical YAML agent file, preserving
// explicit empty `tools: []` and `mcps: []` slices distinct from omitted nil,
// rejecting unknown fields, duplicate keys, and trailing YAML documents.
func decodeAgentYAML(raw []byte) (AgentSpec, error) {
	if len(raw) > agentFileLimit {
		return AgentSpec{}, fmt.Errorf("agent file exceeds %d bytes", agentFileLimit)
	}
	var spec AgentSpec
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&spec); err != nil {
		return AgentSpec{}, fmt.Errorf("decode: %w", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return AgentSpec{}, fmt.Errorf("decode: multiple YAML documents are not allowed")
	}
	if body := spec.OperatingInstructions; body != nil && body.SoulFileValue != nil {
		if spec.SoulRevision != "" {
			return AgentSpec{}, fmt.Errorf("choose either operating_instructions.soul or soul_revision")
		}
		spec.Soul = *body.SoulFileValue
		body.SoulFileValue = nil
	}
	return spec, nil
}

// loadAgents loads ~/.zbot/agents/*.yaml strictly (single canonical YAML format).
// Any leftover .md, .yml, or uppercase .YAML file is reported as an explicit
// LoadError rather than silently skipped.
func loadAgents(snap *Snapshot, dir string, errs *[]LoadError) {
	homeDir := filepath.Dir(dir)
	for _, e := range readKindDir(dir, KindAgent, errs) {
		if e.IsDir() || skipEntry(e.Name()) {
			continue
		}
		name := e.Name()
		path := filepath.Join(dir, name)
		ext := filepath.Ext(name)
		lowerExt := strings.ToLower(ext)
		if ext != ".yaml" {
			if lowerExt == ".md" || lowerExt == ".yml" || lowerExt == ".yaml" {
				addErr(errs, path, KindAgent, fmt.Errorf("unsupported agent file format %q — agents must use lowercase .yaml", ext))
			}
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			addErr(errs, path, KindAgent, ierr)
			continue
		}
		if !info.Mode().IsRegular() {
			addErr(errs, path, KindAgent, fmt.Errorf("agent file must be a regular file"))
			continue
		}
		if info.Size() > agentFileLimit {
			addErr(errs, path, KindAgent, fmt.Errorf("agent file exceeds %d bytes", agentFileLimit))
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			addErr(errs, path, KindAgent, err)
			continue
		}
		spec, err := decodeAgentYAML(raw)
		if err != nil {
			addErr(errs, path, KindAgent, err)
			continue
		}
		if err := validateAgentSpec(&spec, homeDir); err != nil {
			addErr(errs, path, KindAgent, err)
			continue
		}
		if err := loadAgentSoul(dir, &spec); err != nil {
			addErr(errs, path, KindAgent, fmt.Errorf("read agent Soul: %w", err))
			continue
		}
		spec.Path = path
		if existing, dup := snap.Agents[spec.Name]; dup {
			if len(snap.AgentConflicts[spec.Name]) == 0 {
				snap.AgentConflicts[spec.Name] = []string{existing.Path}
			}
			snap.AgentConflicts[spec.Name] = append(snap.AgentConflicts[spec.Name], path)
			addErr(errs, path, KindAgent, fmt.Errorf("duplicate agent name %q (keeping %s)", spec.Name, existing.Path))
			continue
		}
		if len(snap.Agents) >= agentCapacity {
			addErr(errs, path, KindAgent, fmt.Errorf("agent capacity %d exceeded; file overflows the managed list", agentCapacity))
			continue
		}
		snap.Agents[spec.Name] = spec
	}
	for _, agent := range snap.Agents {
		if agent.WardDefault {
			if _, err := snap.DefaultWardAgent(agent.Ward); err != nil {
				addErr(errs, agent.Path, KindAgent, err)
			}
		}
	}

}
