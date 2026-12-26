package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

// API is what the commands need from the daemon — the generated client's
// typed operations, plus the one thing the generator leaves raw: streams.
// The commands depend on this seam so a fake can drive them in tests.
type API interface {
	Address() string
	Health(ctx context.Context) (*c.Health, error)
	ListAgents(ctx context.Context) (*c.AgentList, error)
	GetAgent(ctx context.Context, name string) (*c.AgentDetail, error)
	CreateAgent(ctx context.Context, body c.AgentCreate) (*c.AgentDetail, error)
	UpdateAgent(ctx context.Context, name string, body c.AgentUpdate) (*c.AgentDetail, error)
	DeleteAgent(ctx context.Context, name string) error
	ListWards(ctx context.Context) (*c.WardList, error)
	ListSessions(ctx context.Context) (*c.SessionList, error)
	GetSessionState(ctx context.Context, id string) (*c.SessionState, error)
	// SyncChatMessages returns one transcript page from afterSeq on.
	SyncChatMessages(ctx context.Context, id string, afterSeq int) (*c.ChatSync, error)
	// SyncChatTail returns the transcript's LAST page (before_seq=0); its
	// NextCursor pages further back when Truncated.
	SyncChatTail(ctx context.Context, id string, limit int) (*c.ChatSync, error)
	GetUiPreferences(ctx context.Context) (*c.UiPreferences, error)
	// Shutdown asks the daemon to stop (POST /api/admin/shutdown): 202 is
	// nil; 401 (a token set, none or a wrong one sent) and 403
	// (token_required on an exposed bind) are typed APIErrors.
	Shutdown(ctx context.Context, token string) error
	// Stream opens the session's events stream: frames until the stream
	// ends or cancel is called (cancel also closes the body); errs carries
	// at most one terminal error (never a cancellation).
	Stream(ctx context.Context, id string) (<-chan sse.Frame, <-chan error, func(), error)
	CreateSession(ctx context.Context, title *string) (*c.Session, error)
	// FirstModel answers the catalog's first `provider/model` — the TUI's
	// default (the web picker's last-used model is not in the contract).
	FirstModel(ctx context.Context) (string, error)
	// StreamChat sends through the STREAMING endpoint and decodes its
	// frames (chat deltas, the terminal exchange) — the caller closes via cancel.
	StreamChat(ctx context.Context, model, sessionID, text string) (<-chan sse.Frame, <-chan error, func(), error)
}

// APIError is a contract Error (typed) or a non-2xx the contract does not
// type: the command prints code: message and exits 1.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("daemon answered %d", e.Status)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// transportError wraps a failure to reach the daemon.
type transportError struct {
	addr string
	err  error
}

func (t *transportError) Error() string {
	return fmt.Sprintf("daemon unreachable at %s: %v", t.addr, t.err)
}
func (t *transportError) Unwrap() error { return t.err }

func (g *genAPI) Shutdown(ctx context.Context, token string) error {
	editor := func(_ context.Context, req *http.Request) error {
		req.Header.Set("Content-Type", "application/json") // the mutation guard
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return nil
	}
	r, err := g.typed.ShutdownDaemonWithResponse(ctx, c.ShutdownDaemonJSONRequestBody{}, editor)
	if err != nil {
		return g.wrap(ctx, err)
	}
	if r.JSON202 != nil {
		return nil
	}
	return apiErr(status(r.HTTPResponse), r.Body)
}

// genAPI is the API over the generated client.
type genAPI struct {
	addr  string
	typed *c.ClientWithResponses
	raw   *c.Client
}

func newGenAPI(addr string) (API, error) {
	typed, err := c.NewClientWithResponses(addr)
	if err != nil {
		return nil, err
	}
	raw, err := c.NewClient(addr)
	if err != nil {
		return nil, err
	}
	return &genAPI{addr: addr, typed: typed, raw: raw}, nil
}

func (g *genAPI) Address() string { return g.addr }

func (g *genAPI) wrap(ctx context.Context, err error) error {
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &transportError{addr: g.addr, err: err}
	}
	return nil
}

func apiErr(status int, body []byte) *APIError {
	// The contract's Error shape is {code, message}; anything else is
	// reported by status with the body's first line.
	var e struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &e)
	if e.Code == "" && len(body) > 0 {
		line := strings.SplitN(strings.TrimSpace(string(body)), "\n", 2)[0]
		if len(line) > 200 {
			line = line[:200] + "…"
		}
		if e.Message == "" {
			e.Message = line
		}
	}
	return &APIError{Status: status, Code: e.Code, Message: e.Message}
}

func (g *genAPI) Health(ctx context.Context) (*c.Health, error) {
	r, err := g.typed.GetHealthWithResponse(ctx)
	if err := g.wrap(ctx, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON200, nil
}

func (g *genAPI) ListAgents(ctx context.Context) (*c.AgentList, error) {
	r, err := g.typed.ListAgentsWithResponse(ctx)
	if err := g.wrap(ctx, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON200, nil
}

func (g *genAPI) GetAgent(ctx context.Context, name string) (*c.AgentDetail, error) {
	r, err := g.typed.GetAgentWithResponse(ctx, name)
	if err := g.wrap(ctx, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON200, nil
}

func (g *genAPI) CreateAgent(ctx context.Context, body c.AgentCreate) (*c.AgentDetail, error) {
	r, err := g.typed.CreateAgentWithResponse(ctx, body)
	if err := g.wrap(ctx, err); err != nil {
		return nil, err
	}
	if r.JSON201 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON201, nil
}

func (g *genAPI) UpdateAgent(ctx context.Context, name string, body c.AgentUpdate) (*c.AgentDetail, error) {
	r, err := g.typed.UpdateAgentWithResponse(ctx, name, body)
	if err := g.wrap(ctx, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON200, nil
}

func (g *genAPI) DeleteAgent(ctx context.Context, name string) error {
	r, err := g.typed.DeleteAgentWithResponse(ctx, name)
	if err := g.wrap(ctx, err); err != nil {
		return err
	}
	if status(r.HTTPResponse) != http.StatusNoContent {
		return apiErr(status(r.HTTPResponse), r.Body)
	}
	return nil
}

func (g *genAPI) ListWards(ctx context.Context) (*c.WardList, error) {
	r, err := g.typed.ListWardsWithResponse(ctx)
	if err := g.wrap(ctx, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON200, nil
}

func (g *genAPI) ListSessions(ctx context.Context) (*c.SessionList, error) {
	r, err := g.typed.ListSessionsWithResponse(ctx, nil)
	if err := g.wrap(ctx, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON200, nil
}

func (g *genAPI) GetSessionState(ctx context.Context, id string) (*c.SessionState, error) {
	r, err := g.typed.GetSessionStateWithResponse(ctx, id)
	if err := g.wrap(ctx, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON200, nil
}

func (g *genAPI) SyncChatMessages(ctx context.Context, id string, afterSeq int) (*c.ChatSync, error) {
	r, err := g.typed.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &id, AfterSeq: &afterSeq})
	if err := g.wrap(ctx, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON200, nil
}

func (g *genAPI) SyncChatTail(ctx context.Context, id string, limit int) (*c.ChatSync, error) {
	before := 0
	r, err := g.typed.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &id, BeforeSeq: &before, Limit: &limit})
	if err != nil {
		return nil, g.wrap(ctx, err)
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON200, nil
}

func (g *genAPI) CreateSession(ctx context.Context, title *string) (*c.Session, error) {
	r, err := g.typed.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: title})
	if err != nil {
		return nil, g.wrap(ctx, err)
	}
	if r.JSON201 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON201, nil
}

func (g *genAPI) FirstModel(ctx context.Context) (string, error) {
	r, err := g.typed.ListModelsWithResponse(ctx)
	if err != nil {
		return "", g.wrap(ctx, err)
	}
	if r.JSON200 == nil {
		return "", apiErr(status(r.HTTPResponse), r.Body)
	}
	if len(r.JSON200.Models) > 0 {
		m := r.JSON200.Models[0]
		return m.Provider + "/" + m.Id, nil
	}
	return "", &APIError{Status: 0, Code: "no_model", Message: "the catalog has no model"}
}

func (g *genAPI) StreamChat(ctx context.Context, model, sessionID, text string) (<-chan sse.Frame, <-chan error, func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	sid := sessionID
	res, err := g.raw.StreamChatMessage(ctx, c.StreamChatMessageJSONRequestBody{Model: model, SessionId: &sid, Text: text})
	if err != nil {
		terr := &transportError{addr: g.addr, err: err}
		cancel()
		return nil, nil, nil, terr
	}
	if res.StatusCode != http.StatusOK {
		body, rerr := io.ReadAll(io.LimitReader(res.Body, 4096))
		if rerr != nil {
			body = []byte("(unreadable body)")
		}
		_ = res.Body.Close()
		cancel()
		return nil, nil, nil, apiErr(res.StatusCode, body)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		_ = res.Body.Close()
		cancel()
		return nil, nil, nil, fmt.Errorf("the chat stream is %q, not text/event-stream", ct)
	}
	out := make(chan sse.Frame, 16)
	errs := make(chan error, 1)
	go func() {
		defer close(out)
		defer res.Body.Close()
		if err := sse.Stream(ctx, res.Body, out); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			errs <- err
		}
		close(errs)
	}()
	return out, errs, cancel, nil
}

func (g *genAPI) GetUiPreferences(ctx context.Context) (*c.UiPreferences, error) {
	r, err := g.typed.GetUiPreferencesWithResponse(ctx)
	if err := g.wrap(ctx, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return r.JSON200, nil
}

// Stream uses the RAW generated method — the …WithResponse variant would
// read the whole body before returning — checks the status and content
// type before decoding, and decodes with the sse package. cancel closes
// the body (a Read in flight cannot be interrupted otherwise).
func (g *genAPI) Stream(ctx context.Context, id string) (<-chan sse.Frame, <-chan error, func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	res, err := g.raw.StreamSessionEvents(ctx, id)
	if err != nil {
		// Wrap BEFORE cancelling: a cancelled ctx would mask the real failure.
		terr := &transportError{addr: g.addr, err: err}
		cancel()
		return nil, nil, nil, terr
	}
	if res.StatusCode != http.StatusOK {
		body, rerr := io.ReadAll(io.LimitReader(res.Body, 4096))
		if rerr != nil {
			body = []byte("(unreadable body)")
		}
		_ = res.Body.Close()
		cancel()
		return nil, nil, nil, apiErr(res.StatusCode, body)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		_ = res.Body.Close()
		cancel()
		return nil, nil, nil, fmt.Errorf("the events stream is %q, not text/event-stream", ct)
	}
	out := make(chan sse.Frame, 16)
	errs := make(chan error, 1)
	go func() {
		defer close(out)
		defer res.Body.Close()
		if err := sse.Stream(ctx, res.Body, out); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			errs <- err
		}
		close(errs)
	}()
	return out, errs, cancel, nil
}

func status(r *http.Response) int {
	if r == nil {
		return 0
	}
	return r.StatusCode
}
