package retrieval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"zbot/zh/domain"
)

const maxRetrievedBytes = 1 << 20

// ErrRetrievalDeadline and ErrRetrievalAttemptLimit distinguish bounded
// source failures from user cancellation and ordinary HTTP errors.
var (
	ErrRetrievalDeadline     = errors.New("retrieval deadline exceeded")
	ErrRetrievalAttemptLimit = errors.New("retrieval host attempt limit reached")
)

// Retrieval owns a goal-scoped host attempt budget shared by its workers.
type Retrieval struct {
	mu          sync.Mutex
	attempts    map[string]int
	maxAttempts int
	timeout     time.Duration
	client      *http.Client
	inflight    map[string]*retrievalCall
	index       *SourceIndex
	goalContext context.Context
}

// SetSourceIndex shares approved sources with other runs of the same session.
// It must be set before a retrieval is used concurrently.
func (r *Retrieval) SetSourceIndex(index *SourceIndex) { r.index = index }

// SetGoalContext binds shared reads to the enclosing goal, not one child.
func (r *Retrieval) SetGoalContext(ctx context.Context) { r.goalContext = ctx }

// sourceReusable reports whether the response's own directives permit the
// same client to reuse this representation within the short reuse window
// (domain.SourceReuseTTL). Directives that forbid storage or tie the body to
// this exchange disqualify it. An explicit max-age or Expires PERMITS reuse
// for that long, so only a lifetime shorter than the window disqualifies; a
// redirect does not change the final representation's reusability, and Vary
// concerns other clients' requests, not this one's.
func sourceReusable(resp *http.Response) bool {
	cacheControl := strings.ToLower(resp.Header.Get("Cache-Control"))
	for _, forbidden := range []string{"no-store", "no-cache"} {
		if strings.Contains(cacheControl, forbidden) {
			return false
		}
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("Pragma")), "no-cache") || resp.Header.Get("Set-Cookie") != "" {
		return false
	}
	if m := maxAgePattern.FindStringSubmatch(cacheControl); m != nil {
		if seconds, err := strconv.Atoi(m[1]); err == nil && time.Duration(seconds)*time.Second < domain.SourceReuseTTL {
			return false
		}
	}
	if expires := resp.Header.Get("Expires"); expires != "" {
		if t, err := http.ParseTime(expires); err == nil && time.Until(t) < domain.SourceReuseTTL {
			return false
		}
	}
	return true
}

var maxAgePattern = regexp.MustCompile(`\bmax-age="?(\d+)"?`)

// Approve records a successful, post-hook-approved response for later reuse.
func (r *Retrieval) Approve(rawArgs, content string, fetched time.Time) {
	var args struct {
		URL string `json:"url"`
	}
	if json.Unmarshal([]byte(rawArgs), &args) != nil {
		return
	}
	if len(args.URL) > 8192 {
		return
	}
	u, err := url.Parse(args.URL)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return
	}
	u.Fragment = ""
	r.index.approve(u.String(), content, fetched)
}

type retrievalCall struct {
	done    chan struct{}
	result  domain.Result
	cancel  context.CancelFunc
	waiters int
}

// NewRetrieval builds a bounded GET-only source reader. Callers own its
// lifetime; attempts are intentionally not shared across goal runs.
func NewRetrieval(timeout time.Duration, maxAttempts int) *Retrieval {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return &Retrieval{attempts: make(map[string]int), inflight: make(map[string]*retrievalCall), maxAttempts: maxAttempts, timeout: timeout,
		client: &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: dialer.DialContext,
			TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 10 * time.Second, MaxResponseHeaderBytes: 64 << 10},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Def describes the read-only source tool.
func (*Retrieval) Def() domain.Def {
	return domain.Def{Name: "karta_fetch_url", Description: "Read one public or locally reachable HTTP(S) source using a bounded GET. Returns source text, not verified facts.",
		ParamsJSON: `{"type":"object","properties":{"url":{"type":"string","maxLength":8192,"description":"HTTP or HTTPS source URL"}},"required":["url"]}`}
}

func (r *Retrieval) takeAttempt(host string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.attempts[host] >= r.maxAttempts {
		return false
	}
	r.attempts[host]++
	return true
}

// Exec fetches text with a total deadline, per-host attempt budget, bounded
// redirects and bounded response body. Only transient read failures retry.
func (r *Retrieval) Exec(ctx context.Context, rawArgs string) domain.Result {
	var args struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return domain.Result{Err: fmt.Errorf("retrieval: invalid arguments: %w", err)}
	}
	if len(args.URL) > 8192 {
		return domain.Result{Err: fmt.Errorf("retrieval: URL exceeds 8192 bytes")}
	}
	u, err := url.Parse(args.URL)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return domain.Result{Err: fmt.Errorf("retrieval: expected an HTTP(S) URL without credentials")}
	}
	if r.timeout <= 0 || r.maxAttempts <= 0 {
		return domain.Result{Err: fmt.Errorf("retrieval: budget is not configured")}
	}
	u.Fragment = ""
	if cached, fetched, ok := r.index.lookupWithTime(u.String()); ok {
		return domain.Result{Output: cached, SourceCached: true, SourceCacheable: true, SourceFetchedAt: fetched}
	}
	return r.sharedRead(ctx, u)
}

// sharedRead deduplicates only an in-flight read, never completed results.
// Every caller still passes independently through the engine's tool hooks.
func (r *Retrieval) sharedRead(ctx context.Context, u *url.URL) domain.Result {
	key := u.String()
	r.mu.Lock()
	call := r.inflight[key]
	if call == nil {
		base := r.goalContext
		if base == nil {
			base = context.Background() // ctx-ok: shared-read waiter-count cancellation bounds standalone readers
		}
		shared, cancel := context.WithCancel(base)
		call = &retrievalCall{done: make(chan struct{}), cancel: cancel}
		r.inflight[key] = call
		go func() {
			result := r.read(shared, u)
			r.mu.Lock()
			call.result = result
			if r.inflight[key] == call {
				delete(r.inflight, key)
			}
			close(call.done)
			r.mu.Unlock()
			cancel()
		}()
	}
	call.waiters++
	r.mu.Unlock()
	var result domain.Result
	select {
	case <-call.done:
		result = call.result
	case <-ctx.Done():
		result = domain.Result{Err: ctx.Err()}
	}
	r.mu.Lock()
	call.waiters--
	if call.waiters == 0 && r.inflight[key] == call {
		delete(r.inflight, key)
		call.cancel()
	}
	r.mu.Unlock()
	return result
}

func (r *Retrieval) read(parent context.Context, u *url.URL) domain.Result {
	ctx, cancel := context.WithTimeout(parent, r.timeout)
	defer cancel()
	for redirects := 0; redirects <= 5; {
		if !r.takeAttempt(strings.ToLower(u.Hostname())) {
			return domain.Result{Err: fmt.Errorf("%w for host %s", ErrRetrievalAttemptLimit, u.Hostname())}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return domain.Result{Err: fmt.Errorf("retrieval: request: %w", err)}
		}
		resp, err := r.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				if parent.Err() != nil {
					return domain.Result{Err: parent.Err()}
				}
				return domain.Result{Err: fmt.Errorf("%w: %w", ErrRetrievalDeadline, ctx.Err())}
			}
			if isTemporary(err) {
				continue
			}
			return domain.Result{Err: fmt.Errorf("retrieval: source unavailable: %w", err)}
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			location := resp.Header.Get("Location")
			_ = resp.Body.Close()
			next, err := u.Parse(location)
			if err != nil || location == "" || next == nil || (next.Scheme != "http" && next.Scheme != "https") || next.Hostname() == "" || next.User != nil {
				return domain.Result{Err: fmt.Errorf("retrieval: invalid redirect")}
			}
			u, redirects = next, redirects+1
			continue
		}
		if resp.StatusCode == 502 || resp.StatusCode == 503 || resp.StatusCode == 504 {
			_ = resp.Body.Close()
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_ = resp.Body.Close()
			return domain.Result{Err: fmt.Errorf("retrieval: source returned HTTP %d", resp.StatusCode)}
		}
		if resp.StatusCode == http.StatusPartialContent || resp.Header.Get("Content-Range") != "" {
			_ = resp.Body.Close()
			return domain.Result{Err: errors.New("retrieval: partial source response")}
		}
		contentType := strings.ToLower(resp.Header.Get("Content-Type"))
		if contentType != "" && !strings.HasPrefix(contentType, "text/") && !strings.Contains(contentType, "json") && !strings.Contains(contentType, "xml") {
			_ = resp.Body.Close()
			return domain.Result{Err: fmt.Errorf("retrieval: unsupported content type %q", contentType)}
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxRetrievedBytes+1))
		_ = resp.Body.Close()
		if readErr != nil {
			if ctx.Err() != nil && parent.Err() == nil {
				return domain.Result{Err: fmt.Errorf("%w: %w", ErrRetrievalDeadline, ctx.Err())}
			}
			return domain.Result{Err: fmt.Errorf("retrieval: read source: %w", readErr)}
		}
		if len(body) > maxRetrievedBytes {
			return domain.Result{Err: fmt.Errorf("retrieval: source exceeds %d bytes", maxRetrievedBytes)}
		}
		return domain.Result{Output: fmt.Sprintf("Source: %s\nContent-Type: %s\n\n%s", u.String(), contentType, body), SourceCacheable: sourceReusable(resp), SourceFetchedAt: time.Now()}
	}
	return domain.Result{Err: fmt.Errorf("retrieval: redirect limit reached")}
}

func isTemporary(err error) bool {
	var networkErr net.Error
	return errors.As(err, &networkErr) && networkErr.Timeout()
}
