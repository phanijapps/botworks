package store

import (
	"testing"

	"zbot/zh/domain"
)

func finishNewerAttempt(t *testing.T, s *Store, root string) {
	t.Helper()
	goal, err := s.Append(Message{ID: "later-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "newer"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinishGoalAttempt(attempt, "completed"); err != nil {
		t.Fatal(err)
	}
}

func TestSourceAdmissionRejectsFinishedNewerAttempt(t *testing.T) {
	t.Run("root MCP", func(t *testing.T) {
		t.Parallel()
		s, root, ref := rootMCPFixture(t)
		saved, err := s.SaveRootMCPHistory(t.Context(), ref, "source")
		if err != nil {
			t.Fatal(err)
		}
		finishNewerAttempt(t, s, root)
		readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
		bound := false
		err = s.WithAllSourceHistoryAdmission(t.Context(), nil, []MCPHistoryReference{saved}, nil, nil, false, ref.AttemptID, readers, nil, func() error { bound = true; return nil })
		if err == nil || bound {
			t.Fatalf("older root MCP attempt admitted: %v", err)
		}
	})
	t.Run("child MCP and recipient coverage", func(t *testing.T) {
		t.Parallel()
		s, root, ref := childMCPFixture(t)
		saved, err := s.SaveChildMCPHistory(t.Context(), root, ref, "source")
		if err != nil {
			t.Fatal(err)
		}
		child := ChildMCPHistoryReference{Reference: saved, RootExecutionID: root, Origins: []FeedOriginActor{{ExecutionID: ref.ExecutionID, ParentID: root, Agent: ref.Agent, Depth: 1}}}
		finishNewerAttempt(t, s, root)
		readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
		for _, tc := range []struct {
			child    []ChildMCPHistoryReference
			coverage bool
		}{{[]ChildMCPHistoryReference{child}, false}, {nil, true}} {
			bound := false
			err = s.WithAllSourceHistoryAdmission(t.Context(), nil, nil, tc.child, nil, tc.coverage, ref.AttemptID, readers, nil, func() error { bound = true; return nil })
			if err == nil || bound {
				t.Fatalf("older child MCP attempt admitted: %v", err)
			}
		}
	})
	t.Run("native fetch", func(t *testing.T) {
		t.Parallel()
		s, root := nativeFetchSnapshotFixture(t)
		refs, err := readNativeFetchSnapshot(t.Context(), s, root)
		if err != nil || len(refs) != 1 {
			t.Fatalf("snapshot: %+v %v", refs, err)
		}
		finishNewerAttempt(t, s, root)
		readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
		bound := false
		err = s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{Roots: refs}, nil, false, refs[0].AttemptID, readers, nil, func() error { bound = true; return nil })
		if err == nil || bound {
			t.Fatalf("older native attempt admitted: %v", err)
		}
	})
}
