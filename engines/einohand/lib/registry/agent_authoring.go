package registry

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const soulLimit = 32 << 10

// ErrAgentRevision reports an edit made against a stale agent revision.
var ErrAgentRevision = errors.New("the agent changed on disk; reopen it before saving")

// OperatingInstructions holds the structured sections authored for an agent.
type OperatingInstructions struct {
	SoulFileValue  *string `yaml:"soul,omitempty"`
	Goal           string  `yaml:"goal,omitempty"`
	Identity       string  `yaml:"identity,omitempty"`
	Procedure      string  `yaml:"procedure,omitempty"`
	Workflow       string  `yaml:"workflow,omitempty"`
	ToolsAndMemory string  `yaml:"tools_and_memory,omitempty"`
	Guardrails     string  `yaml:"guardrails,omitempty"`
	Verification   string  `yaml:"verification,omitempty"`
}

// MarshalYAML preserves Markdown bytes even when line breaks require escaping.
func (body OperatingInstructions) MarshalYAML() (any, error) {
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, field := range []struct{ key, value string }{
		{"goal", body.Goal}, {"identity", body.Identity}, {"procedure", body.Procedure},
		{"workflow", body.Workflow}, {"tools_and_memory", body.ToolsAndMemory},
		{"guardrails", body.Guardrails}, {"verification", body.Verification},
	} {
		if field.value != "" {
			appendMarkdown(node, field.key, field.value)
		}
	}
	if body.SoulFileValue != nil {
		appendMarkdown(node, "soul", *body.SoulFileValue)
	}
	return node, nil
}

func appendMarkdown(node *yaml.Node, key, value string) {
	scalar := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
	switch {
	case strings.ContainsAny(value, "\r\u0085\u2028\u2029\ufeff"):
		scalar.Style = yaml.DoubleQuotedStyle
	case strings.Contains(value, "\n"):
		scalar.Style = yaml.LiteralStyle
	}
	node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, scalar)
}

// AgentPromptPatch is the presence-aware projection used by preview and save.
type AgentPromptPatch struct {
	PromptKind, Soul, SystemPrompt *string
	Instructions                   *OperatingInstructionsPatch
}

// Apply merges edited prompt fields over a saved or prospective definition.
func (patch AgentPromptPatch) Apply(spec AgentSpec) AgentSpec {
	if patch.PromptKind != nil {
		spec.PromptKind = strings.TrimSpace(*patch.PromptKind)
	}
	if patch.Soul != nil {
		spec.Soul = *patch.Soul
	}
	if patch.SystemPrompt != nil {
		spec.SystemPrompt = *patch.SystemPrompt
	}
	if patch.Instructions != nil {
		spec.OperatingInstructions = patch.Instructions.apply(spec.OperatingInstructions)
	}
	return spec
}

// ValidatePromptFields applies the shared limits without requiring a saved agent.
func ValidatePromptFields(spec AgentSpec) error {
	if !utf8.ValidString(spec.Soul) || len(spec.Soul) > soulLimit {
		return fmt.Errorf("custom Soul must be up to %d bytes of UTF-8 Markdown", soulLimit)
	}
	if len(spec.SystemPrompt) > 256<<10 {
		return fmt.Errorf("system prompt exceeds 256 KiB")
	}
	if kind := strings.TrimSpace(spec.PromptKind); kind != "" && (len(kind) > 128 || !agentPromptKindRe.MatchString(kind)) {
		return fmt.Errorf("invalid prompt kind")
	}
	if body := spec.OperatingInstructions; body != nil {
		if len(body.Goal) > 2048 || len(body.Workflow) > 8192 || len(body.Guardrails) > 8192 ||
			len(body.Verification) > 8192 || len(body.Identity) > 8192 || len(body.Procedure) > 8192 || len(body.ToolsAndMemory) > 8192 {
			return fmt.Errorf("operating instructions exceed their size limits")
		}
	}
	return nil
}

// OperatingInstructionsPatch distinguishes omitted sections from explicit clears.
type OperatingInstructionsPatch struct {
	Goal, Identity, Procedure, Workflow, ToolsAndMemory, Guardrails, Verification *string
}

func (patch OperatingInstructionsPatch) apply(current *OperatingInstructions) *OperatingInstructions {
	var next OperatingInstructions
	if current != nil {
		next = *current
	}
	for _, section := range []struct{ value, dest *string }{
		{patch.Goal, &next.Goal}, {patch.Identity, &next.Identity}, {patch.Procedure, &next.Procedure},
		{patch.Workflow, &next.Workflow}, {patch.ToolsAndMemory, &next.ToolsAndMemory},
		{patch.Guardrails, &next.Guardrails}, {patch.Verification, &next.Verification},
	} {
		if section.value != nil {
			*section.dest = *section.value
		}
	}
	if current == nil && next == (OperatingInstructions{}) {
		return nil
	}
	return &next
}

// AuthoredPrompt renders the named agent’s persona and operating instructions.
func (spec AgentSpec) AuthoredPrompt() string {
	var sections []string
	if spec.Soul != "" {
		sections = append(sections, "## Soul\n\n"+spec.Soul)
	} else if spec.InheritedSoul != "" {
		sections = append(sections, spec.InheritedSoul)
	}
	if spec.SystemPrompt != "" {
		sections = append(sections, spec.SystemPrompt)
	}
	if instructions := spec.OperatingInstructions; instructions != nil {
		body := []string{"## Operating instructions"}
		for _, field := range []struct{ label, value string }{
			{"Goal", instructions.Goal}, {"Identity", instructions.Identity}, {"Procedure", instructions.Procedure},
			{"Workflow", instructions.Workflow}, {"Tools & memory", instructions.ToolsAndMemory},
			{"Guardrails", instructions.Guardrails}, {"Verification", instructions.Verification},
		} {
			if strings.TrimSpace(field.value) != "" {
				body = append(body, "### "+field.label+"\n\n"+field.value)
			}
		}
		if len(body) > 1 {
			sections = append(sections, strings.Join(body, "\n\n"))
		}
	}
	return strings.TrimSpace(strings.Join(sections, "\n\n"))
}

func validateAuthoring(spec *AgentSpec) error {
	if (spec.Soul != "" || spec.SoulRevision != "") && !validManagedAgentName(spec.Name) {
		return fmt.Errorf("an agent with a Soul requires a managed name")
	}
	if v := spec.SoulRevision; v != "" && (len(v) != 64 || strings.Trim(v, "0123456789abcdef") != "") {
		return fmt.Errorf("invalid Soul revision")
	}
	return ValidatePromptFields(*spec)
}

// AgentRevision covers the manifest and the actual Markdown read from disk.
func AgentRevision(spec AgentSpec) string {
	if spec.WardPrompt {
		spec.SystemPrompt = ""
	}
	raw, err := marshalAgentYAML(spec)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(append(append(raw, 0), spec.Soul...)))
}

func loadAgentSoul(dir string, spec *AgentSpec) error {
	if spec.SoulRevision == "" {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	path := filepath.Join(spec.Name, spec.SoulRevision, "SOUL.md")
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("SOUL.md must be a regular file")
	}
	file, err := openSoulFile(root, path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	info, err = file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("SOUL.md must be a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(file, soulLimit+1))
	if err != nil {
		return err
	}
	spec.Soul = string(raw)
	return validateAuthoring(spec)
}

func sameInstructions(a, b *OperatingInstructions) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// AgentForPreview reads a fresh isolated agent inventory without publishing it.
func (r *Registry) AgentForPreview(name, revision string) (AgentSpec, error) {
	r.reloadMu.RLock()
	defer r.reloadMu.RUnlock()
	dir, err := r.kindDirLocked(KindAgent)
	if err != nil {
		return AgentSpec{}, err
	}
	snapshot := emptySnapshot()
	var loadErrors []LoadError
	loadAgents(snapshot, dir, &loadErrors)
	if len(snapshot.AgentConflicts[name]) != 0 {
		return AgentSpec{}, ErrAgentRevision
	}
	spec, ok := snapshot.Agents[name]
	if !ok {
		if _, existed := r.snap.Load().Agents[name]; existed {
			return AgentSpec{}, ErrAgentRevision
		}
		return AgentSpec{}, mutationErr(ErrNotFound, "agent %q does not exist", name)
	}
	if revision != AgentRevision(spec) {
		return AgentSpec{}, ErrAgentRevision
	}
	return spec, nil
}
