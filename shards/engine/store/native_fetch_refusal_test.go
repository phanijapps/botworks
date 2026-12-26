package store

import "testing"

func TestNativeFetchRefusalRequiresDurableProof(t *testing.T) {
	for _, childSource := range []bool{false, true} {
		for _, mutation := range []string{"view", "receipt", "child marker"} {
			if !childSource && mutation == "child marker" {
				continue
			}
			t.Run(map[bool]string{false: "root", true: "child"}[childSource]+"/"+mutation, func(t *testing.T) {
				t.Parallel()
				var s *Store
				var root, execution, agent, attempt string
				if childSource {
					var child MCPHistoryReference
					s, root, child, _ = childNativeFetchFixture(t)
					execution, agent, attempt = child.ExecutionID, child.Agent, child.AttemptID
				} else {
					var ref MCPHistoryReference
					s, root, ref = rootMCPFixture(t)
					execution, agent, attempt = root, "root", ref.AttemptID
					appendNativeFetchIntent(t, s, root, `{}`)
					if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Agent: agent, Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call", Content: "legacy raw source"}); err != nil {
						t.Fatal(err)
					}
				}
				snapshot, err := s.ExactRootSnapshotWithNative(t.Context(), "research", root, 100, 4096)
				if err != nil {
					t.Fatal(err)
				}
				first := snapshot.FirstUnrecordedNativeSeq
				if childSource {
					first = snapshot.ChildNativeCoverage.FirstUnrecordedSeq
				}
				if first <= 0 {
					t.Fatal("legacy fetch without a receipt was treated as denied")
				}
				if err = s.SaveNativeFetchRefusal(t.Context(), "fetch", "research", root, execution, agent, attempt); err != nil {
					t.Fatal(err)
				}
				var seq int64
				if err = s.db.QueryRow(`SELECT seq FROM messages WHERE id='fetch'`).Scan(&seq); err != nil {
					t.Fatal(err)
				}
				if valid, err := validNativeFetchRefusal(t.Context(), s.db, "research", root, "fetch", seq); err != nil || !valid {
					t.Fatalf("valid fixed refusal not recognized: %t %v", valid, err)
				}
				snapshot, err = s.ExactRootSnapshotWithNative(t.Context(), "research", root, 100, 4096)
				if err != nil || snapshot.FirstUnrecordedNativeSeq != 0 || snapshot.ChildNativeCoverage.FirstUnrecordedSeq != 0 {
					t.Fatalf("marked refusal not recognized: %+v %v", snapshot, err)
				}
				query := `UPDATE delegation_result_views SET view='changed' WHERE message_id='fetch'`
				if mutation == "receipt" {
					query = `DELETE FROM native_fetch_refusals_v1 WHERE message_id='fetch'`
				}
				if mutation == "child marker" {
					query = `DELETE FROM guarded_child_native_audits_v1 WHERE execution_id=(SELECT execution_id FROM native_fetch_refusals_v1 WHERE message_id='fetch')`
				}
				if _, err = s.db.Exec(query); err != nil {
					t.Fatal(err)
				}
				if valid, err := validNativeFetchRefusal(t.Context(), s.db, "research", root, "fetch", seq); err != nil || valid {
					t.Fatalf("%s fixed refusal remained trusted: %t %v", mutation, valid, err)
				}
			})
		}
	}
}
