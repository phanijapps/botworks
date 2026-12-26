package sysprompt

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
)

func writeKinds(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestKindRender (27): a kind is an ordered YAML array of sections; each
// renders as a tag;
// an empty dynamic result skips; dynamic-only renders the dynamics.
func TestKindRender(t *testing.T) {
	dir := writeKinds(t, map[string]string{
		"quick_chat.yaml": `
- role!: role.md
- soul: soul.md
- os: os-linux.md
- method: |
    First line.
    Second line.
- context: $recall
`,
		"research.yaml": `
- role!: role
- context: $recall
- task_analysis: $task_analysis
`,
	})
	snap := snapWith(map[string]string{"role": "# Role\n\nI am Karta.", "soul": "# Soul\n\nShort sentences.", "os-linux": "# OS (Linux)\n\nHome is ~/.zbot."})
	t.Run("tags in array order, files resolved by stem, inline text kept", func(t *testing.T) {
		k, err := LoadKind(dir, "quick_chat")
		if err != nil {
			t.Fatal(err)
		}
		out, err := k.Render(snap, Inputs{
			"recall": func() (string, error) { return "Remembered: the auth decision", nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		want := "<role>\n# Role\n\nI am Karta.\n</role>\n\n<soul>\n# Soul\n\nShort sentences.\n</soul>\n\n<os>\n# OS (Linux)\n\nHome is ~/.zbot.\n</os>\n\n<method>\nFirst line.\nSecond line.\n</method>\n\n<context>\nRemembered: the auth decision\n</context>"
		if out != want {
			t.Fatalf("render =\n%s\nwant\n%s", out, want)
		}
	})
	t.Run("an empty dynamic result skips its section", func(t *testing.T) {
		k, _ := LoadKind(dir, "quick_chat")
		out, err := k.Render(snap, Inputs{"recall": func() (string, error) { return "  ", nil }})
		if err != nil || strings.Contains(out, "context") {
			t.Fatalf("render = %q, %v", out, err)
		}
	})
	t.Run("dynamic-only renders the dynamics alone, in order", func(t *testing.T) {
		k, _ := LoadKind(dir, "research")
		out, err := k.Render(snap, Inputs{
			"recall":        func() (string, error) { return "fact", nil },
			"task_analysis": func() (string, error) { return "- Primary intent: x", nil },
		}, DynamicOnly())
		if err != nil || out != "<context>\nfact\n</context>\n\n<task_analysis>\n- Primary intent: x\n</task_analysis>" {
			t.Fatalf("dynamic-only = %q, %v", out, err)
		}
		if empty, err := (Kind{Name: "x", Sections: []Section{{Name: "context", Input: "recall"}}}).Render(snap, Inputs{"recall": func() (string, error) { return "", nil }}, DynamicOnly()); err != nil || empty != "" {
			t.Fatalf("an empty dynamic-only render = %q, %v", empty, err)
		}
	})
	t.Run("a one-word literal block is text, never a stem", func(t *testing.T) {
		k, err := LoadKind(writeKinds(t, map[string]string{"x.yaml": "- role!: role.md\n- note: |\n    breathe\n"}), "x")
		if err != nil {
			t.Fatal(err)
		}
		out, err := k.Render(snap, nil)
		if err != nil || !strings.Contains(out, "<note>\nbreathe\n</note>") {
			t.Fatalf("a `|` block is text: %q %v", out, err)
		}
	})
	t.Run("an optional file that is absent is skipped; a required one resolves by stem without .md", func(t *testing.T) {
		k, _ := LoadKind(dir, "research")
		out, err := k.Render(snap, Inputs{
			"recall":        func() (string, error) { return "", nil },
			"task_analysis": func() (string, error) { return "T", nil },
		})
		if err != nil || !strings.HasPrefix(out, "<role>\n# Role") || strings.Contains(out, "<context>") {
			t.Fatalf("render = %q, %v", out, err)
		}
	})
	t.Run("the renderer re-reads the kind and joins base inputs with the call's", func(t *testing.T) {
		r := NewRenderer(dir, func() registry.Snapshot { return snap }, Inputs{"recall": func() (string, error) { return "base", nil }})
		out, err := r.Render("quick_chat", Inputs{"recall": func() (string, error) { return "c", nil }}, false)
		if err != nil || !strings.Contains(out, "<context>\nc\n</context>") {
			t.Fatalf("renderer = %q, %v", out, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "quick_chat.yaml"), []byte("- role!: role.md\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err = r.Render("quick_chat", nil, false)
		if err != nil || out != "<role>\n# Role\n\nI am Karta.\n</role>" {
			t.Fatalf("after the edit = %q, %v", out, err)
		}
	})
	t.Run("Validate accepts the kinds and names what is wrong", func(t *testing.T) {
		if err := Validate(dir); err != nil {
			t.Fatalf("validate: %v", err)
		}
		if err := Validate(dir, "quick_chat", "research"); err != nil {
			t.Fatalf("validate: %v", err)
		}
		if err := Validate(dir, "quick_chat", "research", "intent_analysis"); err == nil || !strings.Contains(err.Error(), "intent_analysis") {
			t.Fatalf("a missing required kind = %v", err)
		}
		bad := writeKinds(t, map[string]string{"x.yaml": "- role!: $role\n"})
		if err := Validate(bad, "x"); err == nil {
			t.Fatal("a required section naming an input must fail (at parse)")
		}
		if err := Validate(filepath.Join(dir, "none"), "quick_chat"); err == nil {
			t.Fatal("an empty kinds directory must fail boot")
		}
	})
}

// TestKindErrors (27): every failure is typed and names the kind, the
// section and the file or input.
func TestKindErrors(t *testing.T) {
	cases := map[string]struct {
		file    string
		inputs  Inputs
		wantErr string
	}{
		"not an array":             {file: "role: role.md\n", wantErr: `kind "k"`},
		"two keys in one entry":    {file: "- role: role.md\n  soul: soul.md\n", wantErr: "entry 1 must be exactly one"},
		"bad key":                  {file: "- Role!: role.md\n", wantErr: `section "Role!"`},
		"empty value":              {file: "- role:\n", wantErr: "needs a value"},
		"bad input name":           {file: "- role!: role.md\n- context: $Recall\n", wantErr: "an input name is"},
		"near-stem uppercase":      {file: "- role!: Role.md\n", wantErr: "not a prompt file stem"},
		"near-stem two dots":       {file: "- role!: notes.v2.md\n", wantErr: "not a prompt file stem"},
		"multi-word plain text":    {file: "- role!: my role.md\n", wantErr: "neither a prompt file stem"},
		"multi-word without bar":   {file: "- role!: role.md\n- soul: be warm and precise\n", wantErr: "text goes after"},
		"empty document":           {file: "", wantErr: "a kind is a YAML array"},
		"scalar root":              {file: "hello\n", wantErr: "a kind is a YAML array"},
		"non-scalar key":           {file: "- ? [a, b]\n  : role.md\n", wantErr: "a key is"},
		"null value":               {file: "- role!: role.md\n- soul: null\n", wantErr: "needs a value"},
		"bool value":               {file: "- role!: true\n", wantErr: "needs a value"},
		"two documents":            {file: "- role!: role.md\n---\n- soul: soul.md\n", wantErr: "one document"},
		"required on an input":     {file: "- role!: role.md\n- context!: $recall\n", wantErr: "must name a prompt file, not an input"},
		"the key repeats":          {file: "- role!: role.md\n- context: $a\n- context: $b\n", wantErr: "the key repeats"},
		"an engine prefix":         {file: "- role!: role.md\n- eino.tools: tools.md\n", wantErr: "no engine prefix"},
		"duplicate key":            {file: "- role!: role.md\n- role: soul.md\n", wantErr: "the key repeats"},
		"no sections":              {file: "[]\n", wantErr: "lists no sections"},
		"required file missing":    {file: "- role!: nosuch.md\n", wantErr: "required file config/prompts/nosuch.md is missing"},
		"required file empty":      {file: "- role!: empty.md\n", inputs: nil, wantErr: "required section is empty"},
		"input without a supplier": {file: "- role!: role.md\n- context: $recall\n", wantErr: "input $recall has no supplier"},
		"input error":              {file: "- role!: role.md\n- context: $recall\n", inputs: Inputs{"recall": func() (string, error) { return "", errors.New("store down") }}, wantErr: "input $recall: store down"},
		"rendered nothing":         {file: "- soul: soul.md\n", wantErr: "rendered nothing"},
	}
	empty := snapWith(map[string]string{"role": "r", "empty": "   "})
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := writeKinds(t, map[string]string{"k.yaml": c.file})
			var err error
			k, loadErr := LoadKind(dir, "k")
			if loadErr != nil {
				err = loadErr
			} else {
				_, err = k.Render(empty, c.inputs)
			}
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, c.wantErr)
			}
		})
	}
	t.Run("a bad file name", func(t *testing.T) {
		dir := writeKinds(t, map[string]string{"Quick-Chat.yaml": "- role!: role.md\n"})
		if _, err := LoadKinds(dir); err == nil || !strings.Contains(err.Error(), "a kind file is named") {
			t.Fatalf("err = %v", err)
		}
	})
}

// FuzzParseKind (27): the parser never panics on any input — the seed
// corpus is the shapes a hand-edited kind can take.
func FuzzParseKind(f *testing.F) {
	for _, seed := range []string{"", "# only a comment\n", "---\n", "hello\n", "role: role.md\n", "- role!: role.md\n", "- ? [a]\n  : b\n", "- *x\n", "- <<: role.md\n", "- role!: |\n  text\n", "- role!: null\n", "null\n", "- role!: role.md\n---\n- soul: soul.md\n"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body string) {
		_, _ = ParseKind("k", []byte(body))
	})
}

// TestKeyHasNoEnginePrefix (31): one engine — a key is `name[!]`; an
// engine-prefixed key (the two-engine grammar) is a typed parse error that
// names the line, so a home whose kind still carries one fails at boot
// with the line in hand (the shipped shapes are migrated before that).
func TestKeyHasNoEnginePrefix(t *testing.T) {
	for _, key := range []string{"eino.tools", "einohand.budget", "engine.x"} {
		_, err := ParseKind("research", []byte("- role!: role.md\n- "+key+": tools.md\n"))
		var ke *KindError
		if !errors.As(err, &ke) || ke.Section != key || !strings.Contains(ke.Detail, "no engine prefix") {
			t.Fatalf("%s: err = %v, want a KindError naming the key", key, err)
		}
	}
	if _, err := ParseKind("research", []byte("- role!: role.md\n- budget: $budget\n")); err != nil {
		t.Fatalf("an unprefixed kind parses: %v", err)
	}
}

func TestNamedAgentSoulRendering(t *testing.T) {
	kind, err := LoadKind(writeKinds(t, map[string]string{
		"chat.yaml": "- role!: role.md\n- soul: soul.md\n",
	}), "chat")
	if err != nil {
		t.Fatal(err)
	}
	snap := snapWith(map[string]string{"role": "Always apply runtime policy.", "soul": "Use plain language."})
	for mode, want := range map[string]string{
		"only":   "<soul>\nUse plain language.\n</soul>",
		"custom": "<role>\nAlways apply runtime policy.\n</role>",
	} {
		t.Run(mode, func(t *testing.T) {
			got, err := kind.Render(snap, Inputs{AgentSoulMode: func() (string, error) { return mode, nil }})
			if err != nil || got != want {
				t.Fatalf("render = %q, %v; want %q", got, err, want)
			}
		})
	}
}

func TestAgentPreviewPinsLocalKindAndDistinguishesChildPreflight(t *testing.T) {
	dir := writeKinds(t, map[string]string{
		"research.yaml": "- soul: |\n    Default persona\n",
		"editor.yaml":   "- role: |\n    Edit notes\n- soul: |\n    Editor persona\n",
	})
	renderer := NewRenderer(dir, nil, nil)
	spec := registry.AgentSpec{PromptKind: "editor", OperatingInstructions: &registry.OperatingInstructions{Goal: "Edit notes"}}
	pinned, err := renderer.Pin("editor")
	if err != nil {
		t.Fatal(err)
	}
	previous, err := renderer.CompileAgentPreview(spec, true)
	if err != nil || !strings.Contains(previous.AuthoredPrompt(), "Editor persona") {
		t.Fatalf("compiled persona = %q, %v", previous.AuthoredPrompt(), err)
	}
	if err := os.WriteFile(filepath.Join(dir, "editor.yaml"), []byte("- role: |\n    Edit notes\n- soul: |\n    Updated persona\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ResolveAgentSoul(&spec, pinned); err != nil || !strings.Contains(spec.AuthoredPrompt(), "Editor persona") {
		t.Fatalf("pinned persona = %q, %v", spec.AuthoredPrompt(), err)
	}
	fresh, err := renderer.CompileAgentPreview(spec, true)
	if err != nil || !strings.Contains(fresh.AuthoredPrompt(), "Updated persona") {
		t.Fatalf("new persona = %q, %v", fresh.AuthoredPrompt(), err)
	}
	reset, err := renderer.CompileAgentPreview(registry.AgentPromptPatch{PromptKind: new(string)}.Apply(spec), true)
	if err != nil || !strings.Contains(reset.AuthoredPrompt(), "Default persona") {
		t.Fatalf("reset persona = %q, %v", reset.AuthoredPrompt(), err)
	}
	spec.Soul, spec.PromptKind = "  Be precise.\n", "missing"
	if _, err := renderer.CompileAgentPreview(spec, true); err == nil {
		t.Fatal("root accepted a missing prompt kind")
	}
	if child, err := renderer.CompileAgentPreview(spec, false); err != nil || !strings.Contains(child.AuthoredPrompt(), "Be precise.") {
		t.Fatalf("child applied root-only preflight: %+v, %v", child, err)
	}
}
