//go:build !einohand

package boot

import (
	"os"
	"path/filepath"
	"strings"

	einoengine "zbot/engine/eino"
	"zbot/shard/engine/compaction"
	"zbot/shard/engine/config"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// wireSessionState connects the engine to the post store through the
// domain.SessionState seam (SQLite today, swappable) and verifies post
// excerpts against approved views. Every agent gets the feed tools; the
// actor is derived from the run, never from arguments.
//
// No on-disk feed export: the ward shell is unsandboxed (same uid), so any
// file under the home is model-readable and would bypass feed authorization
// (review P0). Users read feeds through the Timeline/SSE stream, which
// already carries every mutation as a metadata-only event.
func wireSessionState(eng *einoengine.Adapter, db *store.Store) {
	eng.SetSessionState(
		func(string) domain.SessionState { return db.SessionStateOf().Writer(db.NewApprovedViewVerifier()) },
		db.NewApprovedViewVerifier(),
		nil,
	)
}

// loadCompactionFormat reads the operator's config/prompts/compaction.md if
// present. Absent (never seeded, or deliberately deleted) = built-in format.
// The file supplies the summary's FORMAT only; the host rules are
// prepended by the summarizer and cannot be removed by editing the file.
func loadCompactionFormat(paths config.Paths) []byte {
	raw, err := os.ReadFile(filepath.Join(paths.ConfigDir("prompts"), config.CompactionPromptName))
	if err != nil {
		return nil // absent or unreadable: built-in format
	}
	if len(raw) > 64*1024 {
		return nil // absurd size: treat as absent rather than blow the summary prompt
	}
	return raw
}

// wireCompactor binds the kernel compaction policy to the daemon per run:
// the summarizer (the configured cheap model, or the run's own), the same
// input budget the run uses, and the operator's compaction.md format.
func configureCompactors(engine *einoengine.Adapter, provStore *providers.Store, budget func(string, string) (int, error), paths config.Paths, summarizer string) {
	engine.SetCompactorFactory(wireCompactor(provStore, budget, paths, summarizer))
}

func wireCompactor(provStore *providers.Store, budget func(string, string) (int, error), paths config.Paths, summarizer string) func(string, string) domain.Compactor {
	svc := &compaction.Service{PreserveExactEvidence: true, Summarizer: compaction.LLMSummarizer{
		Completer: llmCaller{provStore, providers.NewChatClient()},
		InputBudget: func(p, m string) int {
			n, err := budget(p, m) // the summarizer preflights against the same budget; a config error reads as "no budget"
			if err != nil {
				return 0
			}
			return n
		},
		Format: loadCompactionFormat(paths),
	}}
	if summarizer != "" { // syntax validated at load
		p, m, _ := strings.Cut(summarizer, "/")
		svc.DefaultModel = &compaction.ModelRef{Provider: p, Model: m}
	}
	return func(providerName, modelID string) domain.Compactor {
		return svc.For(compaction.ModelRef{Provider: providerName, Model: modelID})
	}
}
