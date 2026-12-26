package sysprompt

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

	"zbot/engine/einohand/lib/registry"
)

// Prompt kinds (27; one engine since 31): one YAML array per prompt kind under
// config/prompts/kinds/, each entry `key: value`. The key names the tag
// (`name[!]`: `!` marks a section that must resolve; no engine prefix —
// one engine, 31). The value is
// a prompt file stem (role.md), `$input` (a section the caller fills at
// request time; empty skips the section; `$` needs no quotes in YAML,
// `@` does) or inline text after `|`. A kind
// renders as `<name>…</name>` in array order — one mechanism where there
// were three (a config struct with headings, the analyst's hard-coded
// paragraph, and a marker placed by an option).

// Kind is one prompt kind: its name (the file stem) and its sections.
type Kind struct {
	Name     string
	Sections []Section
}

// Section is one entry of a kind.
type Section struct {
	Name     string // the tag
	Required bool   // `!`
	File     string // a prompt file stem (static)
	Input    string // an input name (dynamic)
	Text     string // inline text (static)
}

// Inputs are the dynamic sections' builders by input name: an empty
// result skips the section, an error fails the compose.
type Inputs map[string]func() (string, error)

// AgentSoulMode chooses whether a named agent inherits the kind's Soul or
// supplies it in its own authored prompt.
const AgentSoulMode = "__agent_soul_mode"

// KindError is a typed compose failure naming the kind, the section and
// the file or input.
type KindError struct {
	Kind, Section, Detail string
}

func (e *KindError) Error() string {
	return fmt.Sprintf("sysprompt: kind %q section %q: %s", e.Kind, e.Section, e.Detail)
}

var (
	kindNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	keyRe      = regexp.MustCompile(`^([a-z][a-z0-9_-]*)(!?)$`)
	fileStemRe = regexp.MustCompile(`^[a-z0-9_-]+(?:\.md)?$`)
)

// The kinds directory under a prompts directory, and the two kinds the
// product composes (boot requires them; a home may add more — an old
// home's `intent_analysis.yaml` is carried by the migration and rendered
// by nobody).
const (
	KindDirName   = "kinds"
	KindQuickChat = "quick_chat"
	KindResearch  = "research"
)

// KindsDir is the kinds directory under a prompts directory.
func KindsDir(promptsDir string) string { return filepath.Join(promptsDir, KindDirName) }

// LoadKinds reads every `<kind>.yaml` in dir (none when the directory is
// absent). A malformed file is a typed error.
func LoadKinds(dir string) (map[string]Kind, error) {
	out := map[string]Kind{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".yaml")
		if !kindNameRe.MatchString(name) {
			return nil, &KindError{Kind: name, Detail: "a kind file is named <kind>.yaml (lowercase letters, digits, _)"}
		}
		k, err := LoadKind(dir, name)
		if err != nil {
			return nil, err
		}
		out[name] = k
	}
	return out, nil
}

// LoadKind reads and validates one kind file.
func LoadKind(dir, name string) (Kind, error) {
	if !kindNameRe.MatchString(name) {
		return Kind{}, &KindError{Kind: name, Detail: "invalid kind name (want [a-z][a-z0-9_]*)"}
	}
	path := filepath.Join(dir, name+".yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return Kind{}, &KindError{Kind: name, Detail: "cannot read " + path + ": " + err.Error()}
	}
	return ParseKind(name, raw)
}

// ParseKind validates a kind's YAML: an array of `key: value` entries
// (the translator of a retired selection checks what it writes with it).
func ParseKind(name string, raw []byte) (Kind, error) {
	path := name + ".yaml"
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return Kind{}, &KindError{Kind: name, Detail: path + ": a kind is a YAML array of `key: value` entries (the file is empty)"}
		}
		return Kind{}, &KindError{Kind: name, Detail: path + ": " + err.Error()}
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return Kind{}, &KindError{Kind: name, Detail: path + ": one document per kind file"}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.SequenceNode {
		return Kind{}, &KindError{Kind: name, Detail: path + ": a kind is a YAML array of `key: value` entries"}
	}
	k := Kind{Name: name}
	for i, item := range doc.Content[0].Content {
		if item.Kind != yaml.MappingNode || len(item.Content) != 2 {
			return Kind{}, &KindError{Kind: name, Detail: fmt.Sprintf("%s: entry %d must be exactly one `key: value`", path, i+1)}
		}
		{
			key, value := item.Content[0].Value, item.Content[1]
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" { // a bare null/true/123 is not a value
				return Kind{}, &KindError{Kind: name, Section: key, Detail: "needs a value: a prompt file, `$input`, or text after `|` (" + path + ")"}
			}
			literal := value.Style == yaml.LiteralStyle || value.Style == yaml.FoldedStyle
			s, err := parseSection(name, key, strings.TrimSpace(value.Value), path, literal)
			if err != nil {
				return Kind{}, err
			}
			// a tag renders once
			for _, prev := range k.Sections {
				if prev.Name == s.Name {
					return Kind{}, &KindError{Kind: name, Section: s.Name, Detail: "the key repeats in " + path}
				}
			}
			k.Sections = append(k.Sections, s)
		}
	}
	if len(k.Sections) == 0 {
		return Kind{}, &KindError{Kind: name, Detail: path + " lists no sections"}
	}
	return k, nil
}

func parseSection(kind, key, value, path string, literal bool) (Section, error) {
	m := keyRe.FindStringSubmatch(key)
	if m == nil {
		return Section{}, &KindError{Kind: kind, Section: key, Detail: "a key is `name[!]` (lowercase; `!` = required; no engine prefix — one engine) in " + path}
	}
	if value == "" {
		return Section{}, &KindError{Kind: kind, Section: key, Detail: "needs a value: a prompt file, `$input`, or text after `|` (" + path + ")"}
	}
	s := Section{Name: m[1], Required: m[2] == "!"}
	switch {
	case strings.HasPrefix(value, "$"):
		s.Input = value[1:]
		if !kindNameRe.MatchString(s.Input) {
			return Section{}, &KindError{Kind: kind, Section: key, Detail: "an input name is `$lowercase_name` (" + path + ")"}
		}
		if s.Required {
			return Section{}, &KindError{Kind: kind, Section: key, Detail: "a required (`!`) section must name a prompt file, not an input (" + path + ")"}
		}
	case literal:
		s.Text = value // inline text, written after `|` — never a stem, even as one word
	case !strings.ContainsAny(value, " \n\t"):
		// one word: a prompt file stem — never text (text is written after `|`)
		if !fileStemRe.MatchString(value) {
			return Section{}, &KindError{Kind: kind, Section: key, Detail: fmt.Sprintf("%q is not a prompt file stem (lowercase letters, digits, _ and -, one optional .md; an input is `$name`; text goes after `|`) (%s)", value, path)}
		}
		s.File = strings.TrimSuffix(value, ".md")
	default:
		return Section{}, &KindError{Kind: kind, Section: key, Detail: fmt.Sprintf("%q is neither a prompt file stem nor `$input`; text goes after `|` (%s)", value, path)}
	}
	return s, nil
}

// RenderOption tunes Render.
type RenderOption func(*renderOptions)

type renderOptions struct {
	dynamicOnly bool
	volatile    map[string]bool // inputs whose sections render apart from the rest
	tail        *[]string       // where those sections go, each its own tagged block
}

// DynamicOnly renders only the dynamic sections — agent-named runs (the
// engine appends them to the agent's own body).
func DynamicOnly() RenderOption { return func(o *renderOptions) { o.dynamicOnly = true } }

// Volatile names the inputs whose sections are rendered apart from the rest
// of the kind — appended to tail, each its own tagged block, in kind order —
// so the rest is the same bytes whatever they hold (Split). The sections are
// still validated: a missing supplier is the typed error, an empty one skips.
func Volatile(tail *[]string, names ...string) RenderOption {
	return func(o *renderOptions) {
		o.tail = tail
		o.volatile = make(map[string]bool, len(names))
		for _, name := range names {
			o.volatile[name] = true
		}
	}
}

// Render composes the kind: sections in array order, an empty dynamic
// result skipped, a required section that does not resolve and a listed
// input nobody
// supplies typed errors. A kind that renders nothing (not dynamic-only)
// is an error: no run starts on an empty prompt.
func (k Kind) Render(snap registry.Snapshot, inputs Inputs, opts ...RenderOption) (string, error) {
	var o renderOptions
	for _, opt := range opts {
		opt(&o)
	}
	var out []string
	var agentSoulMode string
	if resolve := inputs[AgentSoulMode]; resolve != nil {
		mode, err := resolve()
		if err != nil {
			return "", &KindError{Kind: k.Name, Section: "soul", Detail: err.Error()}
		}
		agentSoulMode = mode
	}
	for _, s := range k.Sections {
		if agentSoulMode == "only" && s.Name != "soul" {
			continue
		}
		if s.Name == "soul" && agentSoulMode == "custom" {
			continue
		}
		var body string
		switch {
		case s.Input != "":
			fn, ok := inputs[s.Input]
			if !ok {
				return "", &KindError{Kind: k.Name, Section: s.Name, Detail: "input $" + s.Input + " has no supplier"}
			}
			text, err := fn()
			if err != nil {
				return "", &KindError{Kind: k.Name, Section: s.Name, Detail: "input $" + s.Input + ": " + err.Error()}
			}
			body = strings.TrimSpace(text)
		case o.dynamicOnly && agentSoulMode != "only":
			continue
		case s.File != "":
			p, ok := snap.Prompts[s.File]
			if !ok {
				if s.Required {
					return "", &KindError{Kind: k.Name, Section: s.Name, Detail: "required file config/prompts/" + s.File + ".md is missing"}
				}
				continue
			}
			body = strings.TrimSpace(p.Raw)
		default:
			body = strings.TrimSpace(s.Text)
		}
		if body == "" {
			if s.Required {
				return "", &KindError{Kind: k.Name, Section: s.Name, Detail: "required section is empty (config/prompts/" + s.File + ".md)"}
			}
			continue
		}
		if o.volatile[s.Input] && o.tail != nil {
			*o.tail = append(*o.tail, "<"+s.Name+">\n"+body+"\n</"+s.Name+">")
			continue
		}
		out = append(out, "<"+s.Name+">\n"+body+"\n</"+s.Name+">")
	}
	if len(out) == 0 && !o.dynamicOnly {
		return "", &KindError{Kind: k.Name, Detail: "rendered nothing"}
	}
	return strings.Join(out, "\n\n"), nil
}

// Renderer composes kinds: the kinds are re-read on every render (an edit
// applies to the next exchange; a broken edit fails that exchange with the
// typed error), the base inputs joined with each call's.
type Renderer struct {
	Dir  string
	Snap func() registry.Snapshot
	Base Inputs
}

// NewRenderer builds a Renderer over a kinds directory.
func NewRenderer(dir string, snap func() registry.Snapshot, base Inputs) *Renderer {
	if snap == nil {
		snap = func() registry.Snapshot { return registry.Snapshot{} }
	}
	return &Renderer{Dir: dir, Snap: snap, Base: base}
}

// Render loads the kind fresh and renders it.
func (r *Renderer) Render(kind string, inputs Inputs, dynamicOnly bool) (string, error) {
	render, err := r.Pin(kind)
	if err != nil {
		return "", err
	}
	return render(inputs, dynamicOnly)
}

// Split loads the kind fresh and renders it in two: head, the kind without
// the sections fed by the volatile inputs; tail, those sections on their own
// (joined by a blank line, empty when they rendered nothing). One kind, one
// prompt snapshot, one validated pass. The head is what the kind renders when
// those inputs are empty — so it is the same bytes whatever they hold — and
// a head that renders nothing is the same error Render gives.
func (r *Renderer) Split(kind string, inputs Inputs, volatile ...string) (head, tail string, err error) {
	s, err := r.PinSplitter(kind)
	if err != nil {
		return "", "", err
	}
	return s.Split(inputs, volatile...)
}

// RenderPinned renders one kind against a fixed prompt-document snapshot.
type RenderPinned func(Inputs, bool) (string, error)

// Pin reads the kind and prompt documents once for an invocation.
func (r *Renderer) Pin(name string) (RenderPinned, error) {
	s, err := r.PinSplitter(name)
	if err != nil {
		return nil, err
	}
	return s.render, nil
}

// Splitter renders one kind against a fixed prompt-document snapshot, whole
// or in two parts. PinSplitter builds it; Renderer.Split is the one-call form.
type Splitter struct {
	kind     Kind
	snapshot registry.Snapshot
	base     Inputs
}

// PinSplitter reads the kind and prompt documents once for an invocation.
func (r *Renderer) PinSplitter(name string) (*Splitter, error) {
	kind, err := LoadKind(r.Dir, name)
	if err != nil {
		return nil, err
	}
	return &Splitter{kind: kind, snapshot: r.Snap(), base: r.Base}, nil
}

// merged joins the base inputs with an invocation's own.
func (s *Splitter) merged(inputs Inputs) Inputs {
	merged := Inputs{}
	for name, fn := range s.base {
		merged[name] = fn
	}
	for name, fn := range inputs {
		merged[name] = fn
	}
	return merged
}

func (s *Splitter) render(inputs Inputs, dynamicOnly bool) (string, error) {
	if dynamicOnly {
		return s.kind.Render(s.snapshot, s.merged(inputs), DynamicOnly())
	}
	return s.kind.Render(s.snapshot, s.merged(inputs))
}

// Lists reports whether the kind has a section fed by the named input —
// whatever position it holds, and whether or not it rendered anything.
func (s *Splitter) Lists(input string) bool {
	for _, section := range s.kind.Sections {
		if section.Input == input && input != "" {
			return true
		}
	}
	return false
}

// Split renders the kind in two (Renderer.Split): the volatile inputs'
// sections out of the head and into the tail.
func (s *Splitter) Split(inputs Inputs, volatile ...string) (head, tail string, err error) {
	var sections []string
	head, err = s.kind.Render(s.snapshot, s.merged(inputs), Volatile(&sections, volatile...))
	if err != nil {
		return "", "", err
	}
	return head, strings.Join(sections, "\n\n"), nil
}

// EmptyAgentInputs supplies runtime-dependent sections without data or side effects.
func EmptyAgentInputs() Inputs {
	empty := func() (string, error) { return "", nil }
	return Inputs{"recall": empty, "skills": empty, "mcp": empty, "budget": empty, "task_analysis": empty, "ward_step": empty}
}

// AgentInputs suppresses the kind's Soul when it belongs in the authored block.
func AgentInputs(inputs Inputs, spec registry.AgentSpec) {
	if spec.Soul != "" || spec.OperatingInstructions != nil {
		inputs[AgentSoulMode] = func() (string, error) { return "custom", nil }
	}
}

// ResolveAgentSoul supplies the shared compiler with its inherited persona.
func ResolveAgentSoul(spec *registry.AgentSpec, render RenderPinned) error {
	if spec == nil || spec.OperatingInstructions == nil || spec.Soul != "" || render == nil {
		return nil
	}
	inputs := EmptyAgentInputs()
	inputs[AgentSoulMode] = func() (string, error) { return "only", nil }
	var err error
	spec.InheritedSoul, err = render(inputs, true)
	return err
}

// CompileAgentPreview compiles only the authored block and optionally checks root kind configuration.
func (r *Renderer) CompileAgentPreview(spec registry.AgentSpec, root bool) (registry.AgentSpec, error) {
	if !root && (spec.OperatingInstructions == nil || spec.Soul != "") {
		return spec, nil
	}
	kind := spec.PromptKind
	if kind == "" {
		kind = KindResearch
	}
	render, err := r.Pin(kind)
	if err != nil {
		return spec, err
	}
	if root {
		check := EmptyAgentInputs()
		AgentInputs(check, spec)
		if _, err := render(check, spec.PromptKind == ""); err != nil {
			return spec, err
		}
	}
	err = ResolveAgentSoul(&spec, render)
	return spec, err
}

// AgentSoul returns the local persona section used for an inherited Soul.
func (r *Renderer) AgentSoul(kind string) (string, error) {
	if kind == "" {
		kind = KindResearch
	}
	return r.Render(kind, Inputs{AgentSoulMode: func() (string, error) { return "only", nil }}, true)
}

// Validate loads every kind under dir (each must parse — the grammar is
// enforced at parse) and requires the named kinds to exist: boot calls
// it once so a broken install never starts. Files themselves resolve
// against a snapshot at render time.
func Validate(dir string, required ...string) error {
	kinds, err := LoadKinds(dir)
	if err != nil {
		return err
	}
	for _, name := range required {
		if _, ok := kinds[name]; !ok {
			return &KindError{Kind: name, Detail: "kind " + filepath.Join(dir, name+".yaml") + " is missing"}
		}
	}
	return nil
}
