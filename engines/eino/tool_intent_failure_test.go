package eino

import (
	"context"
	"database/sql"
	"sync/atomic"
	"testing"

	"zbot/zh/domain"
)

func TestIntentPersistenceFailureStopsToolInBothLoops(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			sid := "intent-failure-" + loop
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{sid: {{toolCall: "probe", args: `{}`}, {content: "done"}}}}}
			a := newADKDelegating(t, gen, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			var executed int32
			a.toolProv = &liveProvider{ts: []domain.Tool{countingTool{name: "probe", execs: &executed}}}
			db, err := sql.Open("sqlite", a.st.Path())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			if _, err = db.Exec(`CREATE TRIGGER reject_intent_receipt BEFORE INSERT ON tool_intent_receipts_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
				t.Fatal(err)
			}
			ch, err := a.RunGoal(context.Background(), domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"})
			if err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, ch)
			if got := atomic.LoadInt32(&executed); got != 0 {
				t.Fatalf("tool executed %d times after intent persistence failed", got)
			}
			for _, event := range events {
				if event.Kind == domain.EventToolCall {
					t.Fatal("tool event emitted despite rejected intent")
				}
			}
		})
	}
}
