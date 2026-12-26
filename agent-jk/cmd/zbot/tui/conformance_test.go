package tui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbletea"
	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
	"zbot/daemon/apiconformance"
)

// The opt-in conformance run (tui-observe D-T5): the model against the
// REAL daemon in the fixture's throwaway home — select → the control
// frame (count 0) → live; the composer on the fresh session → the
// streaming path's terminal exchange carrying the typed provider error
// (the fixture has no provider, so no live frame producer).

// realAPI adapts the generated client + sse to the TUI's seam (what the
// CLI's genAPI does; mirrored here because package main is unreachable).
type realAPI struct {
	addr  string
	typed *c.ClientWithResponses
	raw   *c.Client
}

func (r *realAPI) Address() string { return r.addr }
func (r *realAPI) ListSessions(ctx context.Context) (*c.SessionList, error) {
	res, err := r.typed.ListSessionsWithResponse(ctx, nil)
	if err != nil || res.JSON200 == nil {
		return nil, errors.New("list sessions failed")
	}
	return res.JSON200, nil
}
func (r *realAPI) CreateSession(ctx context.Context, title *string) (*c.Session, error) {
	res, err := r.typed.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: title})
	if err != nil || res.JSON201 == nil {
		return nil, errors.New("create session failed")
	}
	return res.JSON201, nil
}
func (r *realAPI) FirstModel(ctx context.Context) (string, error) {
	res, err := r.typed.ListModelsWithResponse(ctx)
	if err != nil || res.JSON200 == nil || len(res.JSON200.Models) == 0 {
		return "nope/model-1", nil // the fixture has no provider: a model name that will fail, typed
	}
	return res.JSON200.Models[0].Provider + "/" + res.JSON200.Models[0].Id, nil
}
func (r *realAPI) StreamChat(ctx context.Context, model, sessionID, text string) (<-chan sse.Frame, <-chan error, func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	sid := sessionID
	res, err := r.raw.StreamChatMessage(ctx, c.StreamChatMessageJSONRequestBody{Model: model, SessionId: &sid, Text: text})
	if err != nil {
		cancel()
		return nil, nil, nil, err
	}
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		cancel()
		return nil, nil, nil, errors.New("stream chat answered " + res.Status)
	}
	return stream(ctx, res, cancel)
}
func (r *realAPI) Stream(ctx context.Context, id string) (<-chan sse.Frame, <-chan error, func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	res, err := r.raw.StreamSessionEvents(ctx, id)
	if err != nil {
		cancel()
		return nil, nil, nil, err
	}
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		cancel()
		return nil, nil, nil, errors.New("events stream answered " + res.Status)
	}
	return stream(ctx, res, cancel)
}

func stream(ctx context.Context, res *http.Response, cancel context.CancelFunc) (<-chan sse.Frame, <-chan error, func(), error) {
	out := make(chan sse.Frame, 16)
	errs := make(chan error, 1)
	go func() {
		defer close(out)
		defer res.Body.Close()
		if err := sse.Stream(ctx, res.Body, out); err != nil && !errors.Is(err, context.Canceled) {
			errs <- err
		}
		close(errs)
	}()
	return out, errs, cancel, nil
}

func TestModelAgainstTheThrowawayDaemon(t *testing.T) {
	if os.Getenv("ZBOT_CONFORMANCE") != "1" { // the suite's opt-in (cmd/zbot's conformance tests use the same variable)
		t.Skip("set ZBOT_CONFORMANCE=1 to run against a real daemon (task test:cli)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d := apiconformance.StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(context.Background()) }) // never leave a throwaway daemon behind
	typed, err := c.NewClientWithResponses(d.Address())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.NewClient(d.Address())
	if err != nil {
		t.Fatal(err)
	}
	api := &realAPI{addr: d.Address(), typed: typed, raw: raw}
	m := New(api, Opts{})
	m.ctx = ctx
	// the fixture's daemon is fresh: create a session first
	created, err := api.CreateSession(ctx, nil)
	if err != nil || created == nil {
		t.Fatalf("create: %v", err)
	}
	list, err := api.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m.Update(rosterMsg{list: list})
	if len(m.rows) == 0 {
		t.Fatal("the fixture's roster is empty")
	}
	// open the first row's stream by hand (the Cmd's goroutine would Send; we pump)
	m.cursor = 0
	m.selectRow()
	frames, errs, stop, err := api.Stream(ctx, m.selected)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	var batch []sse.Frame
	timeout := time.After(3 * time.Second)
	for done := false; !done; {
		select {
		case f, ok := <-frames:
			if !ok {
				done = true
				break
			}
			batch = append(batch, f)
			if f.Event == "replay_done" {
				done = true
			}
		case err, ok := <-errs:
			if ok && err != nil {
				t.Fatalf("stream error: %v", err)
			}
		case <-timeout:
			t.Fatal("no replay_done within 3 s")
		}
	}
	m.Update(framesMsg{id: m.selected, frames: batch})
	if !m.live || !strings.Contains(m.View(), "live ──") {
		t.Fatalf("the control frame must mark the boundary (frames: %d)", len(batch))
	}
	var done struct {
		Count int `json:"count"`
	}
	for _, f := range batch {
		if f.Event == "replay_done" {
			_ = json.Unmarshal([]byte(f.Data), &done)
		}
	}
	if done.Count != 0 {
		t.Fatalf("a fresh fixture session replays nothing; count = %d", done.Count)
	}
	// the composer on a fresh session: the streaming send ends in a typed failure
	model, _ := api.FirstModel(ctx)
	m.model = model
	m.focus = focusComposer
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("hi")})
	if m.key(tea.KeyMsg{Type: tea.KeyEnter}) == nil { // the Cmd is never run (D-T5): the frames are pumped by hand
		t.Fatal("enter must send")
	}
	cf, cerrs, cstop, err := api.StreamChat(ctx, model, m.selected, "hi")
	if err != nil {
		t.Fatalf("stream chat: %v", err)
	}
	defer cstop()
	var sbatch []sse.Frame
	timeout = time.After(5 * time.Second)
loop:
	for {
		select {
		case f, ok := <-cf:
			if !ok {
				break loop
			}
			sbatch = append(sbatch, f)
		case err, ok := <-cerrs:
			if ok && err != nil {
				t.Fatalf("chat stream error: %v", err)
			}
		case <-timeout:
			t.Fatal("the chat stream did not end within 5 s")
		}
	}
	m.Update(sendFramesMsg{session: m.selected, frames: sbatch})
	m.Update(sendDoneMsg{session: m.selected})
	view := m.View()
	if !strings.Contains(view, "✗") {
		t.Fatalf("the typed provider failure must render inline:\n%s\nframes: %+v", view, sbatch)
	}
	_ = stop
}
