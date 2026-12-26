package store

import (
	"errors"
	"testing"
	"time"
)

func TestSynthesisSourceAdmissionAndAtomicCommit(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"view", "receipt", "call", "guard"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			s, root, fixture := rootMCPFixture(t)
			args := `{"url":"https://example.invalid/"}`
			appendNativeFetchIntent(t, s, root, args)
			if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call", Content: "raw"}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveRootNativeFetch(t.Context(), "fetch", "research", root, "root", fixture.AttemptID, args, "approved", false, time.Now(), true); err != nil {
				t.Fatal(err)
			}
			if err := s.FinishGoalAttempt(fixture.AttemptID, "failed"); err != nil {
				t.Fatal(err)
			}
			packet, err := s.BuildSynthesisPacket(t.Context(), "research", fixture.AttemptID)
			if err != nil || len(packet.Evidence) != 1 || packet.Evidence[0].NativeRef == nil {
				t.Fatalf("source receipt missing: %+v %v", packet.Evidence, err)
			}
			called := false
			if err := s.WithSynthesisSourceAdmission(t.Context(), "research", packet.Evidence, func() error { called = true; return nil }); err != nil || !called {
				t.Fatalf("source admission: %v", err)
			}
			id, err := s.CreateSynthesisExecution("research", root, fixture.AttemptID)
			if err != nil {
				t.Fatal(err)
			}
			query := `UPDATE delegation_result_views SET view='changed' WHERE message_id='fetch'`
			switch mutation {
			case "receipt":
				query = `DELETE FROM native_fetch_history_v1 WHERE message_id='fetch'`
			case "call":
				query = `UPDATE messages SET tool_calls=replace(tool_calls,'example.invalid','changed.invalid') WHERE execution_id=? AND role='assistant' AND tool_calls IS NOT NULL`
			case "guard":
				query = ""
			}
			if query != "" {
				if mutation == "call" {
					_, err = s.db.Exec(query, root)
				} else {
					_, err = s.db.Exec(query)
				}
				if err != nil {
					t.Fatal(err)
				}
				called = false
				if err = s.WithSynthesisSourceAdmission(t.Context(), "research", packet.Evidence, func() error { called = true; return nil }); err == nil || called {
					t.Fatalf("changed %s admitted", mutation)
				}
			}
			guard := func(prepare, commit func() error) error {
				if err := prepare(); err != nil {
					return err
				}
				if mutation == "guard" {
					return errors.New("ward changed")
				}
				return commit()
			}
			message := Message{ID: "answer", SessionID: "research", ExecutionID: id, Role: "assistant", Content: "answer"}
			event := Event{ID: "terminal", SessionID: "research", ExecutionID: id, Kind: "session", Payload: `{}`}
			if err = s.CommitSynthesisWithSources(t.Context(), message, event, 0, 0, packet.Evidence, guard); err == nil {
				t.Fatalf("changed %s committed", mutation)
			}
			var count int
			if err = s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE id='answer'`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("partial result persisted: %d %v", count, err)
			}
		})
	}
}

func TestSynthesisSourceExpiryAtBindAndCommit(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"bind", "commit"} {
		t.Run(phase, func(t *testing.T) {
			t.Parallel()
			s, root, fixture := rootMCPFixture(t)
			args := `{"url":"https://example.invalid/"}`
			appendNativeFetchIntent(t, s, root, args)
			if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call", Content: "raw"}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveRootNativeFetch(t.Context(), "fetch", "research", root, "root", fixture.AttemptID, args, "approved", false, time.Now(), true); err != nil {
				t.Fatal(err)
			}
			if err := s.FinishGoalAttempt(fixture.AttemptID, "failed"); err != nil {
				t.Fatal(err)
			}
			packet, err := s.BuildSynthesisPacket(t.Context(), "research", fixture.AttemptID)
			if err != nil || len(packet.Evidence) != 1 {
				t.Fatalf("packet: %v", err)
			}
			if phase == "bind" {
				err = s.WithSynthesisSourceAdmission(t.Context(), "research", packet.Evidence, func() error { packet.Evidence[0].FetchedAt = time.Now().Add(-SourceReuseTTL); return nil })
				if err == nil {
					t.Fatal("expired source bound")
				}
				return
			}
			id, err := s.CreateSynthesisExecution("research", root, fixture.AttemptID)
			if err != nil {
				t.Fatal(err)
			}
			message := Message{ID: "answer", SessionID: "research", ExecutionID: id, Role: "assistant", Content: "answer"}
			event := Event{ID: "terminal", SessionID: "research", ExecutionID: id, Kind: "session", Payload: `{}`}
			err = s.CommitSynthesisWithSources(t.Context(), message, event, 0, 0, packet.Evidence, func(prepare, commit func() error) error {
				if err := prepare(); err != nil {
					return err
				}
				packet.Evidence[0].FetchedAt = time.Now().Add(-SourceReuseTTL)
				return commit()
			})
			if err == nil {
				t.Fatal("expired source committed")
			}
			var count int
			if err = s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE id='answer'`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("expired answer persisted: %d %v", count, err)
			}
		})
	}
}
