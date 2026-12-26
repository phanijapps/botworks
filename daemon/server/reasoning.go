package server

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"zbot/engine/einohand/lib/providers"
)

func (s *Server) admitReasoning(w http.ResponseWriter, ctx context.Context, provider, model string, effort *string) (context.Context, bool) {
	if effort == nil {
		return ctx, true
	}
	if s.store == nil || s.catalog == nil {
		writeError(w, http.StatusBadRequest, "invalid_reasoning_effort", "Model capabilities are unavailable.")
		return ctx, false
	}
	p, err := s.store.Lookup(provider)
	if err == nil {
		if *effort == "default" {
			return providers.WithReasoningEffort(ctx, p, model, *effort), true
		}
		if m, found := s.catalog.Lookup(provider, model); found && slices.Contains(m.ReasoningEfforts(p), *effort) {
			return providers.WithReasoningEffort(ctx, p, model, *effort), true
		}
	}
	writeError(w, http.StatusBadRequest, "invalid_reasoning_effort", "Select a reasoning effort supported by the current model.")
	return ctx, false
}

func (s *Server) validateAgentEffort(model, effort string) error {
	if effort == "" {
		return nil
	}
	provider, id, ok := strings.Cut(model, "/")
	if ok && s.store != nil && s.catalog != nil {
		p, err := s.store.Lookup(provider)
		if err == nil {
			if m, found := s.catalog.Lookup(provider, id); found && slices.Contains(m.ReasoningEfforts(p), effort) {
				return nil
			}
		}
	}
	return fmt.Errorf("reasoning effort %q is unavailable for pinned model %q", effort, model)
}
