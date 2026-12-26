// Package synthesis runs explicit tool-free retries over approved evidence.
package synthesis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// Completer makes a single OpenAI-compatible completion without tools.
type Completer interface {
	ChatCompletion(context.Context, providers.Provider, string, string, []providers.ChatMessage, []providers.ChatToolDef) (providers.ChatResponse, error)
}

// Service owns synthesis attempts and their cancellation.
type Service struct {
	Store             *store.Store
	Providers         *providers.Store
	Completer         Completer
	Bus               *eventbus.Bus
	SlowObservationMS int
	LocalPolicy       func(string) (bool, error)
	ResolvedLocal     func(providers.Provider, string) bool
	InputBudget       func(string, string) (int, error)
	AuthorizeReuse    func(string, string, []store.SynthesisEvidence) error
	DispatchModel     func(context.Context, string, string, []store.SynthesisEvidence, providers.Provider, string, bool, func(providers.Provider, string) error, func() error) error
	CommitEvidence    func(context.Context, store.Message, store.Event, int64, int64, []store.SynthesisEvidence) error
	mu                sync.Mutex
	cancels           map[string]context.CancelFunc
	closing           bool
	workers           sync.WaitGroup
}

// CanReuse checks current admission without starting a retry.
func (s *Service) CanReuse(sessionID, agent string, evidence []store.SynthesisEvidence) error {
	_, err := s.authorizedEvidence(sessionID, agent, evidence)
	return err
}

// authorizedEvidence excludes projections whose current policy cannot be
// established. Dispatch still rechecks the resulting set under the policy lock.
func (s *Service) authorizedEvidence(sessionID, agent string, evidence []store.SynthesisEvidence) ([]store.SynthesisEvidence, error) {
	if s.AuthorizeReuse == nil || s.DispatchModel == nil {
		return nil, errors.New("synthesis: current evidence authorization unavailable")
	}
	allowed := make([]store.SynthesisEvidence, 0, len(evidence))
	for _, item := range evidence {
		if s.AuthorizeReuse(sessionID, agent, []store.SynthesisEvidence{item}) == nil {
			if !utf8.ValidString(item.Text) {
				return nil, store.ErrSynthesisEncoding
			}
			allowed = append(allowed, item)
		}
	}
	if len(allowed) == 0 {
		return nil, errors.New("synthesis: no saved evidence is authorized")
	}
	return allowed, nil
}

// Start validates a source and starts a distinct tool-free execution.
func (s *Service) Start(ctx context.Context, sessionID, sourceID, modelRef string) (string, <-chan domain.TimelineEvent, error) {
	if s.Store == nil || s.Providers == nil || s.Completer == nil {
		return "", nil, errors.New("synthesis: service unavailable")
	}
	packet, err := s.Store.BuildSynthesisPacket(ctx, sessionID, sourceID)
	if err != nil {
		return "", nil, err
	}
	allowed, err := s.authorizedEvidence(sessionID, packet.Agent, packet.Evidence)
	if err != nil {
		return "", nil, fmt.Errorf("synthesis: saved evidence cannot be reused under current policy: %w", err)
	}
	// Model-authored criteria may quote projections omitted before admission.
	// They lack source provenance, so they cannot be authorized for this retry.
	packet.Truncated = packet.Truncated || len(packet.Gaps) != 0
	packet.Gaps = nil
	if len(allowed) != len(packet.Evidence) {
		packet.Truncated = true
	}
	packet.Evidence = allowed
	if modelRef == "" {
		modelRef = packet.Attempt.Provider + "/" + packet.Attempt.Model
	}
	provider, model, ok := strings.Cut(modelRef, "/")
	if !ok || provider == "" || model == "" {
		return "", nil, errors.New("synthesis: invalid model")
	}
	p, _, err := s.Providers.ResolvedLookup(ctx, provider)
	if err != nil {
		return "", nil, fmt.Errorf("synthesis: provider unavailable: %w", err)
	}
	// A saved packet never follows a provider name to a different endpoint.
	// A local run may only switch models when the replacement is known local.
	if provider != packet.Attempt.Provider || packet.Attempt.ProviderFingerprint == "" || providers.Fingerprint(p) != packet.Attempt.ProviderFingerprint {
		return "", nil, errors.New("synthesis: original provider endpoint has changed")
	}
	if packet.Attempt.Local && (s.ResolvedLocal == nil || !s.ResolvedLocal(p, model)) {
		return "", nil, errors.New("synthesis: original local model no longer has known local metadata")
	}
	if model != packet.Attempt.Model && (!packet.Attempt.Local || s.ResolvedLocal == nil || !s.ResolvedLocal(p, model)) {
		return "", nil, errors.New("synthesis: model change cannot be authorized for saved evidence")
	}
	requireLocal := packet.Attempt.Local
	if s.LocalPolicy != nil {
		local, err := s.LocalPolicy(sessionID)
		if err != nil {
			return "", nil, err
		}
		if local && (s.ResolvedLocal == nil || !s.ResolvedLocal(p, model)) {
			return "", nil, errors.New("synthesis: local-only session requires a known local model")
		}
		requireLocal = requireLocal || local
	}
	originalOutsideHistory := packet.OriginalGoal
	for _, instruction := range packet.Instructions {
		if instruction.MatchesOriginalGoal {
			originalOutsideHistory = ""
			break
		}
	}
	input, err := json.Marshal(struct {
		OriginalGoal      string                       `json:"original_goal,omitempty"`
		OriginalGoalKnown bool                         `json:"original_goal_known"`
		Instructions      []store.SynthesisInstruction `json:"user_instructions"`
		Evidence          []store.SynthesisEvidence    `json:"evidence"`
		Gaps              []store.SynthesisGap         `json:"unresolved_requirements"`
		Truncated         bool                         `json:"truncated"`
	}{originalOutsideHistory, packet.OriginalGoalKnown, packet.Instructions, packet.Evidence, packet.Gaps, packet.Truncated})
	if err != nil {
		return "", nil, err
	}
	if s.InputBudget != nil {
		limit, err := s.InputBudget(provider, model)
		if err != nil {
			return "", nil, err
		}
		if limit > 0 && (len(input)+len(synthesisSystem)+2)/3+32 > limit {
			return "", nil, errors.New("synthesis: exact instructions or evidence exceed the model context; use a larger context or narrower task")
		}
	}
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return "", nil, errors.New("synthesis: service is shutting down")
	}
	if s.cancels == nil {
		s.cancels = make(map[string]context.CancelFunc)
	}
	if _, exists := s.cancels[sessionID]; exists {
		s.mu.Unlock()
		return "", nil, errors.New("synthesis: session busy")
	}
	execID, err := s.Store.CreateSynthesisExecution(sessionID, packet.Attempt.ExecutionID, packet.Attempt.ID)
	if err != nil {
		s.mu.Unlock()
		return "", nil, err
	}
	runCtx, cancel := context.WithCancel(context.Background()) // ctx-ok: detached from HTTP; session cancellation owns the lifetime
	s.cancels[sessionID] = cancel
	s.workers.Add(1)
	s.mu.Unlock()
	events := make(chan domain.TimelineEvent, 8)
	go s.run(runCtx, cancel, events, sessionID, execID, p, model, requireLocal, input, packet.Truncated, packet.Gaps, packet.Agent, packet.Evidence)
	return execID, events, nil
}

// Cancel stops an active synthesis attempt, if any.
func (s *Service) Cancel(sessionID string) bool {
	s.mu.Lock()
	cancel := s.cancels[sessionID]
	s.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

// Closing reports whether Shutdown has begun: the service refuses new
// recoveries and is draining its workers. It is the observable a lifecycle
// owner (the recovery piece) uses to prove Off ran, without starting a run.
func (s *Service) Closing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closing
}

// ActiveSessions lists the sessions with a recovery in flight.
func (s *Service) ActiveSessions() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.cancels))
	for id := range s.cancels {
		out = append(out, id)
	}
	return out
}

// Shutdown rejects new attempts, cancels active work and waits for cleanup.
func (s *Service) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closing = true
	for _, cancel := range s.cancels {
		cancel()
	}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.workers.Wait(); close(done) }() // ctx-ok: exits when cancelled workers finish
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
