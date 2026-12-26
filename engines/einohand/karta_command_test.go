package einohand

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

// TestEinohandCommandRouting: the exact-token rule, the strict parse, and
// the two things a model must never get: a mediated fall-through to the
// shell, or a plain command run without a ward.
func TestEinohandCommandRouting(t *testing.T) {
	t.Run("only the literal first word is mediated", func(t *testing.T) {
		mediated := []string{"karta help", "karta", "  karta memory recall x", "karta;date", "karta\thelp"}
		for _, c := range mediated {
			if !Mediated(c) {
				t.Errorf("%q should be mediated", c)
			}
		}
		shell := []string{"ls | karta help", "sudo karta help", "$(karta help)", "env karta help", "nohup karta help", "exec karta help",
			"`karta help`", `"karta help"`, `'karta help'`, "\\karta help", "kartax help", "karta.help", "echo karta", "true && karta help", "(karta help)"}
		for _, c := range shell {
			if Mediated(c) {
				t.Errorf("%q must NOT be mediated", c)
			}
		}
	})
	t.Run("the strict parse", func(t *testing.T) {
		good := map[string]Command{
			"karta memory recall \"the decision\"":                         {Verb: "memory recall", Args: []string{"the decision"}},
			"karta help":                                                   {Verb: "help"},
			"karta memory remember --json {\"kind\":\"fact\"}":             {Verb: "memory remember", JSON: `{"kind":"fact"}`},
			"karta delegate scout -- map the auth flow":                    {Verb: "delegate scout", Task: "map the auth flow"}, // a family since 40; `scout` is no delegate verb
			"karta knowledge about 'Ada Lovelace'":                         {Verb: "knowledge about", Args: []string{"Ada Lovelace"}},
			"karta mcp call files read_file --json {\"path\":\"todo.md\"}": {Verb: "mcp call", Args: []string{"files", "read_file"}, JSON: `{"path":"todo.md"}`},
		}
		for line, want := range good {
			got, err := Parse(line)
			if err != nil {
				t.Errorf("%q: %v", line, err)
				continue
			}
			if got.Verb != want.Verb || strings.Join(got.Args, "\x00") != strings.Join(want.Args, "\x00") || got.JSON != want.JSON || got.Task != want.Task {
				t.Errorf("%q = %+v, want %+v", line, got, want)
			}
		}
		bad := []string{"karta; date", "karta memory recall", "karta memory recall 'unterminated", "karta memory remember --json", "karta memory remember --json [1]",
			"karta ' ' --help", "karta ' ' x", "karta memory history foo",
			"karta memory recall a | b", "karta --json {} ", "karta\t--", strings.Repeat("karta memory recall ", 100) + strings.Repeat("x", 20<<10)}
		for _, line := range bad {
			if _, err := Parse(line); err == nil {
				t.Errorf("%q should be refused", line)
			}
		}
	})
	t.Run("through the engine: invalid after karta never falls back, a plain command never runs", func(t *testing.T) {
		h := newHarness(t,
			scriptStep{calls: []schema.ToolCall{
				{ID: "a", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta; date")}},
				{ID: "b", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("ls -la")}},
				{ID: "c", Function: schema.FunctionCall{Name: ToolName, Arguments: `{"command":"karta memory recall x"}`}},
				{ID: "d", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta memory recall x --json {}")}},
			}},
			scriptStep{text: "done"})
		ch, _ := h.run(context.Background(), "try things")
		for range ch {
		}
		rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
		byCall := map[string]string{}
		for _, r := range rows {
			if r.Role == "tool" {
				byCall[r.ToolCallID] = r.Content
			}
		}
		for id, code := range map[string]string{"a": CodeInvalidInput, "b": CodeNotOffered, "c": CodeInvalidInput, "d": CodeInvalidInput} {
			if !strings.Contains(byCall[id], "["+code+"]") {
				t.Errorf("call %s: the model reads %q, want a %s refusal", id, byCall[id], code)
			}
		}
	})
	t.Run("bash arguments are strict", func(t *testing.T) {
		if _, err := parseBashArgs(`{"command":"ls","description":"x","extra":1}`); err == nil {
			t.Fatal("an unknown field must be refused")
		}
		if _, err := parseBashArgs(`{"command":"ls"}`); err == nil {
			t.Fatal("description is required")
		}
		if _, err := parseBashArgs(`{"command":"ls","description":"two\nlines"}`); err == nil {
			t.Fatal("description must be one line")
		}
		if _, err := parseBashArgs(`{"command":"ls","description":"ok","timeout_s":999}`); err == nil {
			t.Fatal("timeout_s over 300 must be refused")
		}
		a, err := parseBashArgs(`{"command":" ls ","description":" ok ","timeout_s":30}`)
		if err != nil || a.Command != "ls" || a.Description != "ok" || a.TimeoutS == nil || *a.TimeoutS != 30 {
			t.Fatalf("valid args = %+v, %v", a, err)
		}
	})
	t.Run("the tool definition is FreeHand's", func(t *testing.T) {
		info, err := (bashTool{}).Info(context.Background())
		if err != nil || info.Name != ToolName || !strings.Contains(info.Desc, "karta help") {
			t.Fatalf("info = %+v, %v", info, err)
		}
		wire, err := info.ToJSONSchema()
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(wire)
		if !strings.Contains(string(raw), `"additionalProperties":false`) || !strings.Contains(string(raw), `"required":["command","description"]`) {
			t.Fatalf("wire schema = %s", raw)
		}
		for _, bad := range []string{`{"Command":"ls","description":"x"}`, `{"command":"ls","description":"a","description":"b"}`, `{"command":"ls","description":"x"} {"command":"rm"}`} {
			if _, err := parseBashArgs(bad); err == nil {
				t.Fatalf("%s must be refused", bad)
			}
		}
		if _, err := (bashTool{}).InvokableRun(context.Background(), "{}"); err == nil {
			t.Fatal("the tool's own Run must refuse: the driver executes through the seam")
		}
	})
}
