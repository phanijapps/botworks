package boot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"zbot/shard/memory/alaya"

	"zbot/daemon/chat"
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
// appended. The exchange completes as a unit — the engine pipeline is
// not a token stream.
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
		status, errMsg, serr := db.ExecutionResult("exec-root-" + sessionID)
		if serr != nil {
			return chat.SendOutcome{Err: serr}
		}
		rows, err := db.Replay(sessionID, before, 500)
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
// persona's sections in the kind's order, the memory recall (alaya fused
// recall, minus resource-index records) inside it as the context section.
// A broken kind fails the exchange, as a broken composed prompt did.
func wireLeanChat(chatSvc *chat.Service, alayaSys *alaya.System, renderer *sysprompt.Renderer) {
	chatSvc.SetPromptComposer(func(ctx context.Context, text string) (string, error) {
		page, err := alayaSys.Recall(ctx, domain.RecallRequest{Query: text, Limit: 6}, domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"})
		var hits []string
		for _, h := range page.Items { // recall is best-effort: an error leaves no hits, no context section
			if err != nil || h.Record.Kind.IsResourceKind() {
				continue
			}
			hits = append(hits, h.Record.Content)
		}
		inputs := sysprompt.Inputs{"recall": func() (string, error) { return sysprompt.RecallBody(hits), nil }}
		return renderer.Render(sysprompt.KindQuickChat, inputs, false)
	})
}
