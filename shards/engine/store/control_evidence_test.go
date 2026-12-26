package store

import "testing"

func TestSnapshotControlEvidenceChecksRootAndChild(t *testing.T) {
	t.Parallel()
	t.Run("root", func(t *testing.T) {
		t.Parallel()
		s, ref, args := controlFixture(t)
		saved, err := s.SaveRootControlHistory(t.Context(), ref, args, "hello")
		if err != nil {
			t.Fatal(err)
		}
		read := func(roots []ControlHistoryReference) error {
			views, err := s.SnapshotControlEvidence(t.Context(), ref.SessionID, ref.ExecutionID, roots, nil)
			if err == nil && (len(views) != 1 || views[0].MessageID != ref.MessageID || views[0].Text != "hello") {
				t.Fatalf("unexpected evidence: %+v", views)
			}
			return err
		}
		if err := read([]ControlHistoryReference{saved}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SnapshotControlEvidence(t.Context(), ref.SessionID, ref.ExecutionID, []ControlHistoryReference{saved, saved}, nil); err == nil {
			t.Fatal("accepted duplicate evidence")
		}
		if _, err := s.db.Exec(`UPDATE messages SET tool_calls=replace(tool_calls,'hello','other') WHERE id='control-intent'`); err != nil {
			t.Fatal(err)
		}
		if err := read([]ControlHistoryReference{saved}); err == nil {
			t.Fatal("accepted a changed call")
		}
	})
	t.Run("child", func(t *testing.T) {
		t.Parallel()
		s, root, ref, args := childControlFixture(t)
		if _, err := s.SaveChildControlHistory(t.Context(), root, ref, args, "hello"); err != nil {
			t.Fatal(err)
		}
		snapshot, err := s.ExactRootSnapshotWithNative(t.Context(), ref.SessionID, root, 100, 10000)
		if err != nil || len(snapshot.ChildControls) != 1 {
			t.Fatalf("child snapshot: %v", err)
		}
		read := func(rootID string) ([]ControlEvidence, error) {
			return s.SnapshotControlEvidence(t.Context(), ref.SessionID, rootID, nil, snapshot.ChildControls)
		}
		views, err := read(root)
		if err != nil || len(views) != 1 || views[0].Text != "hello" {
			t.Fatalf("child evidence: %+v %v", views, err)
		}
		if _, err = read("different-root"); err == nil {
			t.Fatal("accepted a different root")
		}
		if _, err = s.db.Exec(`DELETE FROM guarded_child_control_audits_v1 WHERE execution_id=?`, ref.ExecutionID); err != nil {
			t.Fatal(err)
		}
		if _, err = read(root); err == nil {
			t.Fatal("accepted a changed source chain")
		}
	})
}
