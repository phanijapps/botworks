package eino

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func TestNestedHandoffRechecksParentChain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	snapshot := func() registry.Snapshot {
		return registry.Snapshot{Agents: map[string]registry.AgentSpec{"planner": {Name: "planner", MaxDepth: 3}}}
	}
	a := newADKDelegating(t, noUsageGenerator{}, snapshot)
	a.depthCap = 3
	root, err := a.st.EnsureSession("nested-handoff", "research")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := a.st.CreateChildExecution("nested-handoff", root, "planner")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.st.CreateChildExecution("nested-handoff", parent, "researcher")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Append(store.Message{ID: "nested-result", SessionID: "nested-handoff", ExecutionID: parent, Role: "tool", ToolName: "delegate_researcher", ToolCallID: "call", Content: "complete"}); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": child, "call_id": "call"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.st.AppendEvent(store.Event{ID: "start", SessionID: "nested-handoff", ExecutionID: child, Kind: "delegation_started", Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
	completion := store.Event{ID: "done", SessionID: "nested-handoff", ExecutionID: child, Kind: "delegation_completed", Payload: string(payload)}
	if err = a.st.SaveExactDelegationHandoff("nested-result", "nested-handoff", parent, child, "receipt", "complete", true, completion); err != nil {
		t.Fatal(err)
	}
	p := &historyPolicy{root: domain.Actor{SessionID: "nested-handoff", ExecutionID: root, Agent: "root", Orchestrator: true}}
	in := runInput{sessionID: "nested-handoff", execID: parent, isChild: true, historyPolicy: p, historyActors: []historyActor{{name: "planner", executionID: parent, parentID: root, depth: 1}}}
	if err = a.trackDelegation(ctx, in, "nested-result"); err != nil {
		t.Fatal(err)
	}
	bound := false
	admit := func() error { return a.admitHistoryHooks(ctx, p, nil, func() { bound = true }) }
	if err = admit(); err != nil || !bound {
		t.Fatalf("valid nested handoff rejected: %v", err)
	}
	db, err := sql.Open("sqlite", a.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err = db.Exec(`UPDATE executions SET parent_id=NULL WHERE id=?`, parent); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = admit(); err == nil || bound {
		t.Fatal("nested handoff with changed parent was admitted")
	}
}

func TestApprovedRootHandoffRegistersBeforeNextAdmission(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := newADKDelegating(t, noUsageGenerator{}, agentSnap)
	root, err := a.st.EnsureSession("handoff-admission", "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.st.CreateChildExecution("handoff-admission", root, "researcher")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Append(store.Message{ID: "handoff", SessionID: "handoff-admission", ExecutionID: root, Role: "tool", ToolName: "delegate_researcher", ToolCallID: "call", Content: "full child answer"}); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": child, "call_id": "call"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.st.AppendEvent(store.Event{ID: "start", SessionID: "handoff-admission", ExecutionID: child, Kind: "delegation_started", Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
	p := &historyPolicy{root: domain.Actor{SessionID: "handoff-admission", ExecutionID: root, Agent: "root", Orchestrator: true}}
	in := runInput{sessionID: "handoff-admission", execID: root, historyPolicy: p}
	meta := &domain.DelegationResult{Completion: &domain.DelegationPayload{ExecutionID: child, CallID: "call", ChildAgent: "researcher"}}
	if got := a.approveDelegation(ctx, make(chan domain.TimelineEvent, 2), in, meta, domain.DelegationHandoff{}, "handoff", "receipt", "full child answer"); got != "receipt" {
		t.Fatalf("approval returned %q", got)
	}
	manifestRef, candidate, err := a.st.SnapshotHandoffManifest(ctx, in.sessionID, root, "handoff")
	if err != nil || manifestRef.Delegation.ChildID != child || candidate.Sources.RootID != root {
		t.Fatalf("candidate manifest was not saved with handoff: %+v %+v %v", manifestRef, candidate, err)
	}
	db, err := sql.Open("sqlite", a.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err = db.Exec(`UPDATE delegation_exact_views_v1 SET view='tampered' WHERE message_id='handoff'`); err != nil {
		t.Fatal(err)
	}
	bound := false
	if err = a.admitHistoryHooks(ctx, p, nil, func() { bound = true }); err == nil || bound {
		t.Fatal("changed handoff passed next admission")
	}
}

func TestHandoffCandidateCapturesSourceAndFallsBack(t *testing.T) {
	for _, mode := range []string{"valid", "changed source", "candidate too large", "manifest save failure"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			a := newADKDelegating(t, noUsageGenerator{}, agentSnap)
			sid := "candidate-" + mode
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			goal, err := a.st.Append(store.Message{ID: "goal", SessionID: sid, ExecutionID: root, Role: "user", Content: "goal"})
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := a.st.BeginGoalAttempt(sid, root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
			if err != nil {
				t.Fatal(err)
			}
			args := `{"text":"source"}`
			calls, err := json.Marshal([]any{map[string]any{"id": "source-call", "function": map[string]string{"name": "echo", "arguments": args}}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.Append(store.Message{ID: "source-intent", SessionID: sid, ExecutionID: root, Role: "assistant", ToolCalls: string(calls)}); err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.Append(store.Message{ID: "source", SessionID: sid, ExecutionID: root, Agent: "root", Role: "tool", ToolName: "echo", ToolCallID: "source-call", Content: "source"}); err != nil {
				t.Fatal(err)
			}
			control, err := a.st.SaveRootControlHistory(ctx, store.ControlHistoryReference{MessageID: "source", SessionID: sid, ExecutionID: root, Agent: "root", AttemptID: attempt, Class: "builtin.echo.v1"}, args, "source")
			if err != nil {
				t.Fatal(err)
			}
			child, err := a.st.CreateChildExecution(sid, root, "researcher")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.Append(store.Message{ID: "handoff", SessionID: sid, ExecutionID: root, Role: "tool", ToolName: "delegate_researcher", ToolCallID: "call", Content: "full answer"}); err != nil {
				t.Fatal(err)
			}
			payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": child, "call_id": "call"}})
			if err != nil {
				t.Fatal(err)
			}
			if err = a.st.AppendEvent(store.Event{ID: "start", SessionID: sid, ExecutionID: child, Kind: "delegation_started", Payload: string(payload)}); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", a.st.Path())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			if mode == "changed source" {
				if _, err = db.Exec(`UPDATE delegation_result_views SET view='change' WHERE message_id='source'`); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "manifest save failure" {
				if _, err = db.Exec(`CREATE TRIGGER reject_candidate BEFORE INSERT ON delegation_evidence_manifests_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "candidate too large" {
				control.Bytes = handoffCandidateMaxBytes + 1
			}
			p := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}, controlRoots: map[string]store.ControlHistoryReference{"source": control}}
			in := runInput{sessionID: sid, execID: root, historyPolicy: p}
			meta := &domain.DelegationResult{Completion: &domain.DelegationPayload{ExecutionID: child, CallID: "call", ChildAgent: "researcher"}}
			if got := a.approveDelegation(ctx, make(chan domain.TimelineEvent, 2), in, meta, domain.DelegationHandoff{}, "handoff", "receipt", "full answer"); got != "receipt" {
				t.Fatalf("handoff failed: %q", got)
			}
			_, candidate, err := a.st.SnapshotHandoffManifest(ctx, sid, root, "handoff")
			if mode == "valid" {
				if err != nil || len(candidate.Sources.Controls) != 1 || candidate.Sources.Controls[0] != control || len(candidate.Views) != 1 || candidate.Views[0].Text != "source" {
					t.Fatalf("missing source candidate: %+v %v", candidate, err)
				}
			} else if err == nil {
				t.Fatalf("unexpected candidate after %s", mode)
			}
			if _, exact, err := a.st.SnapshotExactDelegation(ctx, sid, root, "handoff"); err != nil || exact != "full answer" {
				t.Fatalf("compact fallback lost exact handoff: %q %v", exact, err)
			}
		})
	}
}

func TestDelegationStoresExactApprovedWriteupInBothLoops(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			sid := "exact-delegation-" + loop
			body := strings.Repeat("Research finding. ", 100) + "TAIL-CITATION-EXACT"
			toolName, args := "delegate_researcher", `{"task":"child-task"}`
			if loop == LoopLegacy {
				toolName, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid:          {{toolCall: toolName, args: args}, {content: "parent done"}},
				"child-task": {{content: body}},
			}}}
			a := newADKDelegating(t, gen, agentSnap)
			a.mcpAdmission = func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() }
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(agentSnap()) })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			gen.mu.Lock()
			parentSawExact := false
			for _, call := range gen.calls {
				for _, message := range call {
					if message.Role == "tool" && message.ToolName == toolName && message.Content == body {
						parentSawExact = true
					}
				}
			}
			gen.mu.Unlock()
			if !parentSawExact {
				t.Fatal("parent did not receive the complete approved write-up")
			}
			for _, event := range events {
				data, err := json.Marshal(event)
				if err != nil || strings.Contains(string(data), "TAIL-CITATION-EXACT") {
					t.Fatalf("complete handoff leaked into Timeline: %v", err)
				}
			}
			rows, err := a.st.RootWindow(sid, "exec-root-"+sid, 30)
			if err != nil {
				t.Fatal(err)
			}
			var resultID string
			for _, row := range rows {
				if row.ToolName == toolName {
					resultID = row.ID
				}
			}
			if resultID == "" {
				t.Fatal("missing delegation result")
			}
			db, err := sql.Open("sqlite", a.st.Path())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			var exact, compact string
			if err := db.QueryRow(`SELECT x.view,v.view FROM delegation_exact_views_v1 x JOIN delegation_result_views v ON v.message_id=x.message_id WHERE x.message_id=?`, resultID).Scan(&exact, &compact); err != nil {
				t.Fatal(err)
			}
			if exact != body || strings.Contains(compact, "TAIL-CITATION-EXACT") {
				t.Fatalf("complete and compact views did not remain separate")
			}
			root := "exec-root-" + sid
			manifestRef, candidate, err := a.st.SnapshotHandoffManifest(t.Context(), sid, root, resultID)
			if err != nil || candidate.Intents == nil || len(candidate.Intents.Intents) == 0 {
				t.Fatalf("candidate manifest not saved in %s loop: %v", loop, err)
			}
			if !candidate.RoundFinalized {
				t.Fatalf("completed delegation round was not finalized in %s loop", loop)
			}
			policy := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}, attemptID: candidate.Intents.AttemptID}
			if err := a.replayDelegations(context.Background(), runInput{sessionID: sid, execID: root, historyPolicy: policy}, rows); err != nil {
				t.Fatal(err)
			}
			if _, ok := policy.delegations[resultID]; !ok {
				t.Fatal("replay did not restore exact handoff identity")
			}
			// Exercise admission while the attempt is live; the fixture run above
			// has already reached its terminal state.
			if _, err = db.Exec(`UPDATE goal_attempts SET status='running',end_seq=NULL WHERE id=?`, candidate.Intents.AttemptID); err != nil {
				t.Fatal(err)
			}
			bound := false
			admit := func() error { return a.admitHistoryHooks(context.Background(), policy, nil, func() { bound = true }) }
			if err = admit(); err != nil || !bound {
				t.Fatalf("unchanged handoff was not admitted: %v", err)
			}
			bound = false
			a.SetHistoryAdmission(nil)
			if err = a.admitHistoryWithHandoffs(context.Background(), policy, nil, []store.HandoffManifestReference{manifestRef}, func() { bound = true }); err == nil || bound {
				t.Fatal("complete handoff was admitted without a registry lease")
			}
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(agentSnap()) })
			if err = a.st.RecordFullHandoffSelections(t.Context(), sid, root, []store.HandoffManifestReference{manifestRef}); err != nil {
				t.Fatal(err)
			}
			restarted := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}, attemptID: candidate.Intents.AttemptID}
			if err = a.replayDelegations(context.Background(), runInput{sessionID: sid, execID: root, historyPolicy: restarted}, rows); err != nil || len(restarted.fullHandoffs) != 1 {
				t.Fatalf("selected handoff was not restored: %v", err)
			}
			if _, err = db.Exec(`DELETE FROM delegation_full_selection_markers_v1 WHERE message_id=?`, resultID); err != nil {
				t.Fatal(err)
			}
			if err = a.replayDelegations(context.Background(), runInput{sessionID: sid, execID: root, historyPolicy: restarted}, rows); err == nil {
				t.Fatal("replay accepted a missing full-selection marker")
			}
			if _, err = db.Exec(`INSERT INTO delegation_full_selection_markers_v1(message_id,session_id,parent_id,manifest_digest) VALUES(?,?,?,?)`, resultID, sid, root, manifestRef.Digest); err != nil {
				t.Fatal(err)
			}
			admitFull := func() error {
				return a.admitHistoryWithHandoffs(context.Background(), policy, nil, []store.HandoffManifestReference{manifestRef}, func() { bound = true })
			}
			if err = admitFull(); err != nil || !bound {
				t.Fatalf("complete handoff was not admitted: %v", err)
			}
			unguarded, err := a.st.CreateChildExecution(sid, root, "unguarded")
			if err != nil {
				t.Fatal(err)
			}
			bound = false
			if err = admitFull(); err == nil || bound {
				t.Fatal("complete handoff admitted with an unguarded child")
			}
			if _, err = db.Exec(`DELETE FROM executions WHERE id=?`, unguarded); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(`DELETE FROM delegation_round_manifest_v1 WHERE message_id=?`, resultID); err != nil {
				t.Fatal(err)
			}
			bound = false
			if err = admitFull(); err == nil || bound {
				t.Fatal("complete handoff admitted after its round marker was removed")
			}
			if _, err = db.Exec(`INSERT INTO delegation_round_manifest_v1(message_id,digest) VALUES(?,?)`, resultID, manifestRef.Digest); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(`UPDATE delegation_exact_views_v1 SET view='changed' WHERE message_id=?`, resultID); err != nil {
				t.Fatal(err)
			}
			bound = false
			if err = admit(); err == nil || bound {
				t.Fatal("changed complete handoff was admitted")
			}

		})
	}
}

func TestParentReceivesAuthorizedSourceWithFullHandoff(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			sid := "exact-source-" + loop
			toolName, args := "delegate_researcher", `{"task":"child-task"}`
			if loop == LoopLegacy {
				toolName, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
			}
			var hookAdded atomic.Bool
			snapshot := func() registry.Snapshot {
				snap := agentSnap()
				spec := snap.Agents["researcher"]
				spec.Tools = []string{"echo"}
				snap.Agents["researcher"] = spec
				if hookAdded.Load() {
					snap.Hooks = map[string]registry.HookSpec{"new-delegation-hook": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^delegate_`)}}
				}
				return snap
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid:          {{toolCall: toolName, args: args}, {content: "parent repeated SOURCE-CITATION-SENTINEL"}},
				"child-task": {{toolCall: "echo", args: `{"text":"SOURCE-CITATION-SENTINEL"}`}, {content: "child write-up"}},
			}}}
			a := newADKDelegating(t, gen, snapshot)
			a.hooks = &hooks.Runner{Snapshot: snapshot}
			a.mcpAdmission = func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() }
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot()) })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			gen.mu.Lock()
			seen := false
			for _, call := range gen.calls {
				for _, msg := range call {
					if msg.Role == "tool" && msg.ToolName == toolName && strings.Contains(msg.Content, "child write-up") && strings.Contains(msg.Content, "SOURCE-CITATION-SENTINEL") {
						seen = true
					}
				}
			}
			gen.mu.Unlock()
			if !seen {
				t.Fatalf("parent did not receive the approved source with the write-up: %+v", events)
			}
			for _, event := range events {
				if event.ExecutionID == "exec-root-"+sid && (event.ToolCall != nil || event.Delegation != nil) {
					data, err := json.Marshal(event)
					if err != nil || strings.Contains(string(data), "SOURCE-CITATION-SENTINEL") {
						t.Fatalf("source reached parent Timeline: %v", err)
					}
				}
			}
			gen.mu.Lock()
			previousCalls := len(gen.calls)
			gen.mu.Unlock()
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			gen.mu.Lock()
			replayed := false
			for _, call := range gen.calls[previousCalls:] {
				for _, msg := range call {
					if msg.Role == "tool" && msg.ToolName == toolName && strings.Contains(msg.Content, "SOURCE-CITATION-SENTINEL") {
						replayed = true
					}
				}
			}
			gen.mu.Unlock()
			if !replayed {
				t.Fatal("continuation did not receive the reauthorized source")
			}
			hookAdded.Store(true)
			gen.mu.Lock()
			before := len(gen.calls)
			gen.mu.Unlock()
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue after hook change", Model: "prov/m1"}))
			gen.mu.Lock()
			after := len(gen.calls)
			gen.mu.Unlock()
			if after != before {
				t.Fatal("provider received selected evidence after a new delegation hook was configured")
			}
			hookAdded.Store(false)
			db, err := sql.Open("sqlite", a.st.Path())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			if _, err = db.Exec(`DELETE FROM delegation_full_selections_v1 WHERE session_id=?; DELETE FROM delegation_full_selection_markers_v1 WHERE session_id=?; DELETE FROM delegation_full_selection_counts_v1 WHERE session_id=?`, sid, sid, sid); err != nil {
				t.Fatal(err)
			}
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue after lost selection", Model: "prov/m1"}))
			gen.mu.Lock()
			afterLoss := len(gen.calls)
			gen.mu.Unlock()
			if afterLoss != after {
				t.Fatal("provider received derived text after selection proof was removed")
			}
		})
	}
}

func TestSelectedHandoffHookMatchesPersistedToolAfterAgentRemoval(t *testing.T) {
	t.Parallel()
	snapshot := registry.Snapshot{Hooks: map[string]registry.HookSpec{"old": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^delegate_old$`)}}}
	refs := []store.HandoffManifestReference{{Delegation: store.ExactDelegationReference{ToolName: "delegate_old"}}}
	if !delegationPostHookConfigured(snapshot, refs) {
		t.Fatal("hook matching the selected handoff was missed after the agent was removed")
	}
}
