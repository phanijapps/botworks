package boot

// The skill index's semantic fields, wired (35b). The writer is the
// registry's (one completion per skill version, background only); boot
// names the model — the cheapest configured one, or the operator's
// `skills.semantic_model` — and places the call through the provider's
// own endpoint with the credential resolved per call. The catalog is
// read per pick: mountEngine fills it after the writer is built.

import (
	"context"
	"fmt"
	"strings"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelrouting"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

func newSemanticWriter(ctx context.Context, home string, kit *engineKit, store *providers.Store, override string, vault domain.WardVault) *registry.SemanticWriter {
	completer := providers.NewChatClient()
	sharedRoot := config.SharedSkillDirectory()
	return &registry.SemanticWriter{
		Index: SkillIndexPath(home),
		Ctx:   ctx,
		Allow: func(entry registry.SkillEntry) bool {
			if entry.Source == "shared" || registry.SharedSkillPath(sharedRoot, entry.Location) {
				return false
			}
			ward, isWard := strings.CutPrefix(entry.Source, "ward:")
			if !isWard {
				return true
			}
			if vault == nil {
				return false
			}
			local, err := vault.LocalOnlyWard(ward)
			return err == nil && !local
		},
		Pick: func() (string, string) {
			return modelrouting.CheapestConfigured(kit.catalog, store, override)
		},
		Ask: func(ctx context.Context, model, prompt string) (string, int, error) {
			name, id, ok := strings.Cut(model, "/")
			if !ok || name == "" || id == "" {
				return "", 0, fmt.Errorf("skills: not a qualified model: %q", model)
			}
			provider, token, err := store.ResolvedLookup(ctx, name)
			if err != nil {
				return "", 0, err
			}
			res, err := completer.ChatCompletion(ctx, provider, id, token, []providers.ChatMessage{{Role: "user", Content: prompt}}, nil)
			if err != nil {
				return "", 0, err
			}
			return res.Message.Content, int(res.Usage.PromptTokens + res.Usage.CompletionTokens), nil
		},
	}
}
