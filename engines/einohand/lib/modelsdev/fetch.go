package modelsdev

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// The one explicit request this package makes. Nothing else in the
// daemon fetches a snapshot: not at startup, not on a timer, not within
// a run — the daemon's boot test counts.
const (
	// DefaultSource is the public catalog.
	DefaultSource = "https://models.dev/api.json"

	// FetchTimeout bounds the whole request.
	FetchTimeout = 60 * time.Second
)

// MaxDocumentBytes caps the fetched body: the pin's document is
// 6.8 MB; anything far above is not a catalog. A variable only so a
// test can lower it; production never writes it.
var MaxDocumentBytes = 32 << 20

// Typed failures of a refresh. The daemon maps them to the contract's
// `catalog_unreachable` and `catalog_invalid`.
var (
	ErrUnreachable = errors.New("modelsdev: catalog unreachable")
	ErrRefused     = errors.New("modelsdev: catalog refused")
)

// Status classifies a refresh's outcome.
type Status string

const (
	// StatusFetched — a document was fetched and is ready to activate.
	StatusFetched Status = "fetched"
	// StatusNotModified — the server still serves the one we have.
	StatusNotModified Status = "not_modified"
)

// Fetched is what a refresh produced.
type Fetched struct {
	Status    Status
	Index     *Index // set for StatusFetched
	Gz        []byte // the bundle bytes (the canonical document, gzipped)
	ETag      string
	CheckedAt time.Time
}

// NewClient is the catalog's own HTTP client: never the provider's (no
// credential can reach it), following no redirect (a 3xx would be a
// second request to a host nobody configured).
func NewClient() *http.Client {
	return &http.Client{Timeout: FetchTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

// ValidateURL accepts https anywhere and http on loopback only: the
// fetched document steers compaction, so plain http is an integrity hole
// except on the operator's own machine.
func ValidateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%w: %s is not an absolute URL", ErrRefused, DescribeURL(raw))
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(u.Hostname()) {
			return nil
		}
	}
	return fmt.Errorf("%w: %s is not https (http is allowed on loopback only)", ErrRefused, DescribeURL(raw))
}

// Fetch performs the one explicit request: a GET of url with no user
// data, an If-None-Match validator when one is stored. A 304 is
// StatusNotModified. A 200 is decoded, validated and turned into a
// bundle-ready index. Everything else is typed: ErrUnreachable (the
// document could not be got), ErrRefused (what came back must not be
// trusted — not JSON, not a catalog, too large, a redirect, not https).
// The body never reaches an error string or a log line.
func Fetch(ctx context.Context, client *http.Client, rawURL, ifNoneMatch string, now time.Time) (Fetched, error) {
	if err := ValidateURL(rawURL); err != nil {
		return Fetched{}, err
	}
	if client == nil {
		client = NewClient()
	} else {
		// Whatever client is injected, a redirect is never followed: a 3xx
		// would be a second request to a host nobody configured. The
		// redirect is refused here, not trusted to the injector.
		c := *client
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &c
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Fetched{}, fmt.Errorf("%w: %w", ErrRefused, err)
	}
	req.Header.Set("Accept", "application/json")
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	resp, err := client.Do(req)
	if err != nil {
		return Fetched{}, fmt.Errorf("%w: %w", ErrUnreachable, redactURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotModified:
		return Fetched{Status: StatusNotModified, CheckedAt: now.UTC()}, nil
	case resp.StatusCode != http.StatusOK:
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return Fetched{}, fmt.Errorf("%w: the catalog answered with a redirect (%d), which is not followed", ErrRefused, resp.StatusCode)
		}
		return Fetched{}, fmt.Errorf("%w: the catalog answered %d", ErrUnreachable, resp.StatusCode) // the status code, never the server's reason phrase
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(MaxDocumentBytes)+1))
	if err != nil {
		return Fetched{}, fmt.Errorf("%w: %w", ErrUnreachable, redactURL(err))
	}
	if len(body) > MaxDocumentBytes {
		return Fetched{}, fmt.Errorf("%w: the document exceeds %d bytes", ErrRefused, MaxDocumentBytes)
	}
	gz, meta, err := Generate(body, Meta{Source: DescribeURL(rawURL), FetchedAt: formatTime(now), LastCheckedAt: formatTime(now), ETag: resp.Header.Get("ETag"), Generator: GeneratorID})
	if err != nil {
		return Fetched{}, fmt.Errorf("%w: %w", ErrRefused, err)
	}
	ix, err := ReadBundle(gz, meta)
	if err != nil {
		return Fetched{}, fmt.Errorf("%w: %w", ErrRefused, err)
	}
	return Fetched{Status: StatusFetched, Index: ix, Gz: gz, ETag: meta.ETag, CheckedAt: now.UTC()}, nil
}

// formatTime is the one timestamp form the provenance uses.
func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// ParseTime reads it; ok is false for an absent or malformed value.
func ParseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}

// redactURL keeps a URL's scheme, host and path out of the query: the
// operator may have put a token there. Errors are wrapped, never
// logged with the body.
func redactURL(err error) error {
	var uerr *url.Error
	if errors.As(err, &uerr) && uerr.URL != "" {
		if u, perr := url.Parse(uerr.URL); perr == nil {
			uerr.URL = u.Scheme + "://" + u.Host + u.Path
		}
	}
	return err
}

// DescribeURL is what a log line may say about a catalog URL: scheme,
// host and path — never the query, where an operator may put a token.
func DescribeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(unparseable catalog URL)"
	}
	return u.Scheme + "://" + u.Host + u.Path
}
