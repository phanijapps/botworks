package boot

import (
	"io"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/shellroute"
	"zbot/engine/einohand/lib/store"
)

// TestChatPlaneOffersTheCommandTool (24): through the real
// wireChatToolPlane, not the kit closure alone — the engine's chat
// exchange offers the detected shell tools, and the exchange completes.
func TestChatPlaneOffersTheCommandTool(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	if err := mkdirAll(home); err != nil {
		t.Fatal(err)
	}
	mounted, err := mountAll(ctx, registry.Dirs{}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("mountAll: %v", err)
	}
	t.Cleanup(func() { _ = mounted.Shutdown(ctx) })
	db, err := store.Open(filepath.Join(home, "kit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	paths := config.NewPaths(home)
	if err := mkdirAll(paths.ProvidersDir); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ps.Close)
	kit := &engineKit{}
	if err := mounted.mountEngine(ctx, engineMountInputs{reg: registry.New(), provStore: ps, db: db, caps: mounted.caps, paths: paths}, kit); err != nil {
		t.Fatalf("mountEngine: %v", err)
	}
	if kit.chatTools == nil {
		t.Fatal("the engine sets the chat tools hook")
	}
	svc, fc, _ := chatForTest(t, ctx, home, filepath.Join(home, "config", "mcps"), func(k *engineKit) { k.chatTools = kit.chatTools })
	// a karta memory recall round through the REAL plane: the facade
	// dispatches to the guarded memory capability under its inner name
	call := providers.ChatResponse{FinishReason: "tool_calls"}
	call.Message.Role = "assistant"
	call.Message.ToolCalls = []providers.ChatToolCall{{ID: "c1", Type: "function"}}
	expected := shellroute.Names()
	call.Message.ToolCalls[0].Function.Name = expected[0]
	call.Message.ToolCalls[0].Function.Arguments = `{"command":"karta memory recall \"the auth decision\"","description":"recall"}`
	fc.responses = []providers.ChatResponse{call, {Message: providers.ChatMessage{Role: "assistant", Content: "done"}}}
	out := svc.SendIn(ctx, chat.DefaultSessionID, "hello", "fake", "model")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	defs := fc.defs()
	names := make([]string, 0, len(defs))
	for _, d := range defs {
		names = append(names, d.Function.Name)
	}
	if !slices.Equal(names, expected) {
		t.Fatalf("the engine's chat exchange offered %v, want %v", names, expected)
	}
	// the transcript: intent row under the wire name, tool row under the
	// capability that ran
	if len(out.Rows) != 4 || out.Rows[2].Role != "tool" || out.Rows[2].ToolName != "memory_recall" {
		t.Fatalf("rows: %+v", out.Rows)
	}
	if !strings.Contains(out.Rows[1].ToolCalls, `"name":"`+expected[0]+`"`) {
		t.Fatalf("intent row: %s", out.Rows[1].ToolCalls)
	}
}
