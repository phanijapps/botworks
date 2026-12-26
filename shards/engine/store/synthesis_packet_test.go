package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestSynthesisPacketUsesOnlyApprovedEvidenceInAttempt(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "synthesis.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, _ := s.EnsureSession("s", "research")
	if _, err := s.Append(Message{ID: "lost-original", SessionID: "s", ExecutionID: root, Role: "user", Content: "lost original"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM messages WHERE id='lost-original'`); err != nil {
		t.Fatal(err)
	}
	goal, _ := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "surviving follow-up"})
	id, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		id, content, view string
		readable          bool
	}{
		{"good", "raw evidence", "approved evidence", true},
		{"denied", "PRIVATE_SENTINEL", "blocked", false},
		{"failed", "bad response", "error: unavailable", true},
	} {
		if _, err := s.Append(Message{ID: item.id, SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "search", Content: item.content}); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveDelegationView(item.id, item.view, item.readable); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Append(Message{ID: "missing", SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "search", Content: "MISSING_PRIVATE_SENTINEL"}); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishGoalAttempt(id, "failed"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "later", SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "search", Content: "later"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDelegationView("later", "later evidence", true); err != nil {
		t.Fatal(err)
	}
	packet, err := s.BuildSynthesisPacket(t.Context(), "s", id)
	if err != nil || len(packet.Evidence) != 1 || packet.Evidence[0].Text != "approved evidence" || packet.Goal != "surviving follow-up" || !packet.Truncated {
		t.Fatalf("packet %+v %v", packet, err)
	}
	if packet.OriginalGoalKnown || packet.OriginalGoal != "" || len(packet.Instructions) != 1 || packet.Instructions[0].MatchesOriginalGoal {
		t.Fatalf("unrecorded original purpose was invented: %+v", packet.Instructions)
	}
	// An ambiguous legacy row may contain a surviving follow-up. It is not
	// proof of the original purpose, including in synthesis-only recovery.
	if err := s.RecoverLegacyResearchIntent("s"); err != nil {
		t.Fatal(err)
	}
	packet, err = s.BuildSynthesisPacket(t.Context(), "s", id)
	if err != nil || packet.OriginalGoalKnown || packet.OriginalGoal != "" {
		t.Fatalf("ambiguous legacy purpose entered synthesis: %+v %v", packet, err)
	}
	if strings.Contains(packet.Evidence[0].Text, "PRIVATE_SENTINEL") {
		t.Fatal("denied raw result included")
	}
	if _, err := s.BuildSynthesisPacket(t.Context(), "other", id); !errors.Is(err, ErrSynthesisUnavailable) {
		t.Fatalf("cross-session read: %v", err)
	}
}

func TestSynthesisPacketRejectsMissingAndUnfinishedEvidence(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "synthesis-empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, _ := s.EnsureSession("s", "research")
	goal, _ := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "goal"})
	id, _ := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fingerprint", false)
	if _, err := s.BuildSynthesisPacket(t.Context(), "s", id); !errors.Is(err, ErrSynthesisUnavailable) {
		t.Fatalf("running attempt: %v", err)
	}
	if err := s.FinishGoalAttempt(id, "failed"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BuildSynthesisPacket(t.Context(), "s", id); !errors.Is(err, ErrSynthesisUnavailable) {
		t.Fatalf("empty evidence: %v", err)
	}
}

func TestLegacyAttemptWithoutLocalityProvenanceIsRestricted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.EnsureSession("s", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "goal"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`DELETE FROM goal_attempt_locality WHERE attempt_id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "source", SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "search", Content: "source"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDelegationView("source", "approved", true); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishGoalAttempt(id, "failed"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	packet, err := reopened.BuildSynthesisPacket(t.Context(), "s", id)
	if err != nil || !packet.Attempt.Local {
		t.Fatalf("legacy attempt not restricted: %+v %v", packet.Attempt, err)
	}
}

func TestSynthesisPacketMarksEachOmittedProjectionIncomplete(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprintf("missing=%v", missing), func(t *testing.T) {
			s, err := Open(filepath.Join(t.TempDir(), "omission.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close() }()
			root, err := s.EnsureSession("s", "research")
			if err != nil {
				t.Fatal(err)
			}
			goal, err := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "goal"})
			if err != nil {
				t.Fatal(err)
			}
			id, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fp", false)
			if err != nil {
				t.Fatal(err)
			}
			for _, msg := range []Message{{ID: "approved", SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "search", Content: "source"}, {ID: "excluded", SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "search", Content: "PRIVATE_SENTINEL"}} {
				if _, err := s.Append(msg); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.SaveDelegationView("approved", "approved", true); err != nil {
				t.Fatal(err)
			}
			if !missing {
				if err := s.SaveDelegationView("excluded", "blocked", false); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.FinishGoalAttempt(id, "failed"); err != nil {
				t.Fatal(err)
			}
			packet, err := s.BuildSynthesisPacket(t.Context(), "s", id)
			if err != nil || !packet.Truncated || len(packet.Evidence) != 1 || strings.Contains(packet.Evidence[0].Text, "PRIVATE_SENTINEL") {
				t.Fatalf("packet: %+v, %v", packet, err)
			}
		})
	}
}

func TestSynthesisPacketRejectsEvidenceCountOverflow(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "synthesis-overflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("s", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "goal"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 129; i++ {
		id := fmt.Sprintf("source-%d", i)
		if _, err := s.Append(Message{ID: id, SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "search", Content: "raw"}); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveDelegationView(id, "approved", true); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.FinishGoalAttempt(attempt, "failed"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BuildSynthesisPacket(t.Context(), "s", attempt); !errors.Is(err, ErrSynthesisContextLimit) {
		t.Fatalf("expected context limit, got %v", err)
	}
}

func TestSynthesisPacketCountsMatchingGoalOnce(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "synthesis-large-goal.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("s", "research")
	if err != nil {
		t.Fatal(err)
	}
	goalText := strings.Repeat("a", 11*1024*1024)
	if _, err := s.ClaimResearchIntent("s", goalText); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: goalText})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "source", SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "search", Content: "raw"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDelegationView("source", "approved", true); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishGoalAttempt(attempt, "failed"); err != nil {
		t.Fatal(err)
	}
	packet, err := s.BuildSynthesisPacket(t.Context(), "s", attempt)
	if err != nil || len(packet.Instructions) != 1 || !packet.Instructions[0].MatchesOriginalGoal || !packet.Instructions[0].CurrentGoal || packet.Instructions[0].Text != goalText {
		t.Fatalf("matching goal was not preserved once: instructions=%d, err=%v", len(packet.Instructions), err)
	}
}
