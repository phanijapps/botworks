package einohand

import (
	"fmt"
	"reflect"
	"testing"

	"zbot/engine/einohand/lib/store"
)

// Reference selection is the original session replay followed by filtering,
// tailing and trimming only when the execution overflowed the tail.
func referenceHistory(rows []store.Message, exec string, goal int64) []store.Message {
	var before []store.Message
	for _, r := range rows {
		if r.ExecutionID == exec && r.Seq < goal {
			before = append(before, r)
		}
	}
	if len(before) <= historyTail {
		return before
	}
	for i, r := range before[len(before)-historyTail:] {
		if r.Role == "user" {
			return before[len(before)-historyTail+i:]
		}
	}
	return nil
}

func TestHistoryTailEquivalence(t *testing.T) {
	h := newHarness(t)
	e := h.start()
	for _, tc := range []struct {
		name     string
		count    int
		boundary int
	}{
		{"empty", 0, -1}, {"short", 5, -1}, {"exact", 400, -1}, {"overflow", 401, 3}, {"no-boundary", 401, -1}, {"interleaved", 930, 600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := h.st.EnsureSession(tc.name, "research")
			if err != nil {
				t.Fatal(err)
			}
			child, err := h.st.CreateChildExecution(tc.name, root, "worker")
			if err != nil {
				t.Fatal(err)
			}
			appendRow := func(exec, role string, index int) int64 {
				row := store.Message{SessionID: tc.name, ExecutionID: exec, ID: fmt.Sprintf("%s-%s-%d", tc.name, exec, index), Role: role, Content: "prior", ResponseReplay: "private replay", Reasoning: "reasoning"}
				if role == "tool" {
					row.ToolCallID = "call"
					row.ToolName = "shell"
				}
				if role == "assistant" {
					row.ToolCalls = `[{"id":"call"}]`
				}
				m, err := h.st.Append(row)
				if err != nil {
					t.Fatal(err)
				}
				return m.Seq
			}
			for i := range tc.count {
				role := "assistant"
				if i%2 == 1 {
					role = "tool"
				}
				if i == tc.boundary {
					role = "user"
				}
				if i == 0 && tc.name == "short" {
					role = "summary"
				}
				appendRow(root, role, i)
				if i%2 == 0 {
					appendRow(child, "user", i)
				}
			}
			goal := appendRow(root, "user", tc.count)
			appendRow(child, "assistant", tc.count+1)
			appendRow(root, "assistant", tc.count+1)
			rows, err := h.st.Replay(tc.name, 0, 10000)
			if err != nil {
				t.Fatal(err)
			}
			for _, exec := range []string{root, child} {
				window, err := e.history(t.Context(), runScope{sessionID: tc.name, execID: exec}, goal)
				if err != nil {
					t.Fatal(err)
				}
				got := window.Rows
				want := referenceHistory(rows, exec, goal)
				if !reflect.DeepEqual(historyMessages(got, true), historyMessages(want, true)) {
					t.Fatal("provider replay diverged")
				}
				if tc.name == "overflow" && exec == root && (len(got) == 0 || got[0].Role != "user") {
					t.Fatal("split tool exchange")
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("%s: got %d rows, want %d", exec, len(got), len(want))
				}
			}
		})
	}
}
