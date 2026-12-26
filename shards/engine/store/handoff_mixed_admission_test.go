package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestHandoffManifestMixedSourceLease(t *testing.T) {
	for _, mutation := range []string{"none", "mcp view", "mcp identity", "native view", "ward view", "ward change", "feed visibility", "feed post", "recipient ancestry", "source ancestry", "manifest", "omit mcp", "omit native", "omit ward", "omit feed", "omit child control"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			s, root, mcp := rootMCPFixture(t)
			mcpRef, err := s.SaveRootMCPHistory(t.Context(), mcp, "mcp evidence")
			if err != nil {
				t.Fatal(err)
			}
			author, err := s.CreateAuditedChildExecution("research", root, "author", root, mcp.AttemptID)
			if err != nil {
				t.Fatal(err)
			}
			recipient, err := s.CreateAuditedChildExecution("research", root, "worker", root, mcp.AttemptID)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.SetSessionWard("research", "notes"); err != nil {
				t.Fatal(err)
			}
			wardIdentity := domain.WardSourceIdentity{Ward: "notes", Token: strings.Repeat("a", 64), Policy: strings.Repeat("b", 64)}
			args := `{"url":"https://example.invalid"}`
			appendNativeFetchIntent(t, s, root, args)
			if _, err = s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "karta_fetch_url", ToolCallID: "fetch-call"}); err != nil {
				t.Fatal(err)
			}
			if _, err = s.SaveRootNativeFetchReference(t.Context(), "fetch", "research", root, "root", mcp.AttemptID, args, "native evidence", false, time.Now(), true, wardIdentity, passNativeWardGuard); err != nil {
				t.Fatal(err)
			}
			nativeRefs, err := readNativeFetchSnapshot(t.Context(), s, root)
			if err != nil || len(nativeRefs) != 1 {
				t.Fatalf("native snapshot: %+v %v", nativeRefs, err)
			}
			readArgs := `{"path":"file.md"}`
			calls, err := json.Marshal([]any{map[string]any{"id": "read-call", "function": map[string]string{"name": "read", "arguments": readArgs}}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "read-intent", SessionID: "research", ExecutionID: root, Role: "assistant", Agent: "root", ToolCalls: string(calls)}); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "read-result", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "read", ToolCallID: "read-call"}); err != nil {
				t.Fatal(err)
			}
			guard := func(prepare, commit func() error) error {
				if err := prepare(); err != nil {
					return err
				}
				return commit()
			}
			ward := WardReadHistoryReference{MessageID: "read-result", SessionID: "research", RootID: root, ExecutionID: root, Agent: "root", AttemptID: mcp.AttemptID, Ward: wardIdentity}
			wardRef, err := s.SaveWardReadHistory(t.Context(), ward, readArgs, "ward evidence", guard)
			if err != nil {
				t.Fatal(err)
			}
			controlArgs := `{"text":"child evidence"}`
			controlCalls, err := json.Marshal([]any{map[string]any{"id": "control-call", "function": map[string]string{"name": "echo", "arguments": controlArgs}}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "control-intent", SessionID: "research", ExecutionID: author, Role: "assistant", Agent: "author", ToolCalls: string(controlCalls)}); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "control-result", SessionID: "research", ExecutionID: author, Role: "tool", Agent: "author", ToolName: "echo", ToolCallID: "control-call"}); err != nil {
				t.Fatal(err)
			}
			controlRef, err := s.SaveChildControlHistory(t.Context(), root, ControlHistoryReference{MessageID: "control-result", SessionID: "research", ExecutionID: author, Agent: "author", SourceNamed: true, AttemptID: mcp.AttemptID, Class: "builtin.echo.v1"}, controlArgs, "child evidence")
			if err != nil {
				t.Fatal(err)
			}
			childControl := ChildControlHistoryReference{Reference: controlRef, RootExecutionID: root, Origins: []FeedOriginActor{{ExecutionID: author, ParentID: root, Agent: "author", Depth: 1}}}
			writer := s.SessionStateOf().Writer(nil)
			authorActor := domain.Actor{SessionID: "research", ExecutionID: author, Agent: "author"}
			rootActor := domain.Actor{SessionID: "research", ExecutionID: root, Agent: "root", Orchestrator: true}
			workerActor := domain.Actor{SessionID: "research", ExecutionID: recipient, Agent: "worker"}
			if _, err = writer.Post(t.Context(), authorActor, domain.PostRequest{Claim: "feed evidence"}); err != nil {
				t.Fatal(err)
			}
			if err = writer.GrantFollow(t.Context(), authorActor, recipient); err != nil {
				t.Fatal(err)
			}
			page, err := writer.ReadFeed(t.Context(), rootActor, author, "", 10)
			if err != nil {
				t.Fatal(err)
			}
			pageJSON, err := json.Marshal(page)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "feed-result", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "karta_read_feed", Content: string(pageJSON)}); err != nil {
				t.Fatal(err)
			}
			feedRef, err := s.SaveFeedHistoryReference(t.Context(), rootActor, "feed-result", author, string(pageJSON))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "result", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "delegate_worker", ToolCallID: "call", Content: "complete"}); err != nil {
				t.Fatal(err)
			}
			payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": recipient, "call_id": "call"}})
			if err != nil {
				t.Fatal(err)
			}
			if err = s.AppendEvent(Event{ID: "start", SessionID: "research", ExecutionID: recipient, Kind: "delegation_started", Payload: string(payload)}); err != nil {
				t.Fatal(err)
			}
			completion := Event{ID: "done", SessionID: "research", ExecutionID: recipient, Kind: "delegation_completed", Payload: string(payload)}
			sources := HandoffEvidenceSources{SessionID: "research", RootID: root, NativeRoots: nativeRefs, MCPRoots: []MCPHistoryReference{mcpRef}, ChildControls: []ChildControlHistoryReference{childControl}, WardReads: []WardReadOccurrence{{Reference: wardRef}}, Feeds: []FeedHistoryReference{feedRef}, Readers: []domain.Actor{rootActor}}
			views, err := s.SnapshotHandoffEvidence(t.Context(), sources)
			if err != nil || len(views) != 5 {
				t.Fatalf("mixed evidence: %+v %v", views, err)
			}
			if err = s.SaveExactDelegationWithEvidence("result", "research", root, recipient, "compact", "complete", true, completion, HandoffEvidenceManifest{Sources: sources, Views: views}); err != nil {
				t.Fatal(err)
			}
			ref, _, err := s.SnapshotHandoffManifest(t.Context(), "research", root, "result")
			if err != nil {
				t.Fatal(err)
			}
			feeds, mcps := []FeedHistoryReference{feedRef}, []MCPHistoryReference{mcpRef}
			native := NativeSourceHistory{Delegations: []ExactDelegationReference{ref.Delegation}, HandoffManifests: []HandoffManifestReference{ref}, Roots: nativeRefs, ChildControls: []ChildControlHistoryReference{childControl}, WardReads: []WardReadHistoryReference{wardRef}}
			query := map[string]string{
				"mcp view":           `UPDATE delegation_result_views SET view='changed' WHERE message_id='mcp-result'`,
				"mcp identity":       `UPDATE mcp_root_history_v3 SET generation='changed' WHERE message_id='mcp-result'`,
				"native view":        `UPDATE delegation_result_views SET view='changed' WHERE message_id='fetch'`,
				"ward view":          `UPDATE delegation_result_views SET view='changed' WHERE message_id='read-result'`,
				"feed visibility":    `DELETE FROM follows WHERE session_id='research' AND follower_execution_id=? AND feed=?`,
				"feed post":          `UPDATE posts SET body='{"claim":"changed"}' WHERE session_id='research'`,
				"recipient ancestry": `UPDATE executions SET parent_id=NULL WHERE id=?`,
				"source ancestry":    `DELETE FROM guarded_child_control_audits_v1 WHERE execution_id=?`,
				"manifest":           `UPDATE delegation_evidence_presence_v1 SET digest='changed' WHERE message_id='result'`,
			}[mutation]
			if query != "" {
				switch mutation {
				case "feed visibility":
					_, err = s.db.Exec(query, recipient, author)
				case "recipient ancestry":
					_, err = s.db.Exec(query, recipient)
				case "source ancestry":
					_, err = s.db.Exec(query, author)
				default:
					_, err = s.db.Exec(query)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if mutation == "ward change" {
				if err = s.SetSessionWard("research", "different"); err != nil {
					t.Fatal(err)
				}
			}
			switch mutation {
			case "omit mcp":
				mcps = nil
			case "omit native":
				native.Roots = nil
			case "omit ward":
				native.WardReads = nil
			case "omit feed":
				feeds = nil
			case "omit child control":
				native.ChildControls = nil
			}
			bound := false
			err = s.WithNativeSourceHistoryAdmission(t.Context(), feeds, mcps, nil, native, nil, false, mcp.AttemptID, []domain.Actor{rootActor, workerActor}, nil, func() error { bound = true; return nil })
			if (err == nil && bound) != (mutation == "none") {
				t.Fatalf("mutation %s: bound=%v error=%v", mutation, bound, err)
			}
		})
	}
}
