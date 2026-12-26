package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"zbot/engine/einohand"
	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

type changingErrorTool struct {
	stubTool
	calls     int
	errorOnly bool
}

func (tool *changingErrorTool) Exec(context.Context, string) domain.Result {
	tool.calls++
	if tool.errorOnly {
		return domain.Result{Err: fmt.Errorf("not ready %d", tool.calls)}
	}
	return domain.Result{Output: fmt.Sprint(tool.calls), Err: errors.New("not ready")}
}

func TestProgressChangingFailureEvidence(t *testing.T) {
	for _, errorOnly := range []bool{true, false} {
		tool := &changingErrorTool{stubTool: stubTool{name: "poll"}, errorOnly: errorOnly}
		fc := &fakeCompleter{}
		for i := range MaxToolRounds {
			fc.responses = append(fc.responses, toolCallResp(fmt.Sprint(i), "poll", "{}"))
		}
		fc.responses = append(fc.responses, plainResp("answer"))
		svc, _ := newService(t, fc)
		svc.toolProv = staticProvider{[]domain.Tool{tool}}
		out := svc.SendIn(t.Context(), DefaultSessionID, "question", "p", "m")
		if out.Err != nil || tool.calls != MaxToolRounds || fc.calls != MaxToolRounds+1 {
			t.Fatal(out.Err, tool.calls)
		}
	}
}

func TestProgressTypedRefusal(t *testing.T) {
	tool := einohand.NewCommandTool(einohand.CommandToolOptions{SessionID: DefaultSessionID})
	var responses []providers.ChatResponse
	for i := range 6 {
		responses = append(responses, toolCallResp(fmt.Sprint(i), tool.Def().Name, "{"))
	}
	fc := &fakeCompleter{responses: responses}
	svc, db := newService(t, fc)
	svc.toolProv = staticProvider{[]domain.Tool{tool}}
	out := svc.SendIn(t.Context(), DefaultSessionID, "question", "p", "m")
	if out.Err == nil || out.Err.Error() != progress.Stalled || fc.calls != 5 || len(out.Rows) != 11 || out.EndCursor != out.Rows[10].Seq {
		t.Fatal(out.Err, fc.calls, len(out.Rows))
	}
	status, reason, err := db.ExecutionResult("exec-root-" + DefaultSessionID)
	if err != nil || status != "failed" || reason != progress.Stalled {
		t.Fatal(status, reason, err)
	}
	for _, row := range out.Rows {
		if strings.Contains(row.Content, "progress: ") {
			t.Fatal("stored correction")
		}
	}
}

func TestProgressReadAndPolling(t *testing.T) {
	for _, name := range []string{"read", "poll", "write"} {
		t.Run(name, func(t *testing.T) {
			var responses []providers.ChatResponse
			for i := range MaxToolRounds {
				responses = append(responses, toolCallResp(fmt.Sprint(i), name, `{"path":"fixture"}`))
			}
			fc := &fakeCompleter{responses: append(responses, plainResp("done"))}
			svc, _ := newService(t, fc)
			svc.toolProv = staticProvider{[]domain.Tool{stubTool{name: name}}}
			out := svc.SendIn(t.Context(), DefaultSessionID, "question", "p", "m")
			if out.Err != nil || fc.calls != MaxToolRounds+1 {
				t.Fatal(out.Err, fc.calls)
			}
			if got := strings.Contains(fc.allMessages[2][0].Content, progress.RetryNote); got != (name == "read") {
				t.Fatal("incorrect guidance")
			}
		})
	}
}
