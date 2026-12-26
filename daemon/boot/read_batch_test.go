package boot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"zbot/engine/einohand"
	"zbot/engine/einohand/lib/hooks"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"

	"zbot/daemon/chat"
	"zbot/zh/domain"
)

type readFixture struct {
	f            *turnFixture
	active, peak atomic.Int32
	reverse      *readGate
}

func (r *readFixture) Def() domain.Def {
	return domain.Def{Name: "agent_show", Description: "fixture read"}
}
func (r *readFixture) PrepareRead(args string) func(context.Context) domain.Result {
	return func(ctx context.Context) domain.Result { return r.Exec(ctx, args) }
}

func (r *readFixture) Exec(ctx context.Context, args string) domain.Result {
	r.f.calls.Add(1)
	n := r.active.Add(1)
	defer r.active.Add(-1)
	for peak := r.peak.Load(); n > peak; peak = r.peak.Load() {
		if r.peak.CompareAndSwap(peak, n) {
			break
		}
	}
	var input struct{ Name string }
	if err := json.Unmarshal([]byte(args), &input); err != nil {
		return domain.Result{Err: err}
	}
	if r.reverse != nil {
		return r.reverse.call(ctx, input.Name)
	}
	select {
	case <-time.After(200 * time.Millisecond):
		return domain.Result{Output: "evidence " + input.Name}
	case <-ctx.Done():
		return domain.Result{Err: ctx.Err()}
	}
}

type readGate struct {
	started, finished chan string
	release           map[string]chan struct{}
}

func (g *readGate) call(ctx context.Context, name string) domain.Result {
	g.started <- name
	select {
	case <-ctx.Done():
		return domain.Result{Err: ctx.Err()}
	case <-g.release[name]:
		g.finished <- name
		if name == "item2" {
			return domain.Result{Err: fmt.Errorf("evidence %s failed", name)}
		}
		return domain.Result{Output: "evidence " + name}
	}
}

func TestReadBatchRound(t *testing.T) {
	for _, quick := range []bool{true, false} {
		t.Run(fmt.Sprint(quick), func(t *testing.T) {
			f := newTurnFixture(t, turnCase{chat: quick, tools: 4, readBatch: true})
			f.seed(t, "fixture")
			if quick {
				f.service.SetExtraToolsForModel(func(id string, _ providers.Provider, _ string) []domain.Tool {
					return einohand.NewCommandTools(einohand.CommandToolOptions{SessionID: id, Store: f.db, Tools: listProv{tools: []domain.Tool{f.reads}}, Hooks: &hooks.Runner{Snapshot: registry.New().Snapshot}})
				})
			}
			f.validate = true
			f.checkRequest = func(msgs []providers.ChatMessage, round int) bool {
				if round == 1 {
					return true
				}
				index := 0
				for _, m := range msgs {
					if m.Role != "tool" {
						continue
					}
					if m.ToolCallID != fmt.Sprintf("call-%d", index+1) || !strings.Contains(m.Content, fmt.Sprintf("item%d", index)) {
						return false
					}
					index++
				}
				return index == 4
			}
			gate := &readGate{started: make(chan string, 4), finished: make(chan string, 4), release: map[string]chan struct{}{}}
			for i := range 4 {
				gate.release[fmt.Sprintf("item%d", i)] = make(chan struct{})
			}
			f.reads.reverse = gate
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			done := make(chan chat.SendOutcome, 1)
			go func() {
				if quick {
					// Exercise the streaming entry point with a provider that
					// falls back to JSON for tool intent and the final reply.
					done <- f.service.SendStreamIn(ctx, "fixture", "question", "fixture", "model", func(chat.Delta) {})
					return
				}
				done <- f.send(ctx, "fixture")
			}()
			for range 4 {
				select {
				case <-gate.started:
				case <-ctx.Done():
					t.Fatal("no overlap")
				}
			}
			for i := 3; i >= 0; i-- {
				name := fmt.Sprintf("item%d", i)
				close(gate.release[name])
				if <-gate.finished != name {
					t.Fatal("unexpected completion")
				}
			}
			out := <-done
			f.check(t, "fixture", out)
			if !strings.Contains(out.Rows[4].Content, "failed") {
				t.Fatal("failed read lost")
			}
			events, err := f.db.Events("fixture", "", 100)
			if err != nil {
				t.Fatal(err)
			}
			var count, decisions int
			for _, ev := range events {
				if ev.Kind == string(domain.EventHookDecision) {
					if ev.ExecutionID != "exec-root-fixture" || decisions != count*2 && decisions != count*2+1 {
						t.Fatal("lost execution scope")
					}
					decisions++
				}
				if ev.Kind != string(domain.EventToolCall) {
					continue
				}
				if !strings.Contains(ev.Payload, fmt.Sprintf("item%d", count)) {
					t.Fatal("out-of-order event")
				}
				count++
			}
			if quick && decisions != 8 {
				t.Fatal("lost hook decisions", decisions)
			}
			if count != 4 || f.reads.peak.Load() != 4 || f.reads.active.Load() != 0 {
				t.Fatal("incorrect execution count")
			}
		})
	}
}

func TestReadBatchCancel(t *testing.T) {
	for _, quick := range []bool{true, false} {
		t.Run(fmt.Sprint(quick), func(t *testing.T) {
			f := newTurnFixture(t, turnCase{chat: quick, tools: 4, readBatch: true})
			f.seed(t, "fixture")
			gate := &readGate{started: make(chan string, 4)}
			f.reads.reverse = gate
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			done := make(chan chat.SendOutcome, 1)
			go func() {
				if quick {
					// Exercise the streaming entry point with a provider that
					// falls back to JSON for tool intent and the final reply.
					done <- f.service.SendStreamIn(ctx, "fixture", "question", "fixture", "model", func(chat.Delta) {})
					return
				}
				done <- f.send(ctx, "fixture")
			}()
			for range 4 {
				select {
				case <-gate.started:
				case <-ctx.Done():
					t.Fatal("missing worker")
				}
			}
			if quick {
				cancel()
			} else if err := f.engine.Cancel(t.Context(), "fixture"); err != nil {
				t.Fatal(err)
			}
			out := <-done
			if f.reads.active.Load() != 0 || f.rounds.Load() != 1 || len(out.Rows) != 6 {
				t.Fatal("worker or row leak", len(out.Rows), out.Err)
			}
			status, _, err := f.db.ExecutionResult("exec-root-fixture")
			if err != nil || status == "completed" || status == "running" {
				t.Fatal(status, err)
			}
		})
	}
}

func BenchmarkReadCancellation(b *testing.B) {
	var samples []int64
	for i := -1; i < b.N; i++ {
		ctx, cancel := context.WithCancel(b.Context())
		started := make(chan struct{}, 4)
		done := make(chan error, 1)
		go func() {
			done <- domain.RunToolBatch(ctx, 4, func(int) func(context.Context) int {
				return func(ctx context.Context) int { started <- struct{}{}; <-ctx.Done(); return 1 }
			}, func(context.Context, int) int { return 0 }, func(context.Context, int, int) error { return nil })
		}()
		for range 4 {
			<-started
		}
		now := time.Now()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			b.Fatal(err)
		}
		if i >= 0 {
			samples = append(samples, time.Since(now).Microseconds())
		}
	}
	reportPercentiles(b, "cancel_", samples)
}

func BenchmarkReadBatch(b *testing.B) {
	for _, quick := range []bool{true, false} {
		name := fmt.Sprintf("chat-%t", quick)
		benchmarkCase(b, turnCase{name: name, chat: quick, tools: 4, readBatch: true}, true)
	}
}
