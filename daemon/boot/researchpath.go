package boot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"zbot/engine/einohand/skills"

	"zbot/shard/memory/alaya"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/registry"
	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/sysprompt"

	"zbot/zh/domain"
)

// wireSessionModel wires the add-chat-modes session plumbing: the
// ward binder (every ward enter in the engine updates the session row
// — the sidebar re-groups; restarts re-enter from the binding) and the
// research path (research sessions run the engine pipeline in their
// own transcript — the chat IS the research surface).
func wireSessionModel(chatSvc *chat.Service, kit *engineKit, runEngine domain.AgentEngine, db *zbotstore.Store, wardsBound bool) {
	wireResearchPath(chatSvc, kit, runEngine, db, wardsBound)
}

// modelrouting.WardOrchestratorModel is the wrapper's per-ward orchestrator lookup:
// the session's bound ward's .zbot/config.yaml provider/model, or ""
// (inherit the picker default).
// wireResearchPath routes research-SESSION sends through the engine's
// full pipeline (the session model, add-chat-modes): the wrapped engine
// (the wrapper composes the prompt → the engine's bounded run) executes the send
// in the SAME session's transcript; the outcome is every row the run
// appended. The exchange completes as a unit. The engine can send a
// provisional final answer on the independent session event stream.
//
// wardsBound: whether this daemon has a ward vault. Without one, the
// restart-recovery block below is SKIPPED — EnsureWard cannot succeed and
// its "self-heal" would erase a ward binding that a vaulted daemon (the
// donor today, agent-jk/08 tomorrow) wrote into the SAME ~/.zbot (07,
// reviewer P1: a wards-less daemon must not mutate rows it cannot understand).
func wireResearchPath(chatSvc *chat.Service, kit *engineKit, runEngine domain.AgentEngine, db *zbotstore.Store, wardsBound bool) {
	chatSvc.SetResearchPath(func(ctx context.Context, sessionID, text, providerName, model string) chat.SendOutcome {
		failBeforeStart := func(err error) chat.SendOutcome {
			_ = db.AbandonExecution("exec-root-"+sessionID, "interrupted: the run could not start: "+err.Error()) //nolint:errcheck // best effort
			return chat.SendOutcome{Err: err}
		}
		before, err := db.LatestSeq(sessionID)
		if err != nil {
			return failBeforeStart(err)
		}
		// Restart recovery: a session whose row carries a ward binding
		// re-enters it on the fresh host BEFORE the run (the binding is
		// durable; the in-memory host is not). A ward that no longer
		// exists self-heals to unbound.
		if sess, serr := db.Session(sessionID); wardsBound && serr == nil && sess != nil && sess.Ward != "" && kit.ensureWard != nil {
			if werr := kit.ensureWard(ctx, sessionID, sess.Ward); werr != nil {
				if sess.Agent != "" || zbotstore.IsWardenID(sessionID) || errors.Is(werr, domain.ErrWardOrphaned) {
					return failBeforeStart(werr)
				}
				log.Printf("zbotd: session %s ward %q unavailable (%v) — unbinding", sessionID, sess.Ward, werr)
				if uerr := db.SetSessionWard(sessionID, ""); uerr != nil {
					log.Printf("zbotd: session %s unbind failed: %v", sessionID, uerr)
				}
			}
		}
		if strings.TrimSpace(text) == "" && zbotstore.AttachmentSendFrom(ctx).ID != "" {
			text = "Review the attached files."
		}
		events, err := runEngine.RunGoal(ctx, domain.GoalRequest{
			SessionID: sessionID, Goal: text, Model: providerName + "/" + model,
		})
		if err != nil {
			// The run never started, so the engine never took ownership of
			// the root row SendIn reopened as 'running' (a model that does
			// not resolve, a context already cancelled because the browser
			// closed before the run started). Close it here or it reads as a live
			// run forever — the orphan class of 2026-12-01.
			return failBeforeStart(err)
		}
		for range events { // drain to completion — the transcript is the truth
		}
		// A FAILED run must not surface as a successful exchange with no
		// answer: the root execution carries the terminal status, so a
		// failure propagates as the outcome's typed error (the rows it
		// managed to append still ride along, like the lean path's
		// persisted-user-row semantics). Cancelled runs are deliberate
		// stops — the transcript stands, no error.
		delivery := domain.StartPhase(ctx, domain.Delivery)
		status, errMsg, serr := db.ExecutionResult("exec-root-" + sessionID)
		if serr != nil {
			delivery.End(serr)
			return chat.SendOutcome{Err: serr}
		}
		rows, err := db.Replay(sessionID, before, 500)
		delivery.End(err)
		if status == "cancelled" {
			domain.TurnFrom(ctx).MarkOutcome(domain.Cancelled)
		}
		if err != nil {
			return chat.SendOutcome{Err: err}
		}
		end := before
		for _, r := range rows {
			if r.Seq > end {
				end = r.Seq
			}
		}
		if status == "failed" {
			msg := errMsg
			if msg == "" {
				msg = "research run failed"
			}
			return chat.SendOutcome{Rows: rows, EndCursor: end, Err: fmt.Errorf("research: %s", msg)}
		}
		return chat.SendOutcome{Rows: rows, EndCursor: end}
	})
}

// wireLeanChat wires the quick-chat (chat-type session) composition: the
// quick_chat kind renders the exchange's ONE system message — the lean
// persona's sections in the kind's order — and the memory recall (alaya
// fused recall, minus resource-index records) rides the turn instead (S0).
// The kind is split: its recall section out of the system message and into
// the request's copy of the person's message, so the system message is the
// same bytes on every send and a provider's prompt cache can serve it and
// the history under it. While the kind lists the recall input, the system
// message carries one stable sentence giving the typed request precedence
// over the remembered block. A kind without the section delivers no recall.
// A broken kind fails the exchange, as a broken composed prompt did.
func wireLeanChat(chatSvc *chat.Service, alayaSys *alaya.System, renderer *sysprompt.Renderer, skillRows func(sessionID string) []registry.SkillEntry, suggest *chat.SkillSuggester) {
	// The proposer's decision is made before the person's row is stored (U1):
	// the service asks, and the row remembers. The composer only lays it in.
	chatSvc.SetSkillOfferer(func(ctx context.Context, text string) ([]skills.Suggestion, int) {
		return suggest.OfferFromRows(ctx, func() []registry.SkillEntry { return skillRows("default") }, text)
	})
	chatSvc.SetPromptComposer(func(ctx context.Context, text string) (chat.ComposedPrompt, error) {
		kind, err := renderer.PinSplitter(sysprompt.KindQuickChat)
		if err != nil {
			return chat.ComposedPrompt{}, err
		}
		var hits, facts []string
		if kind.Lists("recall") && alayaSys != nil {
			recall := domain.StartPhase(ctx, domain.Recall)
			page, err := alayaSys.Recall(ctx, domain.RecallRequest{Query: text, Limit: 6}, domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"})
			recall.End(err)
			if err == nil {
				hits, facts = chat.CompactRecall(page.Items)
			}
		}
		prompt, err := leanPrompt(kind, hits, sysprompt.SkillGuidance, chat.RecallInstructions)
		prompt.RecallFacts = facts
		if err != nil {
			return chat.ComposedPrompt{}, err
		}
		// the proposer (S3, U2): the turn carries the decision made before
		// the person's row was stored — nothing when suggestions are off or
		// nothing matched, and never anything on a picked send. Quick Chat is
		// the default session.
		if offered, tier, ok := chat.OfferFrom(ctx); ok {
			prompt.Offer, prompt.OfferTier = skills.OfferBlock(offered), tier
		}
		return prompt, nil
	})
}

// leanPrompt is the quick-chat prompt for one message: the kind split so the
// system message is the same bytes whatever was recalled (S0), the recall in
// the turn, and — while the kind lists the recall input — one stable
// guidance sentence in the system message giving the typed request
// precedence over the remembered block. It is added whether or not anything
// was recalled: a sentence that came and went would make the head change.
// Each sentence in guidance is appended the same way — constant text the
// plane depends on (the loaded-skill sentence, S1).
func leanPrompt(kind *sysprompt.Splitter, hits []string, guidance ...string) (chat.ComposedPrompt, error) {
	system, turn, err := kind.Split(sysprompt.Inputs{"recall": func() (string, error) { return sysprompt.RecallBody(hits), nil }}, "recall")
	if err != nil {
		return chat.ComposedPrompt{}, err
	}
	if kind.Lists("recall") {
		guidance = append([]string{sysprompt.RecallGuidance}, guidance...)
	}
	for _, sentence := range guidance {
		if strings.TrimSpace(sentence) != "" {
			system = strings.TrimSpace(system + "\n\n" + sentence)
		}
	}
	return chat.ComposedPrompt{System: system, Turn: turn}, nil
}
