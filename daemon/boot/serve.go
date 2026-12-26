package boot

// The daemon's HTTP surface lifecycle: graceful stop on the context's
// end, and the exposed-bind rule the request guard reads.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"zbot/shard/engine/providers"

	"zbot/shard/engine/intent"
)

// gracefulStop drains in-flight requests within the grace (an open event
// stream can hold the process to it — the pre-existing SIGTERM behavior).
func gracefulStop(srv *http.Server, ctx context.Context) error {
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// llmCaller adapts the provider plane to the distiller's LLMCaller.
type llmCaller struct {
	store  *providers.Store
	client *providers.ChatClient
}

func (l llmCaller) Complete(ctx context.Context, provider, model, system, user string) (string, error) {
	return l.CompleteWith(ctx, provider, model, system, user, nil)
}

// CompleteWith carries extra request-body parameters (the intent
// analyzer's provider knobs, e.g. z.ai reasoning_effort=low).
func (l llmCaller) CompleteWith(ctx context.Context, provider, model, system, user string, extra map[string]any) (string, error) {
	s, _, err := l.CompleteUsage(ctx, provider, model, system, user, extra)
	return s, err
}

// CompleteUsage is the analyzer's accounting seam: the completion plus
// its REQUEST usage. A provider's 4xx rejection of the body is typed
// (intent.ErrRequestRejected) so the analyzer can retry once without
// max_tokens.
func (l llmCaller) CompleteUsage(ctx context.Context, provider, model, system, user string, extra map[string]any) (string, intent.Usage, error) {
	p, token, err := l.store.ResolvedLookup(ctx, provider)
	if err != nil {
		return "", intent.Usage{}, fmt.Errorf("resolve provider %s: %w", provider, err)
	}
	messages := []providers.ChatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}
	resp, err := l.client.ChatCompletionWithBody(ctx, p, model, token, messages, nil, extra)
	if err != nil {
		// Only a 400 (the body the provider refused) is the rejection the
		// analyzer retries without max_tokens; auth/rate-limit 4xx are
		// plain failures.
		var failure *providers.Failure
		if errors.As(err, &failure) && failure.Status == http.StatusBadRequest {
			return "", intent.Usage{}, fmt.Errorf("%w (%d): %w", intent.ErrRequestRejected, failure.Status, err)
		}
		return "", intent.Usage{}, err
	}
	return resp.Message.Content, intent.Usage{PromptTokens: resp.Usage.PromptTokens, CompletionTokens: resp.Usage.CompletionTokens}, nil
}
