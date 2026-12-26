package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestContinuityCompleteExchanges(t *testing.T) {
	db := openMem(t)
	intent := Message{ID: "intent", Role: "assistant", ToolCalls: `[{"id":"a"},{"id":"b"}]`}
	appendAll(t, db, Message{ID: "orphan", Role: "tool", ToolCallID: "orphan"}, msg("user", "keep"), intent,
		Message{ID: "result-a", Role: "tool", ToolCallID: "a"}, Message{ID: "result-b", Role: "tool", ToolCallID: "b"},
		Message{ID: "pending", Role: "assistant", ToolCalls: `[{"id":"x"},{"id":"y"}]`},
		Message{ID: "partial", Role: "tool", ToolCallID: "x"}, msg("user", "correction"))
	for _, bound := range []int{3, 6, 20} {
		w, err := db.ContinuityWindow(t.Context(), "default", "", 0, bound)
		if err != nil {
			t.Fatal(err)
		}
		got := w.ProviderRows()
		if len(got) != 5 || got[1].ID != "intent" || got[3].ID != "result-b" || got[4].Content != "correction" {
			t.Fatal(got)
		}
	}
}

func TestContinuityProjectionBound(t *testing.T) {
	db, root, _ := seedExecutionTail(t, maxPriorRows+4000)
	w, err := db.ContinuityWindow(t.Context(), "fixture", root, 0, 400)
	if err == nil || len(w.Prior) != 0 {
		t.Fatal("unbounded projection", err)
	}
}

func TestContinuitySnapshot(t *testing.T) {
	db, root, child := seedExecutionTail(t, 1000)
	ctx := t.Context()
	// The newer, invalid marker claims a child's boundary. It must never
	// hide the last usable root reference or publish the child's content.
	for _, tc := range []struct {
		exec string
		base int64
	}{
		{root, 2}, {child, 5}, {child, 10},
	} {
		id := fmt.Sprintf("summary-%d", tc.base)
		row, err := db.Append(Message{ID: id, SessionID: "fixture", ExecutionID: tc.exec, Role: "summary", Content: id})
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.db.ExecContext(ctx, `INSERT INTO compactions VALUES(?, 'fixture', ?, ?, ?, 100, 5, ?)`, id, tc.exec, tc.base, row.ID, now())
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := db.db.ExecContext(ctx, `INSERT INTO compactions VALUES('bad','fixture',NULL,10,'summary-10',100,5,?)`, now())
	if err != nil {
		t.Fatal(err)
	}
	before, err := db.Replay("fixture", 0, 2000)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		exec string
		base int64
	}{
		{root, 2}, {child, 10}, {"", 2},
	} {
		w, err := db.ContinuityWindow(ctx, "fixture", tc.exec, 0, 200)
		if err != nil || w.Summary == nil || w.BaseSeq != tc.base || w.Summary.Content != fmt.Sprintf("summary-%d", tc.base) {
			t.Fatalf("marker %s, %v, %v", tc.exec, w.Summary, err)
		}
		exec := tc.exec
		if exec == "" {
			exec = root
		}
		var want []Message
		for _, row := range before {
			if row.ExecutionID == exec && row.Role != "summary" {
				want = append(want, row)
			}
		}
		if !reflect.DeepEqual(w.ProviderRows(), want) || len(w.Rows) > 200 {
			t.Fatal("lost or mixed source rows")
		}
	}
	// A marker and a later row arriving after the goal cannot change its view.
	w, err := db.ContinuityWindow(ctx, "fixture", root, 1001, 400)
	if err != nil || w.Summary != nil || len(w.ProviderRows()) != 800 || w.ProviderRows()[0].Seq != 1 {
		t.Fatal("goal boundary", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := db.ContinuityWindow(cancelled, "fixture", root, 0, 200); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	reopened, err := Open(db.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	after, err := reopened.Replay("fixture", 0, 2000)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("transcript changed on recovery", err)
	}
	w, err = reopened.ContinuityWindow(ctx, "fixture", "", 0, 200)
	if err != nil || w.BaseSeq != 2 || len(w.ProviderRows()) != 802 {
		t.Fatal("last good marker lost", err)
	}
}
