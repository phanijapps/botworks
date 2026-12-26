package eino

import (
	"sync"

	"zbot/shard/engine/providers"
)

// modelSelection records the actual model when a child uses a safe fallback.
// The pointer is shared by the child's copied run inputs and telemetry.
type modelSelection struct {
	mu                              sync.RWMutex
	provider, model, source, reason string
	resolved                        providers.Provider
	token, fallbackOrigin           string
}

// selectedBinding takes an atomic copy; credentials are never persisted or
// exposed in telemetry. Descendant calls re-resolve them under a lease.
func (in runInput) selectedBinding() (providers.Provider, string, string, string, string) {
	if in.selection == nil {
		return in.prov, in.modelID, in.token, "", ""
	}
	in.selection.mu.RLock()
	defer in.selection.mu.RUnlock()
	if in.selection.resolved.Name == "" {
		return in.prov, in.modelID, in.token, "", ""
	}
	return in.selection.resolved, in.selection.model, in.selection.token, in.selection.source, in.selection.fallbackOrigin
}

func (s *modelSelection) bind(p providers.Provider, model, token, source, reason, origin string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.provider, s.model, s.source, s.reason = p.Name, model, source, reason
	s.resolved, s.token, s.fallbackOrigin = p, token, origin
}

func (in runInput) selectedModel() (string, string, string, string) {
	if in.selection == nil {
		return in.providerName, in.modelID, in.modelSource, in.modelReason
	}
	in.selection.mu.RLock()
	defer in.selection.mu.RUnlock()
	return in.selection.provider, in.selection.model, in.selection.source, in.selection.reason
}

func (s *modelSelection) set(provider, model, source, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.provider, s.model, s.source, s.reason = provider, model, source, reason
}
