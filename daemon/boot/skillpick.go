package boot

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"zbot/daemon/chat"
	hookslib "zbot/engine/einohand/lib/hooks"
	"zbot/engine/einohand/lib/registry"
	zbotstore "zbot/engine/einohand/lib/store"
	handskills "zbot/engine/einohand/skills"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// A picked skill (S2a). The person chose a skill for one message: the chat
// service asks this seam to admit it before anything is stored, and hands
// the exchange what was admitted. The pick is admitted as the verb admits a
// load — the same rows, roots and rules — and reviewed by the same hooks.

// hookReviewBytes is the 4 KiB of a result a post-tool hook is given to
// review (the engine's own limit, capability_dispatch.go).
const hookReviewBytes = 4 << 10

// activeWardView names the ward a session has active, asked when a load is
// admitted — so a ward entered or left mid-run is honoured (S6).
type activeWardView func() *domain.WardView

// skillRootsFor names, for a skill's source, the directory a load may read
// it under: the home's skills, the shared root while the operator has it
// enabled, and the active ward's own — its primary `.zbot/skills` or its
// legacy `.agents/skills`, each by its own containment check. An indexed
// path is not permission to read; the root is.
func skillRootsFor(home string, reg *registry.Registry, view activeWardView) handskills.LoadRoots {
	return func(e registry.SkillEntry) (string, bool) {
		source, ward, isWard := strings.Cut(e.Source, ":")
		switch {
		case isWard && source == "ward":
			v := view()
			if v == nil || v.Name != ward || v.Dir == "" {
				return "", false
			}
			primary, legacy := filepath.Join(v.Dir, ".zbot", "skills"), filepath.Join(v.Dir, ".agents", "skills")
			if strings.HasPrefix(e.Location, legacy+string(filepath.Separator)) {
				return legacy, true
			}
			return primary, true
		case source == "shared":
			root, enabled := reg.SharedSkillSource()
			return root, enabled
		case source == "user":
			return filepath.Join(home, "skills"), true
		}
		return "", false
	}
}

// newPickEventID is an id for a pick's events: no run exists yet, so the
// id carries a suffix of its own.
func newPickEventID() string {
	return fmt.Sprintf("evt-%d-pick", time.Now().UnixNano())
}

// emitPickHookDecision puts a hook's decision on the Timeline the way the
// engine writes it for the verb ("hook PreToolUse skill_load: block — …"):
// durable first, then live with the same id, under the session's id.
func emitPickHookDecision(ctx context.Context, db *zbotstore.Store, bus *eventbus.Bus, sessionID string, ev domain.HookEvent, d domain.HookDecision) {
	text := fmt.Sprintf("hook %s %s: %s", ev.Event, ev.ToolName, d.Action)
	if d.Reason != "" {
		text += " — " + d.Reason
	}
	payload, _ := json.Marshal(map[string]any{"text": text, "agent": "root", "hook": d, "event": ev.Event})
	evt := zbotstore.Event{ID: newPickEventID(), SessionID: sessionID, Kind: string(domain.EventHookDecision), Payload: string(payload)}
	if err := db.AppendEvent(evt); err == nil && bus != nil {
		if err := bus.Publish(context.WithoutCancel(ctx), domain.TimelineEvent{ID: evt.ID, SessionID: sessionID, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.EventHookDecision, Text: text, Hook: &d}); err != nil {
			log.Printf("zbotd: skill pick: live frame: %v", err)
		}
	}
}

// reviewPick runs the hooks a load runs, for a pick, before anything is
// stored: a pre-tool block refuses with the hook's reason; a post-tool block
// refuses; an envelope longer than a hook reviews is refused when a hook
// matched or the runner cannot say, and when the runner fails outright. The
// envelope reviewed is the one that will be delivered, but for the id — a
// fixed sixteen characters, chosen per send once the recall is known.
func reviewPick(ctx context.Context, db *zbotstore.Store, bus *eventbus.Bus, sessionID string, runner *hookslib.Runner, pick *handskills.PreparedPick) error {
	envelope := handskills.PickSkillIntro + "\n" + pick.Block(strings.Repeat("0", handskills.PickIDBytes*2))
	input := map[string]any{"name": pick.Name, "picked_by": "person"}
	pre := domain.HookEvent{Event: domain.HookPreToolUse, SessionID: sessionID, ToolName: handskills.LoadName, ToolInput: input}
	d, err := runner.Run(ctx, pre)
	if err != nil {
		d = domain.HookDecision{Action: domain.HookWarn, Reason: "hook runner error: " + err.Error()}
	}
	emitPickHookDecision(ctx, db, bus, sessionID, pre, d)
	if d.Action == domain.HookBlock {
		return &chat.SkillRefusal{Reason: fmt.Sprintf("skill_pick: %q was blocked by a hook — %s", pick.Name, d.Reason)}
	}
	post := domain.HookEvent{Event: domain.HookPostToolUse, SessionID: sessionID, ToolName: handskills.LoadName, ToolInput: input,
		Payload: map[string]any{"output": envelope, "failed": false}}
	d, err = runner.Run(ctx, post)
	if err != nil {
		d = domain.HookDecision{Action: domain.HookWarn, Reason: "hook runner error: " + err.Error()}
	}
	emitPickHookDecision(ctx, db, bus, sessionID, post, d)
	switch {
	case d.Action == domain.HookBlock:
		return &chat.SkillRefusal{Reason: fmt.Sprintf("skill_pick: %q was not approved by a post-tool hook", pick.Name)}
	case err != nil && len(envelope) > hookReviewBytes:
		return &chat.SkillRefusal{Reason: fmt.Sprintf("skill_pick: %q could not be reviewed — the hook runner failed", pick.Name)}
	case len(envelope) > hookReviewBytes:
		ran, said := d.Context["hooks"].([]string)
		if !said || len(ran) > 0 {
			return &chat.SkillRefusal{Reason: fmt.Sprintf("skill_pick: %q is %d bytes, over the %d a post-tool hook may review, so it was refused rather than delivered unseen", pick.Name, len(envelope), hookReviewBytes)}
		}
	}
	return nil
}
