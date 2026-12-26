package chat

import (
	"context"
	"strings"
	"sync"
	"time"

	"zbot/zh/domain"
)

// deltaCoalescer batches volatile chat deltas for the bus (~100ms or
// kind-change flush) so bounded mailboxes never thrash on token rates,
// while the caller's onDelta receives every fragment directly.
type deltaCoalescer struct {
	s       *Service
	session string
	onDelta func(Delta)
	mu      sync.Mutex
	closed  bool
	bufKind string
	buf     strings.Builder
	timer   *time.Timer
	stamp   time.Time
}

const deltaFlushInterval = 100 * time.Millisecond

func newDeltaCoalescer(s *Service, sessionID string, onDelta func(Delta)) *deltaCoalescer {
	c := &deltaCoalescer{s: s, session: sessionID, onDelta: onDelta}
	c.mu.Lock()
	c.timer = time.AfterFunc(deltaFlushInterval, c.tick)
	c.mu.Unlock()
	return c
}

func (c *deltaCoalescer) push(d Delta) {
	if c.onDelta != nil {
		c.onDelta(d) // direct leg: every fragment, no batching
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if d.Kind != c.bufKind || time.Since(c.lastFlush()) >= deltaFlushInterval {
		c.flushLocked()
		c.bufKind = d.Kind
	}
	c.buf.WriteString(d.Text)
}

// lastFlush reads the flush timestamp; caller holds c.mu.
func (c *deltaCoalescer) lastFlush() time.Time { return c.stamp }

func (c *deltaCoalescer) tick() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.flushLocked()
	c.timer.Reset(deltaFlushInterval)
}

// flush publishes the buffered fragment as ONE volatile bus event.
// ctx-ok: F-15-family fire-and-forget volatile emit (drop-oldest bus).
func (c *deltaCoalescer) flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.flushLocked()
}

// flushLocked publishes the buffer; caller holds c.mu.
func (c *deltaCoalescer) flushLocked() {
	if c.buf.Len() == 0 || c.s.bus == nil {
		c.buf.Reset()
		return
	}
	_ = c.s.bus.Publish(context.Background(), domain.TimelineEvent{ // ctx-ok: F-15-family volatile fire-and-forget emit (coalescer goroutine)
		ID: c.s.idGen(), SessionID: c.session, Kind: domain.EventChatDelta, Text: c.buf.String(),
	})
	c.buf.Reset()
	c.stamp = time.Now()
}

// close stops the timer and flushes the tail. After close, tick cannot
// resurrect the timer (closed flag under the same mutex) and push is a
// no-op on the bus leg.
func (c *deltaCoalescer) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.flushLocked()
}
