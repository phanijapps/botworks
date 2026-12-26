package boot

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand"
	"zbot/engine/einohand/lib/hooks"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/sysprompt"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// S1 — the loader on the Quick Chat plane: admitted by the roots boot
// supplies, and delivered to the model through a real exchange. Each test
// fails on its plant (docs/architecture/design/skills-decision-model-s1.md).

// enteredHost is a ward host with one ward entered. Only Active is ever
// called — by the loader's roots; the rest must not be.
type enteredHost struct {
	domain.WardHost
	view *domain.WardView
}

func (h *enteredHost) Active() *domain.WardView { return h.view }

// skillFile writes a SKILL.md with frontmatter and the given body lines.
func skillFile(t testing.TB, path, name, body string, personOnly bool) {
	t.Helper()
	fm := "---\nname: " + name + "\ndescription: The " + name + " procedure\n"
	if personOnly {
		fm += "disable-model-invocation: true\n"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(fm+"---\n\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestQuickChatSkillToolsAdmitBySource: with a home, a shared root and an
// entered ward, each skill loads from the root its source allows, a clash
// is decided for the user's skill, a person-only skill is refused, a closed
// source is refused.
func TestQuickChatSkillToolsAdmitBySource(t *testing.T) {
	home, shared, wardRoot := t.TempDir(), t.TempDir(), t.TempDir()
	skillFile(t, filepath.Join(home, "skills", "good", "SKILL.md"), "good", "THE USER'S GOOD\n", false)
	skillFile(t, filepath.Join(home, "skills", "secret", "SKILL.md"), "secret", "PERSON ONLY\n", true)
	ward := filepath.Join(wardRoot, "thesis")
	skillFile(t, filepath.Join(ward, ".zbot", "skills", "good", "SKILL.md"), "good", "THE WARD'S GOOD\n", false)
	skillFile(t, filepath.Join(ward, ".zbot", "skills", "wardonly", "SKILL.md"), "wardonly", "WARD ONLY\n", false)
	skillFile(t, filepath.Join(shared, "sharedtool", "SKILL.md"), "sharedtool", "SHARED\n", false)

	reg := registry.New()
	reg.LoadAll(registry.Dirs{Skills: filepath.Join(home, "skills"), SharedSkills: shared, SharedSkillsEnabled: false})
	reg.EnableSharedSkills(false)
	host := &enteredHost{view: &domain.WardView{Name: "thesis", Dir: ward}}
	load := quickChatSkillTools(home, reg, host, "default")[2]
	if load.Def().Name != "skill_load" {
		t.Fatalf("the third tool is the loader: %s", load.Def().Name)
	}
	loadName := func(name string) domain.Result { return load.Exec(context.Background(), `{"name":"`+name+`"}`) }

	if r := loadName("good"); r.Err != nil || !strings.Contains(r.Output, "THE USER'S GOOD") || strings.Contains(r.Output, "WARD'S") {
		t.Fatalf("a clash loads the user's skill, the winner:\n%s", r.Output)
	}
	if r := loadName("wardonly"); r.Err != nil || !strings.Contains(r.Output, "WARD ONLY") || !strings.Contains(r.Output, "Source: ward:thesis") {
		t.Fatalf("a ward skill loads from the entered ward:\n%s", r.Output)
	}
	if r := loadName("secret"); !strings.HasPrefix(r.Output, "[denied] skill_load: \"secret\" is a person-only skill") || strings.Contains(r.Output, "PERSON ONLY") {
		t.Fatalf("a person-only skill is refused:\n%s", r.Output)
	}
	if r := loadName("sharedtool"); !strings.HasPrefix(r.Output, "[not_available]") || strings.Contains(r.Output, "SHARED") {
		t.Fatalf("a shared skill is not there while the source is disabled:\n%s", r.Output)
	}
	reg.EnableSharedSkills(true)
	if r := loadName("sharedtool"); r.Err != nil || !strings.Contains(r.Output, "SHARED") || !strings.Contains(r.Output, "Source: shared") {
		t.Fatalf("enabled, the shared skill loads from the shared root:\n%s", r.Output)
	}
	// no ward entered: its skills are not among the rows at all
	bare := quickChatSkillTools(home, reg, nil, "default")[2]
	if r := bare.Exec(context.Background(), `{"name":"wardonly"}`); !strings.HasPrefix(r.Output, `[not_available] skill_load: no skill named "wardonly"`) || strings.Contains(r.Output, "WARD ONLY") {
		t.Fatalf("without the ward entered, its skill is not offered:\n%s", r.Output)
	}
	// another ward entered: the same, from its rows
	other := &enteredHost{view: &domain.WardView{Name: "notes", Dir: t.TempDir()}}
	if r := quickChatSkillTools(home, reg, other, "default")[2].Exec(context.Background(), `{"name":"wardonly"}`); !strings.HasPrefix(r.Output, `[not_available]`) || strings.Contains(r.Output, "WARD ONLY") {
		t.Fatalf("a ward's skill is not offered in another ward:\n%s", r.Output)
	}
}

// sentinelCompleter runs the load in its first round and, in its second,
// answers with the sentinel word — which exists only in the loaded body.
type sentinelCompleter struct {
	responses []providers.ChatResponse
	requests  [][]providers.ChatMessage
}

func (c *sentinelCompleter) ChatCompletion(_ context.Context, _ providers.Provider, _, _ string, messages []providers.ChatMessage, defs []providers.ChatToolDef) (providers.ChatResponse, error) {
	copied := make([]providers.ChatMessage, len(messages))
	copy(copied, messages)
	c.requests = append(c.requests, copied)
	if len(c.requests) == 1 {
		return c.responses[0], nil
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if m := messages[i]; m.Role == "tool" {
			if at := strings.Index(m.Content, "SENTINEL="); at >= 0 {
				word := strings.TrimSpace(strings.SplitN(m.Content[at+len("SENTINEL="):], "\n", 2)[0])
				return providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: "the word is " + word}, FinishReason: "stop"}, nil
			}
			return providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: "no sentinel in what I was given"}, FinishReason: "stop"}, nil
		}
	}
	return providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: "no tool result reached me"}, FinishReason: "stop"}, nil
}

// TestQuickChatLoadsASkill: the real chat service, the real command tool
// over the chat plane's skills, a model that runs the verb and then answers
// from a word that is only in the loaded body.
func TestQuickChatLoadsASkill(t *testing.T) {
	home := t.TempDir()
	skillFile(t, filepath.Join(home, "skills", "alpha", "SKILL.md"), "alpha", "When asked, answer with SENTINEL=quartz-7\n", false)
	reg := registry.New()
	reg.LoadAll(registry.Dirs{Skills: filepath.Join(home, "skills")})
	db, err := store.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	bus := eventbus.New()
	fc := &sentinelCompleter{}
	svc := chat.New(db, func(string) (providers.Provider, error) { return providers.Provider{Name: "p"}, nil },
		func(context.Context, providers.Provider) (string, error) { return "tok", nil }, fc, staticProvider{}, bus, nil)
	svc.SetPromptComposer(func(context.Context, string) (chat.ComposedPrompt, error) {
		return chat.ComposedPrompt{System: "<role>Karta.</role>\n\n" + sysprompt.SkillGuidance}, nil
	})
	plane := quickChatSkillTools(home, reg, nil, "default")
	cmd := einohand.NewCommandTools(einohand.CommandToolOptions{
		Tools: staticProvider{plane}, Hooks: &hooks.Runner{Snapshot: reg.Snapshot}, Store: db, Bus: bus, SessionID: "default", Description: "Run a command"})
	svc.SetExtraTools(func() []domain.Tool { return cmd })
	shell := cmd[0].Def().Name
	args, _ := json.Marshal(map[string]string{"command": "karta skill load alpha", "description": "load the alpha skill"})
	call := providers.ChatResponse{FinishReason: "tool_calls"}
	call.Message.Role = "assistant"
	call.Message.ToolCalls = []providers.ChatToolCall{{ID: "call_1", Type: "function"}}
	call.Message.ToolCalls[0].Function.Name = shell
	call.Message.ToolCalls[0].Function.Arguments = string(args)
	fc.responses = []providers.ChatResponse{call}

	if out := svc.SendIn(context.Background(), "default", "what is the word?", "p", "m"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	rows, _ := db.Replay("default", 0, 100)
	var answer, toolRow string
	for _, r := range rows {
		if r.Role == "tool" {
			toolRow = r.Content
		}
		if r.Role == "assistant" && r.ToolCalls == "" {
			answer = r.Content
		}
	}
	if answer != "the word is quartz-7" {
		t.Fatalf("the answer comes from the loaded body:\nanswer %q\ntool row:\n%s", answer, toolRow)
	}
	if !strings.HasPrefix(toolRow, "Skill: alpha\nSource: user\n") || !strings.Contains(toolRow, "SENTINEL=quartz-7") {
		t.Fatalf("the tool row carries the body under its header:\n%s", toolRow)
	}
	// the next request carried it under the call's id and the shell's name
	next := fc.requests[1]
	var carried *providers.ChatMessage
	for i := range next {
		if next[i].Role == "tool" && next[i].ToolCallID == "call_1" {
			carried = &next[i]
		}
	}
	if carried == nil || carried.Name != shell || !strings.HasPrefix(carried.Content, "Skill: alpha") {
		t.Fatalf("the result rides the next request under the call id and the shell name:\n%+v", next)
	}
	if !strings.Contains(next[0].Content, "A loaded skill supplies task procedure") {
		t.Fatalf("the guidance sentence is in the system message:\n%s", next[0].Content)
	}
	// on the Timeline: the stored event and the live frame name the capability
	events, _ := db.Events("default", "", 100)
	var sawTool bool
	for _, e := range events {
		if e.Kind == "tool_call" && strings.Contains(e.Payload, `"tool":"skill_load"`) {
			sawTool = true // the event carries the call under the capability's name
		}
	}
	if !sawTool {
		t.Fatalf("a tool_call event names skill_load:\n%+v", events)
	}
}

// TestPlanesOfferTheReadVerb (S8): the chat plane mounts the reader beside
// the loader, over the same rows and roots.
func TestPlanesOfferTheReadVerb(t *testing.T) {
	home, reg, rows, roots := pickFixture(t)
	if err := os.MkdirAll(filepath.Join(home, "skills", "alpha", "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "skills", "alpha", "references", "notes.md"), []byte("THE NOTES\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tools := quickChatSkillTools(home, reg, nil, "default")
	if len(tools) != 4 || tools[3].Def().Name != "skill_read" {
		t.Fatalf("list, search, load, read — in that order: %+v", tools)
	}
	_ = rows
	_ = roots
	if r := tools[3].Exec(context.Background(), `{"name":"alpha","path":"references/notes.md"}`); r.Err != nil || !strings.Contains(r.Output, "THE NOTES") {
		t.Fatalf("the chat plane reads a skill's file:\n%s", r.Output)
	}
	if r := tools[3].Exec(context.Background(), `{"name":"alpha","path":"../secret/notes.md"}`); !strings.HasPrefix(r.Output, "[denied]") {
		t.Fatalf("and cannot leave the skill's folder:\n%s", r.Output)
	}
}
