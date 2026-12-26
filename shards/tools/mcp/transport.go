package mcp

// A server's dial (41): stdio commands as before, and URL servers over
// the streamable HTTP transport — with a URL's query kept out of every
// error text and identity, since a credential may ride it, and with the
// network's waits bounded.

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"zbot/zh/domain"
)

// A URL server's network waits (41, review rounds 1–2), each with its
// owner — `urlClientMu` — since a test tunes them: the dial and the TLS
// handshake are bounded by the start's deadline; the wait for a response's
// first byte by a call's. Every request the SDK makes for a start or a
// call carries that operation's own context too; the bounds are for the
// detached requests the SDK makes on its own.
var (
	urlClientMu    sync.Mutex
	urlDialTimeout = DefaultDeadline
	urlHeadTimeout = callTimeout
	urlClientInst  *http.Client
)

// urlClient is the HTTP client URL servers are dialled with: the default
// transport, its waits bounded as above.
func urlClient() *http.Client {
	urlClientMu.Lock()
	defer urlClientMu.Unlock()
	if urlClientInst == nil {
		tr := &http.Transport{Proxy: http.ProxyFromEnvironment}
		if base, ok := http.DefaultTransport.(*http.Transport); ok {
			tr = base.Clone()
		}
		tr.DialContext = (&net.Dialer{Timeout: urlDialTimeout}).DialContext
		tr.TLSHandshakeTimeout = urlDialTimeout
		tr.ResponseHeaderTimeout = urlHeadTimeout
		urlClientInst = &http.Client{Transport: tr}
	}
	return urlClientInst
}

// transportFor is a server's dial (41): its command when it declares one
// (a dual-transport server's command is the one the operator named), else
// its URL over the streamable HTTP transport — the dial the settings
// probe makes. A URL server gets no standalone SSE stream and no
// SDK-internal retries: server-initiated notices are not relied on (the
// next call is the probe, as for stdio), the executor owns the backoff,
// and neither may outlive the start's deadline.
func transportFor(spec domain.MCPSpec) (mcp.Transport, error) {
	if spec.Command != "" {
		cmd := exec.Command(resolveBinary(spec.Command), spec.Args...)
		cmd.Env = append(cmd.Environ(), envPairs(spec.Env)...)
		return &mcp.CommandTransport{Command: cmd}, nil
	}
	if spec.URL != "" {
		return &mcp.StreamableClientTransport{Endpoint: spec.URL, HTTPClient: urlClient(), MaxRetries: -1, DisableStandaloneSSE: true}, nil
	}
	return nil, errors.New("no transport: the server declares neither a command nor a URL")
}

// endpointLabel is a URL without its query and userinfo — what a log or
// an identity may name (41).
func endpointLabel(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "<url>"
	}
	u.RawQuery, u.User, u.Fragment, u.ForceQuery = "", nil, "", false
	return u.String()
}

// scrubEndpoint keeps a URL's query out of an error's text: a credential
// may ride it (Tavily's key does), and an HTTP transport echoes its
// endpoint in connect and listing failures. Only a URL-dialled server's
// errors carry an endpoint.
func scrubEndpoint(spec domain.MCPSpec, err error) error {
	if err == nil || spec.URL == "" || spec.Command != "" {
		return err
	}
	text, original := redactorFor(spec.URL).Replace(err.Error()), err.Error()
	if text == original {
		return err
	}
	return errors.New(text)
}

// redactorFor is the single-pass scrub of one endpoint: every form an
// error may echo it in — as configured, or quoted — becomes its label;
// its query and userinfo go wherever they appear (a redirect may carry
// them to another host); a long query value, or a password, is redacted
// on its own. One pass, most specific first: nothing is
// re-matched inside a replacement, and a short value (`v=1`) never
// rewrites the text around it.
func redactorFor(raw string) *strings.Replacer {
	label := endpointLabel(raw)
	var pairs []string
	add := func(old, new string) {
		if old != "" {
			pairs = append(pairs, old, new)
		}
	}
	add(raw, label)
	if quoted := strconv.Quote(raw); quoted != `"`+raw+`"` {
		add(quoted, `"<url>"`)
	}
	if u, err := url.Parse(raw); err == nil {
		if u.RawQuery != "" {
			add("?"+u.RawQuery, "") // a query-less endpoint must not strip the question marks of other URLs in the text
		}
		if u.User != nil {
			add(u.User.String()+"@", "")
			if pw, ok := u.User.Password(); ok && len(pw) >= 4 {
				add(pw, "<redacted>")
			}
		}
		for _, pair := range strings.Split(u.RawQuery, "&") {
			_, value, _ := strings.Cut(pair, "=")
			if len(value) < 4 {
				continue
			}
			add(value, "<redacted>")
			if unescaped, err := url.QueryUnescape(value); err == nil && unescaped != value && len(unescaped) >= 4 {
				add(unescaped, "<redacted>")
			}
		}
	}
	return strings.NewReplacer(pairs...)
}
