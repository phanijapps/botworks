package store

import (
	"errors"
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestNativeSourceWardGuardRollsBackPreparedWrites(t *testing.T) {
	for _, childSource := range []bool{false, true} {
		t.Run(map[bool]string{false: "root", true: "child"}[childSource], func(t *testing.T) {
			t.Parallel()
			var s *Store
			var root, execution, agent, attempt, args string
			if childSource {
				var child MCPHistoryReference
				s, root, child, args = childNativeFetchFixture(t)
				execution, agent, attempt = child.ExecutionID, child.Agent, child.AttemptID
			} else {
				var ref MCPHistoryReference
				s, root, ref = rootMCPFixture(t)
				execution, agent, attempt, args = root, "root", ref.AttemptID, `{}`
				appendNativeFetchIntent(t, s, root, args)
				if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Agent: agent, Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call"}); err != nil {
					t.Fatal(err)
				}
			}
			denied := errors.New("ward policy changed after preparation")
			guard := func(prepare func() error) error {
				if err := prepare(); err != nil {
					return err
				}
				return denied
			}
			var err error
			if childSource {
				_, err = s.SaveChildNativeFetchReference(t.Context(), "fetch", "research", root, execution, agent, attempt, args, "source", time.Now(), true, domain.UnhostedWardSourceIdentity(), guard)
			} else {
				_, err = s.SaveRootNativeFetchReference(t.Context(), "fetch", "research", root, agent, attempt, args, "source", false, time.Now(), true, domain.UnhostedWardSourceIdentity(), guard)
			}
			if !errors.Is(err, denied) {
				t.Fatalf("changed ward not rejected: %v", err)
			}
			var count int
			if err = s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM delegation_result_views WHERE message_id='fetch')+(SELECT COUNT(*) FROM source_reuse_metadata WHERE message_id='fetch')+(SELECT COUNT(*) FROM native_fetch_ward_v1 WHERE message_id='fetch')+(SELECT COUNT(*) FROM native_fetch_history_v1 WHERE message_id='fetch')+(SELECT COUNT(*) FROM guarded_child_native_fetch_v1 WHERE message_id='fetch')`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("failed guard left partial source state: count=%d err=%v", count, err)
			}
		})
	}
}

func TestNativeSourceGuardCannotHidePreparationFailure(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"failure", "twice"} {
		t.Run(mode, func(t *testing.T) {
			s, root, ref := rootMCPFixture(t)
			appendNativeFetchIntent(t, s, root, `{}`)
			if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call"}); err != nil {
				t.Fatal(err)
			}
			guard := func(prepare func() error) error {
				_ = prepare()
				if mode == "twice" {
					_ = prepare()
				}
				return nil
			}
			args := `{}`
			if mode == "failure" {
				args = `{"different":true}`
			}
			if _, err := s.SaveRootNativeFetchReference(t.Context(), "fetch", "research", root, "root", ref.AttemptID, args, "source", false, time.Now(), true, domain.UnhostedWardSourceIdentity(), guard); err == nil {
				t.Fatal("guard hid an invalid prepare")
			}
			var count int
			if err := s.db.QueryRow(`SELECT COUNT(*) FROM delegation_result_views WHERE message_id='fetch'`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("invalid guard committed source: %d %v", count, err)
			}
		})
	}
}

func TestNativeSourceRejectsChangedSessionWard(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	appendNativeFetchIntent(t, s, root, `{}`)
	if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionWard("research", "different-ward"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveRootNativeFetchReference(t.Context(), "fetch", "research", root, "root", ref.AttemptID, `{}`, "source", false, time.Now(), true, domain.UnhostedWardSourceIdentity(), passNativeWardGuard); err == nil {
		t.Fatal("unhosted source was committed in a ward-bound session")
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM delegation_result_views WHERE message_id='fetch'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("ward mismatch left a projection: %d %v", count, err)
	}
}
