package progress

import (
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"strings"
)

// Round observes an already executed batch. An ordinary successful command,
// write or wait is a progress barrier, even when its output is unchanged.
// Only exact failure cycles can justify a stop. A read may be polling.
type Round struct {
	digest         hash.Hash
	progress, read bool
}

// Observe includes the operation, argument bytes, failure category and actual
// evidence. Call IDs differ on legitimate retries and are intentionally absent.
func (r *Round) Observe(name, args, failure, evidence string, incomplete bool) {
	if incomplete || strings.Contains(evidence, "bytes truncated]") || strings.Contains(evidence, "[capture stopped at ") || strings.Contains(evidence, "[output summarized") || strings.Contains(evidence, "[full output saved to ") {
		r.progress = true
		return
	}
	if failure == "" {
		if name != "read" {
			r.progress = true
			return
		}
		r.read = true
	}
	if r.digest == nil {
		r.digest = sha256.New()
	}
	for _, field := range []string{name, args, failure, evidence} {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(field)))
		_, _ = r.digest.Write(size[:])
		_, _ = r.digest.Write([]byte(field))
	}
}

// Loop belongs to one execution. Only digests of the last five eligible
// rounds survive a decision. New evidence starts a fresh candidate cycle.
type Loop struct {
	last  [5]observation
	count int
}

type observation struct {
	digest [sha256.Size]byte
	read   bool
}

// Decision carries host text only. It never includes tool input or output.
type Decision struct {
	Note string
	Stop bool
}

// Recovery guidance is request-only. The same fixed text also identifies the decision on the Timeline.
const (
	RetryNote       = "progress: repeated evidence. Check the last result and correct the next action."
	AlternativeNote = "progress: no new evidence. Try a different approach or finish from what you have."
	Stalled         = "progress: stalled after repeated failures. The task is incomplete."
)

// Finish permits a retry, warns on the first repeat, then asks for an
// alternative. A fifth identical or alternating failure confirms persistence
// after both warnings. Repeated successful reads remain advisory.
func (l *Loop) Finish(r Round) Decision {
	if r.progress || r.digest == nil {
		*l = Loop{}
		return Decision{}
	}
	if l.count == len(l.last) {
		copy(l.last[:], l.last[1:])
		l.count--
	}
	key := observation{read: r.read}
	copy(key.digest[:], r.digest.Sum(nil))
	l.last[l.count] = key
	l.count++
	n := l.count
	if n >= 5 && key == l.last[n-3] && key == l.last[n-5] && l.last[n-2] == l.last[n-4] {
		if r.read || l.last[n-2].read {
			return Decision{}
		}
		return Decision{Note: Stalled, Stop: true}
	}
	if n >= 4 && key == l.last[n-3] && l.last[n-2] == l.last[n-4] {
		return Decision{Note: AlternativeNote}
	}
	if n >= 3 && key == l.last[n-2] && key == l.last[n-3] {
		return Decision{}
	}
	if n >= 2 && key == l.last[n-2] || n >= 3 && key == l.last[n-3] {
		return Decision{Note: RetryNote}
	}
	return Decision{}
}
