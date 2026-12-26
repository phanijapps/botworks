package apiconformance

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

// Driver is what a client needs to run the scenarios: the generated
// client (typed operations + raw responses) and a stream decoder over the
// raw stream method. cmd/zbot uses exactly these two packages, so a
// scenario that passes here passes through its transport.
type Driver struct {
	// Client is the typed client: every non-stream operation.
	Client *c.ClientWithResponses
	// Raw is the untyped client: SSE operations come back as a raw
	// *http.Response. Never use the …WithResponse variant on a stream —
	// the generated parser does io.ReadAll and blocks until the stream
	// ends (gen.go: ParseStreamSessionEventsResponse).
	Raw *c.Client
	// Addr is the daemon's base URL.
	Addr string

	daemon *Daemon
}

// NewDriver builds the Driver for a running daemon.
func NewDriver(d *Daemon) (*Driver, error) {
	typed, err := c.NewClientWithResponses(d.Address())
	if err != nil {
		return nil, err
	}
	raw, err := c.NewClient(d.Address())
	if err != nil {
		return nil, err
	}
	return &Driver{Client: typed, Raw: raw, Addr: d.Address(), daemon: d}, nil
}

// Stream opens the session events stream, checks the status and content
// type BEFORE decoding (SSE endpoints answer a JSON 4xx before opening),
// decodes frames with the sse package and returns them on a channel.
// cancel ends the stream and closes the body — a Read in flight cannot
// be interrupted any other way. The fixture tracks cancel so Stop can end
// the stream before SIGTERM.
func (d *Driver) Stream(ctx context.Context, sessionID string) (<-chan sse.Frame, <-chan error, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(ctx)
	res, err := d.Raw.StreamSessionEvents(ctx, sessionID)
	if err != nil {
		cancel()
		return nil, nil, nil, fmt.Errorf("open the events stream: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		defer cancel()
		return nil, nil, nil, fmt.Errorf("the events stream answered %s before opening", res.Status)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		defer res.Body.Close()
		defer cancel()
		return nil, nil, nil, fmt.Errorf("the events stream is %q, not text/event-stream", ct)
	}
	d.daemon.track(cancel)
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
