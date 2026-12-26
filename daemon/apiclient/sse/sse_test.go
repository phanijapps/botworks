package sse

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func decodeAll(t *testing.T, in string) ([]Frame, error) {
	t.Helper()
	d := New(strings.NewReader(in))
	var out []Frame
	for {
		f, err := d.Next()
		if err != nil {
			return out, err
		}
		out = append(out, f)
	}
}

func TestSessionEventsShape(t *testing.T) {
	// daemon/server/engine_handlers.go and chat_handlers.go: named events,
	// JSON data, a heartbeat comment block between them.
	in := "event: session_started\ndata: {\"id\":\"e1\",\"kind\":\"session_started\"}\n\n" +
		": heartbeat\n\n" +
		"event: chat_delta\ndata: {\"id\":\"e2\",\"kind\":\"chat_delta\"}\n\n"
	frames, err := decodeAll(t, in)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v", err)
	}
	if len(frames) != 2 {
		t.Fatalf("frames = %d, want 2 (the heartbeat block emits nothing)", len(frames))
	}
	if frames[0].Event != "session_started" || frames[0].Data != `{"id":"e1","kind":"session_started"}` || frames[0].ID != "" {
		t.Fatalf("frame 0 = %+v", frames[0])
	}
	if frames[1].Event != "chat_delta" {
		t.Fatalf("frame 1 = %+v", frames[1])
	}
}

func TestDataOnlyAndDone(t *testing.T) {
	// The OpenAI-compatible stream: data-only frames, the terminal [DONE].
	in := "data: {\"choices\":[]}\n\ndata: [DONE]\n\n"
	frames, err := decodeAll(t, in)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v", err)
	}
	if len(frames) != 2 {
		t.Fatalf("frames = %d, want 2", len(frames))
	}
	if frames[0].Event != "" || frames[0].Data != `{"choices":[]}` {
		t.Fatalf("frame 0 = %+v", frames[0])
	}
	if frames[1].Data != "[DONE]" {
		t.Fatalf("frame 1 = %+v", frames[1])
	}
}

func TestMultilineDataCRLFAndID(t *testing.T) {
	in := "id: 7\r\nevent: x\r\ndata: line one\r\ndata: line two\r\n\r\n"
	frames, _ := decodeAll(t, in)
	if len(frames) != 1 {
		t.Fatalf("frames = %d, want 1", len(frames))
	}
	if frames[0].ID != "7" || frames[0].Event != "x" || frames[0].Data != "line one\nline two" {
		t.Fatalf("frame = %+v", frames[0])
	}
}

func TestTruncatedTailIsDiscarded(t *testing.T) {
	in := "event: a\ndata: {}\n\nevent: b\ndata: {\"cut"
	frames, err := decodeAll(t, in)
	if !errors.Is(err, ErrTruncated) {
		t.Fatalf("err = %v, want ErrTruncated", err)
	}
	if len(frames) != 1 || frames[0].Event != "a" {
		t.Fatalf("frames = %+v, want only the complete frame", frames)
	}
	// A last line without its newline is truncated too.
	if _, err := decodeAll(t, "data: x"); !errors.Is(err, ErrTruncated) {
		t.Fatalf("no-newline tail: err = %v, want ErrTruncated", err)
	}
}

func TestUnknownFieldAndColonlessLineIgnored(t *testing.T) {
	in := "retry: 1500\nnocolonline\nevent: k\ndata: v\n\n"
	frames, _ := decodeAll(t, in)
	if len(frames) != 1 || frames[0].Event != "k" || frames[0].Data != "v" {
		t.Fatalf("frames = %+v", frames)
	}
}

func TestStreamEndsAndCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := make(chan Frame, 8)
	if err := Stream(ctx, strings.NewReader("event: a\ndata: 1\n\nevent: b\ndata: 2\n\n"), out); err != nil {
		t.Fatalf("Stream err = %v", err)
	}
	// a stream cut inside a frame ends with ErrTruncated, not silently
	if err := Stream(ctx, strings.NewReader("event: a\ndata: 1\n\nevent: b\ndata: {\"cut"), make(chan Frame, 4)); !errors.Is(err, ErrTruncated) {
		t.Fatalf("truncated stream: err = %v, want ErrTruncated", err)
	}
	// a line longer than the buffer is read whole
	long := strings.Repeat("x", 200*1024)
	big := make(chan Frame, 1)
	if err := Stream(ctx, strings.NewReader("data: "+long+"\n\n"), big); err != nil {
		t.Fatalf("long line: %v", err)
	}
	if f := <-big; f.Data != long {
		t.Fatalf("long line clipped: %d bytes", len(f.Data))
	}
	if len(out) != 2 {
		t.Fatalf("buffered %d, want 2", len(out))
	}
	// An unending reader: the ctx ends the stream.
	stop := make(chan struct{})
	slow := &neverReader{stop: stop}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer func() { cancel2(); close(stop) }()
	out2 := make(chan Frame, 1)
	if err := Stream(ctx2, io.MultiReader(strings.NewReader("event: a\ndata: 1\n\n"), slow), out2); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Stream err = %v, want DeadlineExceeded", err)
	}
	if len(out2) != 1 {
		t.Fatalf("buffered %d, want the one frame before the stall", len(out2))
	}
}

// neverReader blocks until the test ends, then reports EOF (so no goroutine
// outlives the test).
type neverReader struct{ stop <-chan struct{} }

func (n *neverReader) Read([]byte) (int, error) {
	<-n.stop
	return 0, io.EOF
}
