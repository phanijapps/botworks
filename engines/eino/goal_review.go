package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// EvidenceReviewRequest binds the independent review to the root provider.
type EvidenceReviewRequest struct {
	SessionID, Agent, Provider, Model, ProviderFingerprint string
	RequireLocal                                           bool
	ModelTimeoutMS                                         int
	Packet                                                 EvidenceReviewPacket
}

// EvidenceReviewResult carries only the reviewer's outcome and reported usage.
type EvidenceReviewResult struct {
	Model, Text, FinishReason string
	TokensIn, TokensOut       int64
}

// EvidenceReviewer reauthorizes the packet, invokes a distinct model and calls
// finish while its current policy lease is still held.
type EvidenceReviewer func(context.Context, EvidenceReviewRequest, func(string) error, func(EvidenceReviewResult, error) error) error

func reserveADKReviewBudget(st *runState) func() bool {
	return func() bool {
		if st.calls+1 >= st.steps {
			return false
		}
		st.steps-- // reserve one model call for synthesis
		return true
	}
}

func reserveLegacyReviewBudget(currentStep, steps *int) func() bool {
	return func() bool {
		if *currentStep+2 >= *steps {
			return false
		}
		*steps-- // reserve one model call for synthesis
		return true
	}
}

// SetEvidenceReviewer installs the host's independent, policy-bound reviewer.
func (a *Adapter) SetEvidenceReviewer(review EvidenceReviewer) { a.evidenceReviewer = review }

type goalSynthesisTool struct {
	in      runInput
	adapter *Adapter
	events  chan domain.TimelineEvent
}

func (goalSynthesisTool) Def() domain.Def {
	return domain.Def{Name: goalSynthesisReviewTool, Description: "Request an independent, unverified assessment of whether approved evidence covers the entire goal without unresolved conflicts. If accepted, stop exploring and synthesize. Requires completed steps, explicit user criteria, and complete authorized sources.", ParamsJSON: `{"type":"object","properties":{},"additionalProperties":false}`}
}
func (t goalSynthesisTool) Exec(ctx context.Context, _ string) domain.Result {
	if t.adapter.evidenceReviewer == nil || t.in.admission == nil || t.in.chargeReview == nil {
		return domain.Result{Err: errors.New("evidence review unavailable"), Failed: true}
	}
	return domain.Result{Output: "Independent evidence review requested.", AfterApproval: func() (string, error) { return t.assess(ctx) }}
}

func (t goalSynthesisTool) assess(ctx context.Context) (string, error) {
	finish, err := t.in.admission.beginReview()
	if err != nil {
		return "", err
	}
	defer finish(false)
	packet, err := t.in.evidenceReviewPacket(ctx, t.adapter)
	if err != nil {
		return "", err
	}
	req := EvidenceReviewRequest{SessionID: t.in.sessionID, Agent: t.in.agent(), Provider: t.in.providerName, Model: t.in.modelID, ProviderFingerprint: providers.RoutingFingerprint(t.in.prov), RequireLocal: t.in.rootLocal || t.in.localOnly, ModelTimeoutMS: t.in.budget.ModelTimeoutMS, Packet: packet}
	var started time.Time
	var selected string
	committed := false
	stopObservation := func() {}
	defer func() { stopObservation() }()
	start := func(model string) error {
		provider, id, ok := strings.Cut(model, "/")
		if !ok || provider != req.Provider || id == "" || id == req.Model || !started.IsZero() {
			return errors.New("evidence review: reviewer must be a distinct model on the original provider")
		}
		if !t.in.chargeReview() {
			return errors.New("evidence review: model-call budget exhausted")
		}
		selected, started = model, time.Now()
		if err := t.emit(ctx, domain.EvidenceReview{Status: "started", Model: model, UsageStatus: "pending"}, nil, store.ReviewInstructions{}); err != nil {
			return err
		}
		stopObservation = t.observeSlowReview(ctx)
		return nil
	}
	commit := func(result EvidenceReviewResult, callErr error) error {
		// Stop observation before publishing the terminal verdict, so a slow
		// notification cannot arrive after the review has finished.
		stopObservation()
		stopObservation = func() {}
		if started.IsZero() || result.Model != selected {
			return errors.New("evidence review: reviewer identity mismatch")
		}
		status := "failed"
		if callErr == nil && result.FinishReason == "stop" && validateReviewVerdict(result.Text, packet) == nil {
			status = "sufficient"
		} else if callErr == nil {
			status = "insufficient"
		}
		if ctx.Err() != nil {
			status = "failed"
			callErr = ctx.Err()
		}
		if status == "sufficient" {
			current, err := t.in.evidenceReviewPacket(ctx, t.adapter)
			if err != nil || !reflect.DeepEqual(packet, current) {
				status = "failed"
				callErr = errors.New("evidence review: evidence changed")
			}
		}
		duration := time.Since(started).Milliseconds()
		event := domain.EvidenceReview{Status: status, Model: selected, UsageStatus: "unknown", DurationMS: &duration}
		if result.TokensIn > 0 || result.TokensOut > 0 {
			event.UsageStatus = "available"
			event.TokensIn = &result.TokensIn
			event.TokensOut = &result.TokensOut
		}
		if status == "sufficient" {
			if err := t.in.admission.commitUnsteered(func() error { return t.emit(ctx, event, packet.Sources, packet.Instructions) }); err != nil {
				return err
			}
		} else if err := t.emit(ctx, event, nil, store.ReviewInstructions{}); err != nil {
			return err
		}
		if status != "sufficient" {
			if callErr != nil {
				return errors.New("evidence review: assessment failed")
			}
			return errors.New("evidence review: goal coverage or conflicts remain unresolved")
		}
		// Once the durable sufficient verdict is recorded, close admission
		// even if cancellation arrives concurrently; replay then agrees with
		// the committed stop and no new tool work can be admitted.
		finish(true)
		committed = true
		return nil
	}
	if err := t.adapter.evidenceReviewer(ctx, req, start, commit); err != nil {
		return "", err
	}
	if !committed {
		return "", errors.New("evidence review: no committed verdict")
	}
	return "Independent assessment found the supplied evidence sufficient for synthesis; it remains unverified. Stop exploring and answer with citations and uncertainty.", nil
}

func (t goalSynthesisTool) emit(ctx context.Context, review domain.EvidenceReview, sources []store.SynthesisEvidence, instructions store.ReviewInstructions) error {
	now := time.Now().UTC()
	text := fmt.Sprintf("Independent evidence assessment: %s (unverified)", review.Status)
	if review.Model != "" {
		text += " · " + review.Model
	}
	if review.DurationMS != nil {
		text += fmt.Sprintf(" · %d ms", *review.DurationMS)
	}
	if review.TokensIn != nil && review.TokensOut != nil {
		text += fmt.Sprintf(" · %d tokens in / %d out", *review.TokensIn, *review.TokensOut)
	}
	event := domain.TimelineEvent{ID: t.adapter.idGen(), SessionID: t.in.sessionID, ExecutionID: t.in.execID, Agent: t.in.agent(), Kind: domain.EventAgentStep, Timestamp: now, Text: text, EvidenceReview: &review}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	record := store.Event{ID: event.ID, SessionID: event.SessionID, ExecutionID: event.ExecutionID, Kind: string(event.Kind), Payload: string(payload), CreatedAt: now.Format(time.RFC3339Nano)}
	if len(sources) == 0 {
		if err := t.adapter.st.AppendEvent(record); err != nil {
			return err
		}
	} else {
		if t.in.attemptID == nil || sources[0].NativeRef == nil {
			return errors.New("evidence review: source ward unavailable")
		}
		ward := sources[0].NativeRef.Ward
		for _, source := range sources {
			if source.NativeRef == nil || source.NativeRef.Ward.Ward != ward.Ward || source.NativeRef.Ward.Token != ward.Token || source.NativeRef.Ward.Policy != ward.Policy {
				return errors.New("evidence review: source wards differ")
			}
		}
		// An unhosted review (sources fetched outside any ward) commits
		// with the plain two-phase guard: no host to bind. A hosted one
		// binds the commit to the ward's identity.
		guard := func(prepare, commit func() error) error {
			if err := prepare(); err != nil {
				return err
			}
			return commit()
		}
		if t.in.wardHost != nil && !ward.IsUnhosted() {
			guard = func(prepare, commit func() error) error { return t.in.wardHost.WithSourceCommit(ward, prepare, commit) }
		}
		if err := t.adapter.st.CommitEvidenceReview(ctx, record, *t.in.attemptID, sources, instructions, guard); err != nil {
			return err
		}
	}
	if t.adapter.bus != nil {
		_ = t.adapter.bus.Publish(context.WithoutCancel(ctx), event) //nolint:errcheck // ctx-ok: persisted review survives cancellation
	}
	select {
	case t.events <- event:
	case <-ctx.Done():
	default: // durable event and bus publication already happened
	}
	return nil
}
