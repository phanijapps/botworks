# sse

The `text/event-stream` decoder for the daemon's SSE operations — the
hand-written companion of the generated client (`daemon/apiclient`),
which returns every stream as a raw `*http.Response`. Every client that
reads a stream (`cmd/zbot`'s `sessions watch`, the conformance suite's
`Driver.Stream`) decodes it here, so "how a frame is parsed" is decided
once.

- Boundaries: stdlib only; it imports nothing from the daemon module.
  It lives under `daemon/apiclient/` so rule 5.5b's allow-list covers
  it (the generated client's subtree, any file); rule 1.1 excludes only
  the generated `gen.go`, so this package is budgeted.
- Entrypoints: `New(r).Next()` (one complete frame or `io.EOF`;
  `ErrTruncated` when the stream ends inside a frame — the partial block
  is discarded, as the specification requires) and `Stream(ctx, r, out)`
  (frames to a channel until the stream ends or ctx is done — the reader
  runs in its own goroutine because a `Read` in flight cannot be
  interrupted; the CALLER closes the body on cancel).
- What it handles, from the server's three writers: `event:`/`data:`/`id:`
  fields, multi-line `data:` joined with newlines, comment blocks (the
  events stream's `: heartbeat`), data-only frames and `data: [DONE]`
  (the OpenAI-compatible stream), CRLF, unknown fields.
