package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestExactDelegationProjectionIsOccurrenceBoundAndAtomic(t *testing.T) {
	for _, tc := range []struct {
		name       string
		child      string
		exact      string
		completion string
		valid      bool
	}{
		{"valid", "child", "complete approved write-up with citation", "event", true},
		{"wrong child", "other", "complete approved write-up with citation", "event", false},
		{"forged sibling completion", "forged", "complete approved write-up with citation", "event", false},
		{"changed result", "child", "different", "event", false},
		{"invalid utf8", "child", string([]byte{0xff}), "event", false},
		{"duplicate event", "child", "complete approved write-up with citation", "duplicate", false},
		{"compact guard failure", "child", "complete approved write-up with citation", "event", false},
		{"presence marker failure", "child", "complete approved write-up with citation", "event", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := Open(filepath.Join(t.TempDir(), "db"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close() }()
			root, err := s.EnsureSession("s", "research")
			if err != nil {
				t.Fatal(err)
			}
			child, err := s.CreateChildExecution("s", root, "worker")
			if err != nil {
				t.Fatal(err)
			}
			other, err := s.CreateChildExecution("s", root, "other")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Append(Message{ID: "result", SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "delegate_worker", ToolCallID: "call-1", Content: "complete approved write-up with citation"}); err != nil {
				t.Fatal(err)
			}
			for _, started := range []struct{ id, execution, call string }{{"start-1", child, "call-1"}, {"start-2", other, "call-2"}} {
				payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": started.execution, "call_id": started.call}})
				if err != nil {
					t.Fatal(err)
				}
				if err := s.AppendEvent(Event{ID: started.id, SessionID: "s", ExecutionID: started.execution, Kind: "delegation_started", Payload: string(payload)}); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.AppendEvent(Event{ID: "duplicate", SessionID: "s", Kind: "session", Payload: `{}`}); err != nil {
				t.Fatal(err)
			}
			selected := child
			if tc.child == "other" || tc.child == "forged" {
				selected = other
			}
			// The completion identifies the real child; a sibling must not be
			// substituted for the result's recorded completion.
			completionChild := child
			if tc.child == "forged" {
				completionChild = other
			}
			completionPayload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": completionChild, "call_id": "call-1"}})
			if err != nil {
				t.Fatal(err)
			}
			completion := Event{ID: tc.completion, SessionID: "s", ExecutionID: completionChild, Kind: "delegation_completed", Payload: string(completionPayload)}
			if tc.name == "compact guard failure" {
				if _, err := s.db.Exec(`CREATE TRIGGER reject_compact_guard BEFORE INSERT ON delegation_exact_compact_guard_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "presence marker failure" {
				if _, err := s.db.Exec(`CREATE TRIGGER reject_presence BEFORE INSERT ON delegation_exact_presence_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
					t.Fatal(err)
				}
			}
			err = s.SaveExactDelegationHandoff("result", "s", root, selected, "compact receipt", tc.exact, true, completion)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
			var count int
			if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM delegation_result_views WHERE message_id='result')+(SELECT COUNT(*) FROM delegation_exact_views_v1 WHERE message_id='result')`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if tc.valid && count != 2 || !tc.valid && count != 0 {
				t.Fatalf("partial approval persisted: %d", count)
			}
			if tc.name == "compact guard failure" || tc.name == "presence marker failure" {
				if err := s.db.QueryRow(`SELECT COUNT(*) FROM timeline_events WHERE id='event'`).Scan(&count); err != nil || count != 0 {
					t.Fatalf("completion persisted without compact guard: %d %v", count, err)
				}
			}
			if tc.valid {
				var full, digest, compact string
				if err := s.db.QueryRow(`SELECT e.view,e.digest,v.view FROM delegation_exact_views_v1 e JOIN delegation_result_views v ON v.message_id=e.message_id WHERE e.message_id='result'`).Scan(&full, &digest, &compact); err != nil || full != tc.exact || len(digest) != 64 || strings.Contains(compact, "citation") {
					t.Fatalf("exact/compact projections incorrect: %q %q %v", full, compact, err)
				}
			}
		})
	}
}
