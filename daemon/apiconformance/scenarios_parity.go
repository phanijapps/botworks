package apiconformance

// The contract-parity scenarios: the four gaps that change closed at the
// source (events.unknown-session, session.warden-marker, sessions.cursor;
// the fourth, the sync send's 502, lives in scenarios.go with the other
// chat scenarios).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	c "zbot/daemon/apiclient"
)

// scenarioEventsUnknownSession: a typed 404 BEFORE any stream header —
// never an open, empty stream (contract-parity closed events.unknown-session).
func scenarioEventsUnknownSession(ctx context.Context, d *Driver) error {
	_, _, _, err := d.Stream(ctx, "no-such-session")
	if err == nil {
		return errors.New("an unknown session opened a stream")
	}
	if !strings.Contains(err.Error(), "404") {
		return fmt.Errorf("an unknown session: %w (want the 404 before the stream)", err)
	}
	return nil
}

// scenarioSessionWardenMarker: is_warden is a FIELD on every representation
// — list, detail, state — true for the ward's warden, false for a shell
// (contract-parity closed session.warden-marker).
func scenarioSessionWardenMarker(ctx context.Context, d *Driver) error {
	// A ward is a directory in the vault (the daemon reads it per request);
	// the fixture's vault starts empty, so the scenario creates one.
	if err := os.MkdirAll(filepath.Join(d.daemon.VaultRoot(), "conformance-ward"), 0o755); err != nil {
		return fmt.Errorf("create the ward directory: %w", err)
	}
	// The operation carries a required (empty) JSON body: the typed method
	// sends none, so the editor sets the content type the handler requires.
	ward, err := d.Client.EnsureWardenWithResponse(ctx, "conformance-ward", func(_ context.Context, req *http.Request) error {
		req.Header.Set("Content-Type", "application/json")
		return nil
	})
	if err != nil {
		return fmt.Errorf("ensure warden: %w", err)
	}
	if ward.JSON201 == nil || !ward.JSON201.IsWarden {
		return fmt.Errorf("the ensured warden does not carry is_warden=true: status %s %+v", status(ward.HTTPResponse), ward.JSON201)
	}
	title := "a plain shell"
	shell, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil || shell.JSON201 == nil {
		return fmt.Errorf("create shell: %w (status %s)", err, status(shell.HTTPResponse))
	}
	if shell.JSON201.IsWarden {
		return errors.New("a plain shell carries is_warden=true")
	}
	list, err := d.Client.ListSessionsWithResponse(ctx, &c.ListSessionsParams{Limit: intp(200)})
	if err != nil || list.JSON200 == nil {
		return fmt.Errorf("list: %w (status %s)", err, status(list.HTTPResponse))
	}
	markers := map[string]bool{}
	for _, s := range list.JSON200.Sessions {
		markers[s.Id] = s.IsWarden
		if s.Id == shell.JSON201.Id && (s.Run != nil || s.Status != "created") {
			return fmt.Errorf("the empty session is not idle: %+v", s)
		}
	}
	if !markers[ward.JSON201.Id] || markers[shell.JSON201.Id] {
		return fmt.Errorf("the list's markers: warden %v, shell %v", markers[ward.JSON201.Id], markers[shell.JSON201.Id])
	}
	detail, err := d.Client.GetSessionWithResponse(ctx, ward.JSON201.Id)
	if err != nil || detail.JSON200 == nil || !detail.JSON200.IsWarden {
		return fmt.Errorf("detail: %w (status %s)", err, status(detail.HTTPResponse))
	}
	state, err := d.Client.GetSessionStateWithResponse(ctx, shell.JSON201.Id)
	if err != nil || state.JSON200 == nil || state.JSON200.Session.IsWarden {
		return fmt.Errorf("state (shell): %w (status %s)", err, status(state.HTTPResponse))
	}
	if state.JSON200.CancellableRunId != nil || state.JSON200.Executions != nil {
		return errors.New("the empty session already has work")
	}
	oldRun := "finished-attempt"
	stale, err := d.Client.CancelSessionWithResponse(ctx, shell.JSON201.Id, &c.CancelSessionParams{RunId: &oldRun}, jsonContentType)
	if err != nil || stale.JSON409 == nil {
		return fmt.Errorf("guarded cancel of idle shell: %w (status %s)", err, status(stale.HTTPResponse))
	}
	wstate, err := d.Client.GetSessionStateWithResponse(ctx, ward.JSON201.Id)
	if err != nil || wstate.JSON200 == nil || !wstate.JSON200.Session.IsWarden {
		return fmt.Errorf("state (warden): %w (status %s)", err, status(wstate.HTTPResponse))
	}
	// CancelSession builds its view by hand — the keyed-literal site D-G4
	// singled out; the real daemon has an engine, so cancel the warden.
	cancel, err := d.Client.CancelSessionWithResponse(ctx, ward.JSON201.Id, nil, jsonContentType)
	if err != nil || cancel.JSON200 == nil || !cancel.JSON200.IsWarden {
		return fmt.Errorf("cancel (warden): %w (status %s, view %+v)", err, status(cancel.HTTPResponse), cancel.JSON200)
	}
	return nil
}

// scenarioSessionsCursor: the cursor is the server's next_cursor, passed
// through; a cursor it cannot read as a bounded offset is a typed 400
// (contract-parity closed sessions.cursor).
func scenarioSessionsCursor(ctx context.Context, d *Driver) error {
	for i := 0; i < 120; i++ {
		title := fmt.Sprintf("cursor %03d", i)
		if r, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title}); err != nil || r.JSON201 == nil {
			return fmt.Errorf("create %d: %w (status %s)", i, err, status(r.HTTPResponse))
		}
	}
	seen := map[string]bool{}
	pages := 0
	var cursor *string
	for pages = 0; pages < 10; pages++ {
		r, err := d.Client.ListSessionsWithResponse(ctx, &c.ListSessionsParams{Limit: intp(50), Cursor: cursor})
		if err != nil || r.JSON200 == nil {
			return fmt.Errorf("page %d: %w (status %s)", pages, err, status(r.HTTPResponse))
		}
		for _, s := range r.JSON200.Sessions {
			if seen[s.Id] {
				return fmt.Errorf("page %d repeats session %s — the cursor did not advance", pages, s.Id)
			}
			seen[s.Id] = true
		}
		if !r.JSON200.Truncated {
			break
		}
		if r.JSON200.NextCursor == nil {
			return errors.New("a truncated page carried no next_cursor")
		}
		cursor = r.JSON200.NextCursor
	}
	if pages >= 10 || len(seen) < 120 {
		return fmt.Errorf("paged %d times over %d sessions (want every one of ≥120)", pages+1, len(seen))
	}
	for _, bad := range []string{"9223372036854775807", "-1", "abc"} {
		r, err := d.Client.ListSessionsWithResponse(ctx, &c.ListSessionsParams{Cursor: &bad})
		if err != nil {
			return fmt.Errorf("cursor %q: %w", bad, err)
		}
		if r.JSON400 == nil || r.JSON400.Code != "invalid_request" {
			return fmt.Errorf("cursor %q: status %s, typed 400 = %+v (want invalid_request)", bad, status(r.HTTPResponse), r.JSON400)
		}
	}
	return nil
}

func intp(i int) *int { return &i }

// jsonContentType is the RequestEditorFn for bodyless mutations: the
// daemon's guard requires a JSON content type on every non-GET.
func jsonContentType(_ context.Context, req *http.Request) error {
	req.Header.Set("Content-Type", "application/json")
	return nil
}
