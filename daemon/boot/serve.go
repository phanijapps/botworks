package boot

// The daemon's HTTP surface lifecycle: graceful stop on the context's
// end, and the exposed-bind rule the request guard reads.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"zbot/engine/einohand/lib/providers"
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

// CompleteJSON asks the provider for a JSON-mode reply (the distiller's
// A2): `response_format: json_object` on the OpenAI-compatible path every
// provider here speaks. JSON mode is a request, never a requirement — a
// provider that rejects the field is asked again without it.
func (l llmCaller) CompleteJSON(ctx context.Context, provider, model, system, user string) (string, error) {
	out, err := l.CompleteWith(ctx, provider, model, system, user, map[string]any{
		"response_format": map[string]any{"type": "json_object"},
	})
	var f *providers.Failure
	if errors.As(err, &f) && f.Reason == providers.ReasonRejected {
		return l.CompleteWith(ctx, provider, model, system, user, nil)
	}
	return out, err
}

// CompleteWith carries extra request-body parameters (provider knobs).
func (l llmCaller) CompleteWith(ctx context.Context, provider, model, system, user string, extra map[string]any) (string, error) {
	p, token, err := l.store.ResolvedLookup(ctx, provider)
	if err != nil {
		return "", fmt.Errorf("resolve provider %s: %w", provider, err)
	}
	messages := []providers.ChatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}
	resp, err := l.client.ChatCompletionWithBody(ctx, p, model, token, messages, nil, extra)
	if err != nil {
		return "", err
	}
	return resp.Message.Content, nil
}
