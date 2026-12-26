package delegation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/bashtool"
	"zbot/zh/domain"
)

type fakeRunner struct {
	lastAgent, lastTask, lastCallID, lastID string
	lastTimeout                             time.Duration
	lastOffset                              int
}

func (f *fakeRunner) Start(_ context.Context, agent, task, callID string) domain.Result {
	f.lastAgent, f.lastTask, f.lastCallID = agent, task, callID
	return domain.Result{Output: "started:c1"}
}
func (f *fakeRunner) Wait(_ context.Context, id string, timeout time.Duration) domain.Result {
	f.lastID, f.lastTimeout = id, timeout
	return domain.Result{Output: "done"}
}
func (f *fakeRunner) Status(id string) domain.Result {
	f.lastID = id
	return domain.Result{Output: "running"}
}
func (f *fakeRunner) Cancel(_ context.Context, id string) domain.Result {
	f.lastID = id
	return domain.Result{Output: "cancelled"}
}
func (f *fakeRunner) Read(id string, offset int) domain.Result {
	f.lastID, f.lastOffset = id, offset
	return domain.Result{Output: "page"}
}

func TestParseVerbAndTools(t *testing.T) {
	args, err := ParseVerb(CommandInput{Verb: "delegate run", Args: []string{"--agent", "coder"}, Task: "fix it", HasTask: true})
	if err != nil || args["agent"] != "coder" || args["task"] != "fix it" {
		t.Fatalf("delegate run parse: %+v %v", args, err)
	}
	if _, err := ParseVerb(CommandInput{Verb: "delegate wait", Args: []string{"c1", "--timeout", "9999"}}); !errors.Is(err, bashtool.ErrInvalidInput) {
		t.Fatalf("want invalid timeout error, got %v", err)
	}
	if _, err := ParseVerb(CommandInput{Verb: "delegate read", Args: []string{"c1", "--offset", "4096"}}); err != nil {
		t.Fatalf("delegate read parse: %v", err)
	}
	f := &fakeRunner{}
	ts := Tools(f)
	if len(ts) != 5 {
		t.Fatalf("want 5 tools, got %d", len(ts))
	}
	ctx := WithCallID(context.Background(), "call-7")
	if res := ts[0].Exec(ctx, `{"agent":"coder","task":"build"}`); !strings.Contains(res.Output, "started") || f.lastCallID != "call-7" {
		t.Fatalf("run tool: %+v callID=%q", res, f.lastCallID)
	}
	if res := ts[1].Exec(ctx, `{"id":"c1","timeout_seconds":10}`); res.Output != "done" || f.lastTimeout != 10*time.Second {
		t.Fatalf("wait tool: %+v timeout=%v", res, f.lastTimeout)
	}
	if res := ts[4].Exec(ctx, `{"id":"c1","offset":128}`); res.Output != "page" || f.lastOffset != 128 {
		t.Fatalf("read tool: %+v offset=%d", res, f.lastOffset)
	}
}
