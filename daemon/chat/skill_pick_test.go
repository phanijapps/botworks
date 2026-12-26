package chat

// S2a — a picked skill in the exchange. Each test fails on its plant
// (docs/architecture/design/skills-decision-model-s2.md).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/sysprompt"
	"zbot/engine/einohand/skills"
)

// fixturePick prepares a pick over one skill in a fresh root, as boot's
// picker would, and returns it with the file's exact bytes.
func fixturePick(t *testing.T, name, body string) (*skills.PreparedPick, string) {
	t.Helper()
	root := t.TempDir()
	file := filepath.Join(root, name, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := "---\nname: " + name + "\ndescription: The " + name + " procedure\n---\n\n" + body
	if err := os.WriteFile(file, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	rows, errs := registry.ScanSkillDir(root, "user")
	if len(errs) > 0 || len(rows) != 1 {
		t.Fatalf("scan: %v (%d rows)", errs, len(rows))
	}
	roots := func(registry.SkillEntry) (string, bool) { return root, true }
	pick, err := skills.PreparePick(rows, roots, name, "")
	if err != nil {
		t.Fatal(err)
	}
	return pick, raw
}

var pickID = regexp.MustCompile(`---- message · ([0-9a-f]{16}) ----\n`)

// TestQuickChatPickedSkillRidesTheTurn: the recall, the person's message
// between lines that carry the send's id, then the skill between lines that
// carry the same id — in the request alone; the stored row is the text
// alone; the step is on the Timeline without the body; the system message
// is the same bytes with and without a pick; later history has no skill text.
func TestQuickChatPickedSkillRidesTheTurn(t *testing.T) {
	pick, raw := fixturePick(t, "open", "OPEN INSTRUCTIONS — do the thing in order.\n")
	fc := &fakeCompleter{responses: []providers.ChatResponse{plainResp("ok"), plainResp("again")}}
	svc, st := newService(t, fc)
	svc.SetPromptComposer(func(context.Context, string) (ComposedPrompt, error) {
		return ComposedPrompt{System: "<role>Karta.</role>\n\n" + sysprompt.SkillGuidance, Turn: "<context>\n- a fact\n</context>"}, nil
	})
	if out := svc.SendIn(context.Background(), DefaultSessionID, "please summarise", "p", "m", WithPreparedPick(pick)); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	req := fc.allMessages[0]
	last := req[len(req)-1]
	m := pickID.FindStringSubmatch(last.Content)
	if m == nil || last.Role != "user" {
		t.Fatalf("the turn opens with the person's message between id lines:\n%s", last.Content)
	}
	id := m[1]
	want := "<context>\n- a fact\n</context>\n\n" + skills.PickMessageIntro + "\n---- message · " + id + " ----\nplease summarise\n---- end message · " + id + " ----\n\n" +
		skills.PickSkillIntro + "\n---- skill · open · user · " + id + " ----\n" + raw + "---- end skill · " + id + " ----"
	if last.Content != want {
		t.Fatalf("the picked turn:\n got: %q\nwant: %q", last.Content, want)
	}
	if strings.Contains(req[0].Content, "OPEN INSTRUCTIONS") || strings.Contains(req[0].Content, "---- skill") {
		t.Fatalf("nothing of the pick is in the system message:\n%s", req[0].Content)
	}
	rows, _ := st.Replay(DefaultSessionID, 0, 100)
	users := 0
	for _, r := range rows {
		if r.Role == "user" {
			users++
			if r.Content != "please summarise" {
				t.Fatalf("the stored row keeps the person's text alone:\n%+v", r)
			}
			// U1: the row remembers the pick, beside the text, for the Log
			if r.Skills != `{"picked":"open"}` {
				t.Fatalf("the person's row remembers the pick, and only that:\n%q", r.Skills)
			}
		}
	}
	if users != 1 {
		t.Fatalf("one user row, got %d", users)
	}
	events, _ := st.Events(DefaultSessionID, "", 100)
	sawStep := false
	for _, e := range events {
		if strings.Contains(e.Payload, "OPEN INSTRUCTIONS") {
			t.Fatalf("no body on the Timeline:\n%s", e.Payload)
		}
		if e.Kind == "agent_step" && strings.Contains(e.Payload, "engine: skill: picked open · about ") {
			sawStep = true
			if !strings.Contains(e.Payload, `"message_id":"`+rows[0].ID+`"`) {
				t.Fatalf("the step carries the user row's id:\n%s", e.Payload)
			}
		}
	}
	if !sawStep {
		t.Fatalf("the pick is a step on the Timeline:\n%+v", events)
	}
	// a second send without a pick: the head is the same bytes; no skill text in its history
	if out := svc.SendIn(context.Background(), DefaultSessionID, "and now?", "p", "m"); out.Err != nil {
		t.Fatalf("second send: %v", out.Err)
	}
	next := fc.allMessages[1]
	if next[0].Content != req[0].Content {
		t.Fatalf("the system message does not change with a pick:\n%q\n%q", req[0].Content, next[0].Content)
	}
	for _, msg := range next[:len(next)-1] {
		if strings.Contains(msg.Content, "---- skill ·") || strings.Contains(msg.Content, "OPEN INSTRUCTIONS") {
			t.Fatalf("later history carries no skill text:\n%+v", msg)
		}
	}
	// the plain send's row remembers nothing: the pick was the first turn's alone
	rows, _ = st.Replay(DefaultSessionID, 0, 100)
	plain := 0
	for _, r := range rows {
		if r.Role == "user" && r.Content == "and now?" {
			plain++
			if r.Skills != "" {
				t.Fatalf("a send without a pick remembers nothing:\n%q", r.Skills)
			}
		}
	}
	if plain != 1 {
		t.Fatalf("the second send's row is there, once: %d", plain)
	}
}

// TestQuickChatRefusedPickStoresNothing: a pick that would not fit the
// model's input is refused with the numbers before anything is stored — no
// row, no step, no model call; with the limit unknown, or room to spare, it
// is admitted.
func TestQuickChatRefusedPickStoresNothing(t *testing.T) {
	pick, _ := fixturePick(t, "big", strings.Repeat("STEP\n", 900)) // about 1,500 tokens
	fc := &fakeCompleter{responses: []providers.ChatResponse{plainResp("ok")}}
	svc, st := newService(t, fc)
	svc.SetPromptComposer(func(context.Context, string) (ComposedPrompt, error) {
		return ComposedPrompt{System: "<role>Karta.</role>"}, nil
	})
	svc.SetInputBudget(func(string, string) int { return 1200 })
	out := svc.SendIn(context.Background(), DefaultSessionID, "go", "p", "m", WithPreparedPick(pick))
	if !errors.Is(out.Err, ErrSkillRefused) || !strings.Contains(out.Err.Error(), `skill_pick: "big" is about `) || !strings.Contains(out.Err.Error(), "of the model's 1200 — pick a smaller skill") {
		t.Fatalf("a pick that would not fit is a typed refusal with the numbers: %+v", out.Err)
	}
	var refusal *SkillRefusal
	if !errors.As(out.Err, &refusal) || len(out.Rows) != 0 || fc.calls != 0 {
		t.Fatalf("nothing stored, no model call: %+v calls=%d", out.Err, fc.calls)
	}
	if rows, _ := st.Replay(DefaultSessionID, 0, 100); len(rows) != 0 {
		t.Fatalf("no transcript row:\n%+v", rows)
	}
	if events, _ := st.Events(DefaultSessionID, "", 100); len(events) != 0 {
		t.Fatalf("no event:\n%+v", events)
	}
	// room to spare: admitted, and carried
	svc.SetInputBudget(func(string, string) int { return 200000 })
	if out := svc.SendIn(context.Background(), DefaultSessionID, "go", "p", "m", WithPreparedPick(pick)); out.Err != nil || !strings.Contains(fc.lastMessages[len(fc.lastMessages)-1].Content, "---- skill · big · user · ") {
		t.Fatalf("with room the pick rides the turn: %+v\n%s", out.Err, fc.lastMessages[len(fc.lastMessages)-1].Content)
	}
	// the limit unknown: admitted
	svc.SetInputBudget(nil)
	if out := svc.SendIn(context.Background(), DefaultSessionID, "once more", "p", "m", WithPreparedPick(pick)); out.Err != nil {
		t.Fatalf("no known limit, no headroom refusal: %v", out.Err)
	}
}

// fixturePickWithFile is a pick over a skill that has a reference beside it.
func fixturePickWithFile(t *testing.T) (*skills.PreparedPick, string, string) {
	t.Helper()
	pick, raw := fixturePick(t, "open", "OPEN INSTRUCTIONS\n")
	root := filepath.Dir(filepath.Dir(pick.Path))
	if err := os.MkdirAll(filepath.Join(root, "open", "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "open", "references", "notes.md"), []byte("THE NOTES\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rows, errs := registry.ScanSkillDir(root, "user")
	if len(errs) > 0 || len(rows) != 1 {
		t.Fatalf("scan: %v %d", errs, len(rows))
	}
	withFile, err := skills.PreparePick(rows, func(registry.SkillEntry) (string, bool) { return root, true }, "open", "")
	if err != nil {
		t.Fatal(err)
	}
	return withFile, raw, "THE NOTES"
}

// TestPickedSkillListsItsFilesAfterItsBlock (S8): a picked skill names the
// files beside it after the id-bound block — never inside it — with the
// verb that reads one; the pick's ceiling counts the line.
func TestPickedSkillListsItsFilesAfterItsBlock(t *testing.T) {
	pick, raw, notes := fixturePickWithFile(t)
	id := skills.FreshPickID(raw)
	block := pick.Block(id)
	end := "---- end skill · " + id + " ----"
	if !strings.HasSuffix(block, end+"\nFolder: "+filepath.Dir(pick.Path)+"/\nFiles beside it: references/notes.md (10 B). Paths in this skill are relative to its folder: read a file with `karta skill read NAME PATH`; run a script from the folder — `cd <folder> && <interpreter> <path> ARGS`.") {
		t.Fatalf("the listing follows the end line, outside the block:\n%s", block)
	}
	if strings.Index(block, "Files beside it:") < strings.Index(block, end) || strings.Contains(block, notes) {
		t.Fatalf("never inside the id-bound block, never the file's text:\n%s", block)
	}
	if size := pick.PickSize(); size <= len(pick.Block(id)) {
		t.Fatalf("the ceiling counts the listing: %d vs %d", size, len(block))
	}
}
