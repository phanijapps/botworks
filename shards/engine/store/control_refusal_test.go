package store

import (
	"testing"

	"zbot/zh/domain"
)

func TestControlRefusalIsAtomicAndRecheckedUnderLease(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"receipt", "projection", "intent"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			s, base, args := controlFixture(t)
			ref := ControlRefusalReference{MessageID: base.MessageID, SessionID: base.SessionID, ExecutionID: base.ExecutionID, Agent: base.Agent, AttemptID: base.AttemptID, Tool: "echo"}
			if _, err := s.db.Exec(`CREATE TRIGGER reject_control_refusal BEFORE INSERT ON control_root_refusals_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
				t.Fatal(err)
			}
			if saved, err := s.SaveRootControlRefusalReference(t.Context(), ref, args); err == nil || saved != (ControlRefusalReference{}) {
				t.Fatalf("failed refusal returned a usable identity: %+v %v", saved, err)
			}
			var count int
			if err := s.db.QueryRow(`SELECT COUNT(*) FROM delegation_result_views WHERE message_id=?`, ref.MessageID).Scan(&count); err != nil || count != 0 {
				t.Fatalf("partial refusal persisted: %d %v", count, err)
			}
			if _, err := s.db.Exec(`DROP TRIGGER reject_control_refusal`); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveRootControlRefusal(t.Context(), ref, `{"text":"other"}`); err == nil {
				t.Fatal("accepted mismatched refusal call")
			}
			saved, err := s.SaveRootControlRefusalReference(t.Context(), ref, args)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := s.ExactRootSnapshot(t.Context(), ref.SessionID, ref.ExecutionID, 100, 10000)
			if err != nil || len(snapshot.ControlRefusals) != 1 {
				t.Fatalf("refusal snapshot: %+v %v", snapshot.ControlRefusals, err)
			}
			if saved != snapshot.ControlRefusals[0] {
				t.Fatalf("committed reference differs from snapshot: %+v %+v", saved, snapshot.ControlRefusals[0])
			}
			readers := []domain.Actor{{SessionID: ref.SessionID, ExecutionID: ref.ExecutionID, Agent: "root"}}
			bound := false
			admit := func() error {
				return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{ControlRefusals: snapshot.ControlRefusals}, nil, false, ref.AttemptID, readers, nil, func() error { bound = true; return nil })
			}
			if err = admit(); err != nil || !bound {
				t.Fatalf("valid refusal not admitted: %v", err)
			}
			query := `DELETE FROM control_root_refusals_v1 WHERE message_id='control-result'`
			switch mutation {
			case "projection":
				query = `UPDATE delegation_result_views SET view='changed' WHERE message_id='control-result'`
			case "intent":
				query = `UPDATE messages SET tool_calls=replace(tool_calls,'hello','other') WHERE id='control-intent'`
			}
			if _, err = s.db.Exec(query); err != nil {
				t.Fatal(err)
			}
			bound = false
			if err = admit(); err == nil || bound {
				t.Fatalf("changed refusal admitted (%s): %v", mutation, err)
			}
			if err = s.ClearSession(ref.SessionID); err != nil {
				t.Fatal(err)
			}
			if err = s.db.QueryRow(`SELECT COUNT(*) FROM control_root_refusals_v1`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("clear retained refusals: %d %v", count, err)
			}
		})
	}
}
