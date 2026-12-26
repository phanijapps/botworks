package boot

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/providers"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/sysprompt"
	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// Use the same local composer, memory and skill ranking path as the product.
// The skill directory and all other settings belong to this fixture.
func setupQuickChat(b testing.TB, f *turnFixture) {
	b.Helper()
	home := b.TempDir()
	bus := eventbus.New()
	b.Cleanup(bus.Close)
	memory, err := alaya.OpenInMemory(bus)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = memory.Close() })
	_, err = memory.Remember(b.Context(), []domain.Observation{{Kind: domain.MemoryKindFact, Content: "question prefers a concise answer"}}, domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root", Realm: domain.RealmUser})
	if err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "quick_chat.yaml"), []byte("- role!: role\n- context: $recall\n"), 0o600); err != nil {
		b.Fatal(err)
	}
	renderer := sysprompt.NewRenderer(home, func() registry.Snapshot {
		return registry.Snapshot{Prompts: map[string]registry.Prompt{"role": {Name: "role", Raw: "Answer clearly."}}}
	}, nil)
	root := filepath.Join(home, "skills")
	for i := range 42 {
		name := fmt.Sprintf("fixture-%d", i)
		path := filepath.Join(root, name)
		if err := os.MkdirAll(path, 0o700); err != nil {
			b.Fatal(err)
		}
		body := fmt.Sprintf("---\nname: %s\ndescription: Review document %d\n---\nRead the document.", name, i)
		if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte(body), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	suggest := chat.NewSkillSuggester(home, nil)
	if f.name == "quick-disabled" {
		if err := suggest.Save(chat.SkillSuggestionsSettings{Enabled: false}); err != nil {
			b.Fatal(err)
		}
	}
	wireLeanChat(f.service, memory, renderer, func(string) []registry.SkillEntry {
		rows, _ := registry.ScanSkillDir(root, "user")
		return rows
	}, suggest)
	f.service.SetInputBudget(func(string, string) int { return 128000 })
	f.service.SetContextPolicy(chat.ClearingPolicy(f.policy))
}

func TestQuickChatWiredRecall(t *testing.T) {
	for _, name := range []string{"quick-plain", "quick-disabled", "quick-history"} {
		t.Run(name, func(t *testing.T) {
			c := turnCase{name: name, chat: true, stream: true}
			if name == "quick-history" {
				c.history = 1000
			}
			f := newTurnFixture(t, c)
			setupQuickChat(t, f)
			f.seed(t, "fixture")
			f.validate = true
			f.checkRequest = func(msgs []providers.ChatMessage, round int) bool {
				return round == 1 && strings.Contains(msgs[len(msgs)-1].Content, "question prefers a concise answer")
			}
			out := f.send(t.Context(), "fixture")
			f.check(t, "fixture", out)
			if out.Rows[0].Content != "question" {
				t.Fatal("recall leaked into persisted text")
			}
		})
	}
}

func BenchmarkQuickChat(b *testing.B) {
	for _, c := range []turnCase{
		{name: "quick-plain", chat: true, stream: true},
		{name: "quick-disabled", chat: true, stream: true},
		{name: "quick-history", chat: true, stream: true, history: 1000},
	} {
		benchmarkCase(b, c, true)
	}
}
