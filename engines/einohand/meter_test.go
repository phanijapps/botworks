package einohand

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
)

// TestTheMeter (32, FreeHand style): after each step the next request
// carries one request-only line — the step just finished out of the
// budget, the context estimate, the output so far, the elapsed time —
// appended to the last message; the first request carries none; nothing
// of it is stored.
func TestTheMeter(t *testing.T) {
	sh := &scriptShell{}
	h := newHarness(t,
		scriptStep{calls: []schema.ToolCall{{ID: "c1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("echo one")}}}},
		scriptStep{calls: []schema.ToolCall{{ID: "c2", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("echo two")}}}},
		scriptStep{text: "done"})
	h.tools = []domain.Tool{sh}
	h.hooks = &fakeHooks{}
	base, err := os.MkdirTemp("", "km-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	h.runDir = func(sessionID string) string { return filepath.Join(base, "runs", sessionID) }
	ch, err := h.run(context.Background(), "do it")
	if err != nil {
		t.Fatal(err)
	}
	for range ch {
	}
	reqs := h.model.requestsOf()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3", len(reqs))
	}
	last := func(msgs []*schema.Message) string {
		if len(msgs) == 0 {
			return ""
		}
		return msgs[len(msgs)-1].Content
	}
	if strings.Contains(strings.Join(contents(reqs[0]), "\n"), "[step ") {
		t.Fatalf("the first request carries a meter:\n%s", last(reqs[0]))
	}
	meter := regexp.MustCompile(`(?s)\n\n\[step (\d+) of 32 · context ≈ (\d+) tokens · (\d+) out so far · (?:(?:[0-9.]+)(?:h|m|s))+\]$`) // any Duration: 0s, 1m2s, 1h0m0s
	for i, want := range []string{"1", "2"} {
		lastMsg := reqs[i+1][len(reqs[i+1])-1]
		if lastMsg.Role != schema.Tool {
			t.Fatalf("request %d: the meter is not appended to the tool result (role %q)", i+2, lastMsg.Role)
		}
		m := meter.FindStringSubmatch(lastMsg.Content)
		if m == nil {
			t.Fatalf("request %d: the last message lacks the meter line:\n%s", i+2, lastMsg.Content)
		}
		if m[1] != want || m[3] != fmt.Sprint(5*(i+1)) { // the fake model reports 5 completion tokens a step: the meter sums them
			t.Fatalf("request %d: meter = %q, want step %s and %d out", i+2, m[0], want, 5*(i+1))
		}
		if n := len(reqs[i+1]); reqs[i+1][n-2].Role != schema.Assistant {
			t.Fatalf("request %d: the meter was not appended to the last message", i+2)
		}
	}
	// exactly one line per request from the second on, on the last message
	// alone: a copy, never the live message (an in-place append would show
	// the step-1 line inside the first tool result at step 3 too)
	for i, req := range reqs {
		want := 1
		if i == 0 {
			want = 0
		}
		if n := strings.Count(strings.Join(contents(req), "\n"), "[step "); n != want {
			t.Fatalf("request %d carries %d meter lines, want %d", i+1, n, want)
		}
	}
	// request-only: no row carries it
	rows, err := h.st.Replay("s-"+t.Name(), 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if strings.Contains(r.Content, "[step ") {
			t.Fatalf("a stored row carries the meter: %+v", r)
		}
	}
}

func contents(msgs []*schema.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.Content)
	}
	return out
}

// requestsOf is every request the fake model received, in order.
func (f *fakeModel) requestsOf() [][]*schema.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]*schema.Message(nil), f.requests...)
}
