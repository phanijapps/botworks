// The run prologue shared by the legacy loop and the ADK path
// (extracted from adapter.go, LOC budget): attribution, the emit
// closure, the cached chat model and the goal row.

package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// emitFunc is the run's durable-first emit (attempted append → publish
// → stream) with the run's attribution and child surface rule baked in.
type emitFunc func(kind domain.TimelineEventKind, text string)

// runSetup is what a run's prologue produces.
type runSetup struct {
	in        runInput
	events    chan domain.TimelineEvent
	chatModel chatGenerator
	emit      emitFunc
	telemetry *executionTelemetry
}

// prepareRun runs the prologue every run (root or child) shares. A
// failure is DESCRIBED on the stream and finishes the execution before
// it returns (the caller only forwards the error).
func (a *Adapter) prepareRun(ctx context.Context, events chan domain.TimelineEvent, in runInput) (*runSetup, error) {
	// Attribution for this run: host-level events (ward transitions)
	// and — for the root — the execution row's agent column (rows are
	// created before the run knows its agent).
	if !in.isChild {
		a.setRunAttribution(in.sessionID, in)
		_ = a.st.SetExecutionAgent(in.execID, in.agent()) //nolint:errcheck // provenance only; attribution still rides the events
	}
	s := &runSetup{in: in, events: events}
	s.emit = func(kind domain.TimelineEventKind, text string) {
		chanKind, agent := kind, in.agent()
		if in.isChild {
			// Child steps surface in the parent's stream as delegation
			// events (the durable rows keep the original kinds under
			// the child's execution, attributed by agent).
			chanKind = domain.EventDelegation
		}
		evt := domain.TimelineEvent{
			ID: a.idGen(), SessionID: in.sessionID, ExecutionID: in.execID, Kind: chanKind,
			Text: text, Agent: agent,
		}
		// ATTEMPTED-durable-first (F-15, pinned by characterization tests):
		// the append error is IGNORED — publish and stream happen anyway, so
		// clients may observe events that failed to persist. The chat site
		// does the OPPOSITE (skips publish on append failure). The
		// retry/log/publish-anyway policy is owned by follow-up
		// backend-engine-run-ownership.
		payload, _ := json.Marshal(map[string]any{"text": text, "agent": agent})
		_ = a.st.AppendEvent(store.Event{
			ID: evt.ID, SessionID: in.sessionID, ExecutionID: in.execID,
			Kind: string(kind), Payload: string(payload),
		})
		if a.bus != nil {
			_ = a.bus.Publish(context.Background(), evt) // ctx-ok: F-15 fire-and-forget emit
		}
		select {
		case events <- evt:
		case <-ctx.Done():
		}
	}

	// SessionStart first, before anything can fail: every SessionEnd then
	// has its start on the record.
	a.sessionStart(ctx, events, in)
	if in.localOnly {
		s.emit(domain.EventAgentStep, "engine: local-only policy disables shared memory writes and model-based compaction")
	} else if in.rootLocal {
		s.emit(domain.EventAgentStep, "engine: local or unknown model locality disables model-based compaction")
	}

	// Build or reuse the chat model (cached per provider+model+key to
	// avoid re-initializing the HTTP client on every run).
	modelKey := in.providerName + "/" + in.modelID + "/" + hashToken(in.token) + "\x00" + in.prov.BaseURL
	a.mu.Lock()
	chatModel, ok := a.models[modelKey]
	a.mu.Unlock()
	if !ok {
		var err error
		chatModel, err = a.newModel(ctx, in.prov, in.token, in.modelID)
		if err != nil {
			s.emit(domain.EventAgentStep, "engine: failed to create chat model: "+err.Error())
			a.finishRun(ctx, events, in, "failed", err.Error(), 0, 0)
			return nil, fmt.Errorf("engine: chat model: %w", err)
		}
		a.mu.Lock()
		a.models[modelKey] = chatModel
		a.mu.Unlock()
	}
	s.chatModel = chatModel

	// Append the goal as the opening user message.
	goal, err := a.st.Append(store.Message{
		ID: fmt.Sprintf("msg-goal-%d-%d", time.Now().UnixNano(), nextID()), SessionID: in.sessionID,
		ExecutionID: in.execID, Role: "user", Agent: in.agent(), Content: in.goal,
	})
	if err != nil {
		s.emit(domain.EventAgentStep, "engine: failed to persist goal: "+err.Error())
		a.finishRun(ctx, events, in, "failed", err.Error(), 0, 0)
		return nil, fmt.Errorf("engine: persist goal: %w", err)
	}
	if !in.isChild && in.attemptID != nil {
		// Unknown locality is restricted just like local for later recovery.
		local := in.localOnly || in.rootLocal
		id, err := a.st.BeginGoalAttempt(in.sessionID, in.execID, goal.ID, in.providerName, in.modelID, goal.Seq, providers.Fingerprint(in.prov), local)
		if err != nil {
			s.emit(domain.EventAgentStep, "engine: failed to record goal attempt")
			a.finishRun(ctx, events, in, "failed", err.Error(), 0, 0)
			return nil, fmt.Errorf("engine: record goal attempt: %w", err)
		}
		*in.attemptID = id
		if in.admission != nil {
			in.admission.setAttemptID(id)
		}
		if in.attemptStartSeq != nil {
			*in.attemptStartSeq = goal.Seq
		}
	}
	s.emit(domain.EventSession, fmt.Sprintf("goal: %s", in.goal))
	if in.plan != nil {
		if err := in.plan.create(ctx); err != nil {
			if !in.plan.active() {
				return s, nil // no plan to enforce; preserve the existing append-failure posture
			}
			s.emit(domain.EventAgentStep, "engine: failed to persist goal plan")
			a.finishRun(ctx, events, in, "failed", err.Error(), 0, 0)
			return nil, fmt.Errorf("engine: persist goal plan: %w", err)
		}
	}
	return s, nil
}

// appendAssistant persists one assistant row (intent, final answer or
// the nudged non-answer) under the run's execution, with the step's
// usage — the legacy row shape and ID scheme (msg-<kind>-<nano>-<seq>).
func (a *Adapter) appendAssistant(in runInput, kind string, m *schema.Message, toolCalls string) error {
	id := fmt.Sprintf("msg-%s-%d-%d", kind, time.Now().UnixNano(), nextID())
	provider, model, _, _ := in.selectedModel()
	row := store.Message{
		ID: id, SessionID: in.sessionID,
		ExecutionID: in.execID, Role: "assistant", Agent: in.agent(), Content: m.Content, Reasoning: m.ReasoningContent,
		ToolCalls: toolCalls, Provider: provider, Model: model,
		PromptTokens: usageOrNull(m.ResponseMeta, true), CompletionTokens: usageOrNull(m.ResponseMeta, false),
	}
	var err error
	if len(m.ToolCalls) > 0 {
		_, err = a.appendToolIntent(in, row)
	} else {
		_, err = a.st.Append(row)
	}
	if err != nil {
		return err
	}
	if in.ids != nil && len(m.ToolCalls) > 0 {
		in.ids.recordIntent(m.ToolCalls[0].ID, id) // compaction cites this row for the intent
	}
	return nil
}

func (a *Adapter) appendToolIntent(in runInput, row store.Message) (store.Message, error) {
	attempt := in.attemptID
	if in.isChild {
		attempt = in.sourceAttemptID
	}
	if attempt != nil {
		if *attempt == "" {
			return row, fmt.Errorf("tool intent attempt is unavailable")
		}
		return a.st.AppendToolIntent(row, *attempt)
	}
	return a.st.Append(row) // older/non-goal paths have no attempt proof
}

func (a *Adapter) failLegacyToolIntent(ctx context.Context, events chan domain.TimelineEvent, in runInput, telemetry *executionTelemetry, emit emitFunc, step int, tokensIn, tokensOut int64, err error) error {
	telemetry.fail(ctx, err, step)
	emit(domain.EventAgentStep, "engine: could not persist tool intent")
	a.finishRun(ctx, events, in, "failed", "could not persist tool intent", tokensIn, tokensOut)
	return fmt.Errorf("engine: persist tool intent: %w", err)
}
