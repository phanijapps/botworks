// Package sse decodes the daemon's text/event-stream responses — the
// hand-written companion of the generated client (daemon/apiclient),
// which returns SSE operations as a raw *http.Response. Every writer in
// daemon/server emits `event: <kind>\ndata: <json>\n\n` with no `id:`
// lines; the events stream sends `: heartbeat` comment blocks every 20 s;
// the OpenAI-compatible stream sends data-only frames ending in
// `data: [DONE]`. The decoder handles the SSE line rules those imply and
// nothing more: a block ends at a blank line, `data:` lines join with
// newlines, comment lines (a leading colon) are dropped, CR is stripped,
// and a block cut off mid-frame at EOF is discarded (reported as
// ErrTruncated). It never emits a partial frame.
package sse

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
)

// Frame is one server-sent event.
type Frame struct {
	// Event is the `event:` field — empty for data-only frames.
	Event string
	// Data is the `data:` field, multi-line data joined with newlines.
	Data string
	// ID is the `id:` field (the daemon's writers do not send one).
	ID string
}

// ErrTruncated is returned when the stream ends inside a block: the
// partial block is discarded, as the SSE specification requires.
var ErrTruncated = errors.New("sse: stream ended inside a frame")

// Decoder reads frames from an io.Reader.
type Decoder struct {
	r *bufio.Reader
}

// New returns a Decoder over r. Lines of any length are read (a frame's
// data is one JSON line on the wire, and the browser's EventSource has no
// cap either).
func New(r io.Reader) *Decoder {
	return &Decoder{r: bufio.NewReaderSize(r, 64*1024)}
}

// readLine reads through the next newline however long the line is:
// ReadString reports ErrBufferFull past the buffer, so the pieces are joined.
func (d *Decoder) readLine() (string, error) {
	var sb strings.Builder
	for {
		piece, err := d.r.ReadString('\n')
		sb.WriteString(piece)
		if err == nil {
			return sb.String(), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return sb.String(), err
	}
}

// Next returns the next complete frame, or io.EOF when the stream ends
// cleanly. A block that holds no data and no event (a keep-alive comment)
// is skipped. A block cut off at EOF yields ErrTruncated.
func (d *Decoder) Next() (Frame, error) {
	for {
		var (
			frame Frame
			data  []string
		)
		for {
			line, err := d.readLine()
			if err != nil {
				if errors.Is(err, io.EOF) {
					if line != "" || len(data) > 0 || frame.Event != "" || frame.ID != "" {
						return Frame{}, ErrTruncated
					}
					return Frame{}, io.EOF
				}
				return Frame{}, err
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				// Block boundary: dispatch if anything was set.
				if len(data) > 0 || frame.Event != "" || frame.ID != "" {
					frame.Data = strings.Join(data, "\n")
					if frame.Data == "" && frame.Event == "" && frame.ID == "" {
						break
					}
					return frame, nil
				}
				break // an empty or comment-only block
			}
			if strings.HasPrefix(line, ":") {
				continue // comment / keep-alive
			}
			field, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ")
			switch field {
			case "event":
				frame.Event = value
			case "data":
				data = append(data, value)
			case "id":
				frame.ID = value
			default:
				// Unknown fields are ignored per the specification.
			}
		}
	}
}

// Stream decodes frames from r into out until the stream ends (io.EOF) or
// ctx is done; a stream cut off inside a frame ends it with ErrTruncated. The reader runs in its own goroutine —
// a Read in flight cannot be interrupted, so the CALLER closes the body
// when it cancels (that ends the Read, and the goroutine). It returns the
// terminal error; a ctx cancellation returns ctx.Err().
func Stream(ctx context.Context, r io.Reader, out chan<- Frame) error {
	type item struct {
		f   Frame
		err error
	}
	items := make(chan item)
	go func() {
		d := New(r)
		for {
			f, err := d.Next()
			select {
			case items <- item{f, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case it := <-items:
			if it.err != nil {
				if errors.Is(it.err, io.EOF) {
					return nil // the stream ended cleanly
				}
				return it.err // ErrTruncated included: the daemon died mid-frame
			}
			select {
			case out <- it.f:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}
