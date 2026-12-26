package boot

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zbot/daemon/apiclient"
	"zbot/daemon/chat"
	"zbot/daemon/server"
	"zbot/engine/einohand"
	"zbot/zh/domain"
)

// Run the shared provider decoder through the actual Quick Chat dispatch
// path. Late fragments must never complete a previously terminated call.
func TestFragmentedToolDispatch(t *testing.T) {
	for _, mode := range []string{"complete", "late", "partial", "error"} {
		t.Run(mode, func(t *testing.T) {
			f := newTurnFixture(t, turnCase{chat: true, stream: true, retry: true})
			f.seed(t, "default")
			var requests atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if requests.Add(1) > 1 {
					fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"finished"},"finish_reason":"stop"}]}`+"\n\n")
					return
				}
				fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"shell","arguments":"{"}}]}}]}`+"\n\n")
				const tail = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"}"}}]}}]}`
				const finish = `data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`
				if mode == "complete" {
					fmt.Fprint(w, tail+"\n\n")
				}
				fmt.Fprint(w, finish+"\n\n")
				if mode == "late" {
					fmt.Fprint(w, tail+"\n\n")
				}
				if mode == "error" {
					fmt.Fprint(w, "event: error\ndata: {}\n\n")
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer provider.Close()
			f.provider.BaseURL = provider.URL
			out := f.send(t.Context(), "default")
			if mode == "complete" {
				if out.Err != nil || requests.Load() != 2 || f.calls.Load() != 1 {
					t.Fatalf("expected one tool: %d requests, %d calls, %v", requests.Load(), f.calls.Load(), out.Err)
				}
			} else if out.Err == nil || requests.Load() != 1 || f.calls.Load() != 0 || len(out.Rows) != 1 {
				t.Fatalf("unexpected dispatch: %d requests, %d calls, %+v", requests.Load(), f.calls.Load(), out)
			}
		})
	}
}

// The provider cannot finish until the session subscriber sees the first
// fragment. A completion wrapped in a stream would time out here.
func TestAgentAnswerPreview(t *testing.T) {
	for _, mode := range []string{"complete", "disconnect", "cancel", "truncated", "error", "json"} {
		t.Run(mode, func(t *testing.T) {
			runAnswerPreview(t, mode, nil)
		})
	}
}

type previewTiming struct {
	first, wall int64
	report      domain.TurnReport
}

func BenchmarkAgentAnswerPreview(b *testing.B) {
	for _, mode := range []string{"complete", "json", "truncated"} {
		b.Run(mode, func(b *testing.B) {
			var samples, first []int64
			var reports []domain.TurnReport
			b.StopTimer()
			for i := -1; i < b.N; i++ {
				var timer *testing.B
				if i >= 0 {
					timer = b
				}
				s := runAnswerPreview(b, mode, timer)
				if i >= 0 {
					samples = append(samples, s.wall)
					reports = append(reports, s.report)
					if mode != "json" {
						first = append(first, s.first)
					}
				}
			}
			reportPercentiles(b, "", samples)
			if len(first) > 0 {
				reportPercentiles(b, "preview_", first)
			}
			reportWork(b, reports)
		})
	}
}

func runAnswerPreview(t testing.TB, mode string, timer *testing.B) previewTiming {
	t.Helper()
	var sample previewTiming
	f := newTurnFixture(t, turnCase{tools: 1})
	const id = "preview"
	f.seed(t, id)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	release := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch f.rounds.Load() {
		case 0:
			f.ServeHTTP(w, r)
			return
		case 1:
			f.rounds.Add(1)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"{\"decision\":\"finish\"}"},"finish_reason":"stop"}]}`)
			return
		}
		f.rounds.Add(1)
		var input struct {
			Stream bool              `json:"stream"`
			Tools  []json.RawMessage `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !input.Stream || len(input.Tools) != 0 {
			t.Error("expected a tool-free stream")
		}
		if mode == "json" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"First fragment"},"finish_reason":"stop"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning_content":"private"}}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"First "}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			return
		case <-ctx.Done():
			return
		case <-release:
		}
		if mode == "error" {
			fmt.Fprint(w, `data: {"error":{"message":"failed"}}`+"\n\ndata: [DONE]\n\n")
		} else if mode != "truncated" {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"fragment"},"finish_reason":"stop"}]}`+"\n\n")
		}
	}))
	t.Cleanup(provider.Close)
	f.provider.BaseURL = provider.URL
	runDir := t.TempDir()
	f.engine = einohand.New(einohand.Deps{Providers: f, Store: f.db, Bus: f.bus, Tools: listProv{tools: []domain.Tool{f}}, MaxSteps: 1, RunDir: func(string) string { return runDir }})
	wireResearchPath(f.service, nil, f.engine, f.db, false)
	api := server.New(nil, nil, nil, f.service, f.engine, f.bus, f.db, nil, nil, nil, nil, "test")
	daemon := httptest.NewServer(api.Routes())
	t.Cleanup(daemon.Close)
	defer cancel()
	client, err := apiclient.NewClient(daemon.URL)
	if err != nil {
		t.Fatal(err)
	}
	read := func() (*bufio.Scanner, func()) {
		res, err := client.StreamSessionEvents(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		closeStream := func() { _ = res.Body.Close() }
		t.Cleanup(closeStream)
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			if strings.Contains(sc.Text(), "agent_answer") {
				t.Fatal("preview in replay")
			}
			if sc.Text() == "event: replay_done" {
				return sc, closeStream
			}
		}
		t.Fatal("missing replay boundary", sc.Err())
		return nil, nil
	}
	frames, disconnect := read()
	done := make(chan chat.SendOutcome, 1)
	ctx = domain.WithTurnObserver(ctx, func(r domain.TurnReport) { sample.report = r })
	if timer != nil {
		timer.StartTimer()
	}
	start := time.Now()
	go func() { done <- f.send(ctx, id) }()
	if mode != "json" {
		var event apiclient.TimelineEvent
		for frames.Scan() {
			if strings.HasPrefix(frames.Text(), "data: ") && json.Unmarshal([]byte(strings.TrimPrefix(frames.Text(), "data: ")), &event) == nil && event.AgentAnswer != nil {
				break
			}
		}
		sample.first = time.Since(start).Microseconds()
		if event.AgentAnswer == nil || event.AgentAnswer.Content != "First " || event.SessionId != id || event.Kind != apiclient.TimelineEventKindChatDelta {
			t.Fatalf("expected first fragment before release, got %+v (%v)", event, frames.Err())
		}
		rows, err := f.db.Replay(id, 0, 20)
		if err != nil || len(rows) != 3 || string(event.AgentAnswer.GoalMessageId) != rows[0].ID {
			t.Fatalf("premature row or wrong goal: %+v %v", rows, err)
		}
		if mode == "cancel" {
			if err := f.engine.Cancel(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if mode == "disconnect" {
		disconnect()
	}
	close(release)
	out := <-done
	sample.wall = time.Since(start).Microseconds()
	if timer != nil {
		timer.StopTimer()
	}
	if sample.report.Rounds != 3 || sample.report.Tools != 1 || sample.report.Usage.Input.Reports != 1 || sample.report.Usage.Input.Value != 100 {
		t.Fatal("incorrect partial usage", sample.report)
	}
	if f.rounds.Load() != 3 || f.calls.Load() != 1 {
		t.Fatalf("requests=%d tool calls=%d rows=%+v", f.rounds.Load(), f.calls.Load(), out.Rows)
	}
	want := 4
	failed := mode == "truncated" || mode == "error"
	if failed || mode == "cancel" {
		want = 3
	}
	if len(out.Rows) != want || failed != (out.Err != nil) {
		t.Fatalf("rows=%+v err=%v", out.Rows, out.Err)
	}
	if want == 4 && out.Rows[3].Content != "First fragment" {
		t.Fatal("wrong final answer")
	}
	read()

	return sample
}
