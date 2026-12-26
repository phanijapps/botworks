package store

import "testing"

func TestMCPRefusalProofAndCleanup(t *testing.T) {
	for _, child := range []bool{false, true} {
		for _, mutation := range []string{"view", "receipt", "arguments", "child audit", "clear"} {
			if !child && mutation == "child audit" {
				continue
			}
			t.Run(map[bool]string{false: "root", true: "child"}[child]+"/"+mutation, func(t *testing.T) {
				t.Parallel()
				s, root, ref := rootMCPFixture(t)
				execution, agent := root, "root"
				if child {
					var err error
					execution, err = s.CreateAuditedChildExecution("research", root, "worker", root, ref.AttemptID)
					if err != nil {
						t.Fatal(err)
					}
					agent = "worker"
				}
				intent := Message{ID: "refusal-intent", SessionID: "research", ExecutionID: execution, Agent: agent, Role: "assistant", ToolCalls: `[{"id":"call","function":{"name":"mcp_search","arguments":"{}"}}]`}
				if _, err := s.AppendToolIntent(intent, ref.AttemptID); err != nil {
					t.Fatal(err)
				}
				msg, err := s.Append(Message{ID: "refusal", SessionID: "research", ExecutionID: execution, Agent: agent, Role: "tool", ToolName: "mcp_search", ToolCallID: "call", Content: MCPRefusal})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = s.db.Exec(`CREATE TRIGGER reject_mcp_refusal BEFORE INSERT ON mcp_refusals_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
					t.Fatal(err)
				}
				if err = s.SaveMCPRefusal(t.Context(), "refusal", "research", root, execution, agent, ref.AttemptID, "mcp_search", `{}`); err == nil {
					t.Fatal("accepted failed receipt")
				}
				if _, found, err := s.DelegationView("refusal"); err != nil || found {
					t.Fatalf("partial view committed: %t %v", found, err)
				}
				if _, err = s.db.Exec(`DROP TRIGGER reject_mcp_refusal`); err != nil {
					t.Fatal(err)
				}
				if err = s.SaveMCPRefusal(t.Context(), "refusal", "research", root, execution, agent, ref.AttemptID, "mcp_search", `{}`); err != nil {
					t.Fatal(err)
				}
				if valid, err := validMCPRefusal(t.Context(), s.db, "research", root, "refusal", msg.Seq); err != nil || !valid {
					t.Fatalf("valid receipt rejected: %t %v", valid, err)
				}
				queries := map[string]string{
					"view":        `UPDATE delegation_result_views SET view='changed' WHERE message_id='refusal'`,
					"receipt":     `DELETE FROM mcp_refusals_v1 WHERE message_id='refusal'`,
					"arguments":   `UPDATE messages SET tool_calls=REPLACE(tool_calls, '{}', '{"changed":true}') WHERE id='refusal-intent'`,
					"child audit": `DELETE FROM guarded_child_mcp_audits_v1 WHERE execution_id=(SELECT execution_id FROM mcp_refusals_v1 WHERE message_id='refusal')`,
				}
				if mutation == "clear" {
					if err = s.ClearSession("research"); err != nil {
						t.Fatal(err)
					}
					var count int
					if err = s.db.QueryRow(`SELECT COUNT(*) FROM mcp_refusals_v1 WHERE session_id='research'`).Scan(&count); err != nil || count != 0 {
						t.Fatalf("clear left receipts: %d %v", count, err)
					}
				} else if _, err = s.db.Exec(queries[mutation]); err != nil {
					t.Fatal(err)
				}
				if valid, err := validMCPRefusal(t.Context(), s.db, "research", root, "refusal", msg.Seq); err != nil || valid {
					t.Fatalf("%s trusted: %t %v", mutation, valid, err)
				}
			})
		}
	}
}
