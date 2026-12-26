package boot

import (
	"context"
	"log"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/skills"
)

// newSkillSuggester is the operator's two skill-suggestion decisions —
// whether skills are offered, and whether a decision model served on this
// device re-ranks them — read on every send (U2). When a model is configured
// it is loaded as the daemon starts, so the first message does not find it
// cold: a send gives the ranker 1.5 s, and a cold model takes longer.
func newSkillSuggester(ctx context.Context, home string, lookup func(string) (providers.Provider, error), product string) *chat.SkillSuggester {
	suggest := chat.NewSkillSuggester(home, lookup)
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), skills.WarmTimeout)
		defer cancel()
		if err := suggest.Warm(ctx); err != nil {
			log.Printf("%s: the decision model was not warmed at start: %v", product, err)
		}
	}()
	return suggest
}
