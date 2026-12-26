package einohand

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"

	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

// The generic model adapter flattens missing counters to zero. For observed
// calls only, inspect the same response as it is read. The diagnostic state
// retains only numbers. Oversized replies fall back to unambiguous counts.
type usageKey struct{}
type wireUsage struct {
	mu     sync.Mutex
	counts domain.Usage
	known  bool
}

func (u *wireUsage) set(counts domain.Usage) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.counts, u.known = counts, true
}

func (u *wireUsage) get(fallback domain.Usage) domain.Usage {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.known {
		return u.counts
	}
	return fallback
}

type usageTransport struct{ http.RoundTripper }

func (t usageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	if usage, ok := req.Context().Value(usageKey{}).(*wireUsage); ok && resp.Body != nil {
		resp.Body = &usageBody{ReadCloser: resp.Body, usage: usage}
	}
	return resp, nil
}

type usageBody struct {
	io.ReadCloser
	mu     sync.Mutex
	usage  *wireUsage
	buffer []byte
	done   bool
}

func (b *usageBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done {
		return n, err
	}
	if len(b.buffer)+n > 1<<20 {
		b.buffer = nil
		b.done = true
		return n, err
	}
	b.buffer = append(b.buffer, p[:n]...)
	if err != nil {
		b.decode()
	}
	return n, err
}

func (b *usageBody) Close() error {
	err := b.ReadCloser.Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.done {
		b.decode()
	}
	return err
}

func (b *usageBody) decode() {
	b.done = true
	var response struct {
		Usage providers.ChatUsage `json:"usage"`
	}
	if json.Unmarshal(b.buffer, &response) == nil {
		b.usage.set(response.Usage.ObservedUsage())
	}
	b.buffer = nil
}

func observeHTTP(ctx context.Context, client *http.Client) *http.Client {
	if domain.TurnFrom(ctx) == nil {
		return client
	}
	if client == nil {
		client = http.DefaultClient
	}
	copy := *client
	transport := copy.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	copy.Transport = usageTransport{transport}
	return &copy
}
