package sidecar

import (
	"bytes"
	"sync"
)

// tail keeps the last lines written to it — the product's output, for the
// error page and the tests. It is an io.Writer safe for concurrent use:
// the product's stdout and stderr are copied into it from two goroutines.
type tail struct {
	mu    sync.Mutex
	lines []string
	part  []byte // the current, unterminated line
	n     int    // how many complete lines to keep
}

func newTail(n int) *tail {
	if n <= 0 {
		n = 40
	}
	return &tail{n: n}
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(p) // reported back in full: a short count would stop an io.MultiWriter before its later writers
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			t.part = append(t.part, p...)
			break
		}
		t.part = append(t.part, p[:i]...)
		t.push(string(t.part))
		t.part = t.part[:0]
		p = p[i+1:]
	}
	return n, nil
}

func (t *tail) push(line string) {
	t.lines = append(t.lines, line)
	if len(t.lines) > t.n {
		t.lines = t.lines[len(t.lines)-t.n:]
	}
}

// String returns the kept lines, oldest first, ending with the partial line.
func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := ""
	for _, l := range t.lines {
		out += l + "\n"
	}
	if len(t.part) > 0 {
		out += string(t.part)
	}
	return out
}
