package eino

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func TestExactRootWindowRebuildsHistoryBeforeLossyMarker(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "history.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	root, err := st.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	old, err := st.Append(store.Message{ID: "old", SessionID: "research", ExecutionID: root, Role: "user", Content: "original"})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := st.Append(store.Message{ID: "sum", SessionID: "research", ExecutionID: root, Role: "summary", Content: "lossy summary"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	_, err = raw.Exec(`INSERT INTO compactions(id,session_id,execution_id,base_seq,summary_message_id,tokens_before,tokens_after,created_at) VALUES('old-marker','research',NULL,?,?,10,2,'2026-01-01T00:00:00Z')`, old.Seq, summary.ID)
	if err != nil {
		t.Fatal(err)
	}
	a := &Adapter{st: st}
	boundary := old.Seq
	history, err := a.exactRootWindow(t.Context(), runInput{sessionID: "research", execID: root, goal: "original", attemptStartSeq: &boundary})
	if err != nil || len(history.Rows) != 1 || history.Rows[0].Content != "original" || history.Summary != nil {
		t.Fatalf("original history not reconstructed: %+v %v", history, err)
	}
}

func TestExactRootWindowRequiresCurrentAttemptBoundary(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "boundary.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	root, err := st.EnsureSession("boundary", "research")
	if err != nil {
		t.Fatal(err)
	}
	old, err := st.Append(store.Message{ID: "old-goal", SessionID: "boundary", ExecutionID: root, Role: "user", Content: "previous"})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := st.Append(store.Message{ID: "new-goal", SessionID: "boundary", ExecutionID: root, Role: "user", Content: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	tool, err := st.Append(store.Message{ID: "current-tool", SessionID: "boundary", ExecutionID: root, Role: "tool", ToolName: "probe", Content: "current result"})
	if err != nil {
		t.Fatal(err)
	}
	boundary := goal.Seq
	in := runInput{sessionID: "boundary", execID: root, goal: "continue", attemptStartSeq: &boundary}
	copyOfInput := in
	a := &Adapter{st: st}
	history, err := a.exactRootWindow(t.Context(), copyOfInput)
	if err != nil || len(history.Rows) != 3 || history.Rows[0].Seq != old.Seq || history.Rows[2].Seq != tool.Seq {
		t.Fatalf("attempt history lost rows: %+v %v", history, err)
	}
	boundary = old.Seq
	if _, err = a.exactRootWindow(t.Context(), copyOfInput); err == nil || !strings.Contains(err.Error(), "saved goal") {
		t.Fatalf("wrong goal boundary accepted: %v", err)
	}
	boundary = 0
	if _, err = a.exactRootWindow(t.Context(), copyOfInput); err == nil {
		t.Fatal("missing goal boundary accepted")
	}
	copyOfInput.attemptStartSeq = nil
	if _, err = a.exactRootWindow(t.Context(), copyOfInput); err == nil {
		t.Fatal("nil goal boundary accepted")
	}
}

func TestExactToolExchangesRejectIncompleteBatchWithoutLeakingResult(t *testing.T) {
	t.Parallel()
	rows := []store.Message{
		{ID: "intent", Role: "assistant", ToolCalls: `[{"id":"a","type":"function","function":{"name":"probe","arguments":"{}"}},{"id":"b","type":"function","function":{"name":"probe","arguments":"{}"}}]`},
		{ID: "partial", Role: "tool", ToolCallID: "a", ToolName: "probe", Content: "approved partial result"},
	}
	result, err := exactToolExchanges(rows, rowsToMessages(rows))
	if err == nil || !strings.Contains(err.Error(), "incomplete") || result != nil {
		t.Fatalf("partial batch accepted: %v %v", result, err)
	}
	if strings.Contains(err.Error(), "approved partial result") {
		t.Fatal("error leaked tool content")
	}
}

func TestIncompleteHistoryStopsBeforeModelInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &steerGen{}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "incomplete-" + loop
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			rows := []store.Message{
				{ID: "old-goal", Role: "user", Content: "original"},
				{ID: "old-intent", Role: "assistant", ToolCalls: `[{"id":"a","type":"function","function":{"name":"probe","arguments":"{}"}},{"id":"b","type":"function","function":{"name":"probe","arguments":"{}"}}]`},
				{ID: "old-result", Role: "tool", ToolCallID: "a", ToolName: "probe", Content: "sensitive raw result"},
			}
			for _, row := range rows {
				row.SessionID = sid
				row.ExecutionID = root
				if _, err = a.st.Append(row); err != nil {
					t.Fatal(err)
				}
			}
			if err = a.st.SaveDelegationView("old-result", "approved partial view", true); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			g.mu.Lock()
			count := len(g.requests)
			g.mu.Unlock()
			if count != 0 {
				t.Fatalf("model called despite incomplete batch: %d", count)
			}
			found := false
			for _, ev := range events {
				if strings.Contains(ev.Text, "incomplete") {
					found = true
				}
				if strings.Contains(ev.Text, "sensitive raw result") {
					t.Fatal("raw result leaked")
				}
			}
			if !found {
				t.Fatalf("missing visible incomplete-history outcome: %+v", events)
			}
		})
	}
}

func TestLegacyUnapprovedSourceAndDerivedTextNeverReachModel(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, name := range []string{"mcp_legacy_search", "delegate_researcher", "shell"} {
			t.Run(loop+"/"+name, func(t *testing.T) {
				g := &steerGen{}
				a := newADKDelegating(t, g, nil)
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				sid := "unapproved-" + loop + name
				root, err := a.st.EnsureSession(sid, "research")
				if err != nil {
					t.Fatal(err)
				}
				for _, row := range []store.Message{
					{ID: sid + "-goal", Role: "user", Content: "original"},
					{ID: sid + "-call", Role: "assistant", ToolCalls: `[{"id":"a","type":"function","function":{"name":"` + name + `","arguments":"{}"}}]`},
					{ID: sid + "-result", Role: "tool", ToolName: name, ToolCallID: "a", Content: "private legacy source"},
					{ID: sid + "-answer", Role: "assistant", Content: "private legacy source repeated"},
				} {
					row.SessionID, row.ExecutionID = sid, root
					if _, err = a.st.Append(row); err != nil {
						t.Fatal(err)
					}
				}
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
				g.mu.Lock()
				calls := len(g.requests)
				g.mu.Unlock()
				if calls != 0 {
					t.Fatalf("model saw unapproved source: %d requests", calls)
				}
				found := false
				for _, event := range events {
					found = found || strings.Contains(event.Text, "without authorization provenance") || strings.Contains(event.Text, "lacks an approved view")
					if strings.Contains(event.Text, "private legacy source") {
						t.Fatal("private source leaked to event")
					}
				}
				if !found {
					t.Fatalf("missing authorization explanation: %+v", events)
				}
			})
		}
	}
}

func TestUntrackedChildFeedStopsContinuationBeforeModel(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, kind := range []string{"result", "intent", "missing-audit", "fake-analyst"} {
			t.Run(loop+"/"+kind, func(t *testing.T) {
				g := &steerGen{}
				a := newADKDelegating(t, g, nil)
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				sid := "untracked-child-feed-" + loop + kind
				root := seedReplaySession(t, a, sid)
				agent := "researcher"
				if kind == "fake-analyst" {
					agent = "intent-analyst"
				}
				child, err := a.st.CreateChildExecution(sid, root, agent)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = a.st.DB().Exec(`DELETE FROM child_feed_audits WHERE execution_id=?`, child); err != nil {
					t.Fatal(err)
				}
				row := store.Message{ID: sid + "-child", SessionID: sid, ExecutionID: child, Role: "tool", ToolName: readFeedToolName, Content: "private feed sentinel"}
				if kind == "intent" {
					row.Role, row.ToolName, row.Content, row.ToolCalls = "assistant", "", "", `[{"id":"c","type":"function","function":{"name":"karta_read_feed","arguments":"{}"}}]`
				}
				if kind != "missing-audit" && kind != "fake-analyst" {
					if _, err = a.st.Append(row); err != nil {
						t.Fatal(err)
					}
				}
				if _, err = a.st.Append(store.Message{ID: sid + "-answer", SessionID: sid, ExecutionID: root, Role: "assistant", Content: "private feed sentinel repeated"}); err != nil {
					t.Fatal(err)
				}
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
				g.mu.Lock()
				calls := len(g.requests)
				g.mu.Unlock()
				if calls != 0 {
					t.Fatalf("model received untracked child feed: %d calls", calls)
				}
				found := false
				for _, ev := range events {
					found = found || strings.Contains(ev.Text, "child-feed material without durable provenance")
					if strings.Contains(ev.Text, "private feed sentinel") {
						t.Fatal("private feed leaked in error")
					}
				}
				if !found {
					t.Fatalf("missing provenance explanation: %+v", events)
				}
			})
		}
	}
}

func TestCurrentAttemptMissingProjectionDoesNotBlockItsLiveToolRound(t *testing.T) {
	t.Parallel()
	start := int64(10)
	rows := []store.Message{{Seq: 11, Role: "tool", ToolName: "mcp_example", ProjectionObserved: true}}
	if err := (&Adapter{}).replayDelegations(t.Context(), runInput{attemptStartSeq: &start}, rows); err != nil {
		t.Fatalf("current tool round was treated as historical: %v", err)
	}
}

func TestOversizedExactRequestStopsBeforeProviderInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &steerGen{}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 200 })})
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "overflow-" + loop, Goal: strings.Repeat("required exact context ", 300), Model: "prov/m1"}))
			g.mu.Lock()
			count := len(g.requests)
			g.mu.Unlock()
			if count != 0 {
				t.Fatalf("provider called despite overflow: %d", count)
			}
			found := false
			for _, ev := range events {
				if strings.Contains(ev.Text, "larger context") || strings.Contains(ev.Text, "narrow the task") {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing actionable context error: %+v", events)
			}
		})
	}
}

func TestHistoricalFeedReadWithoutReauthorizationFailsClosed(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, noUsageGenerator{}, nil)
	rows := []store.Message{{ID: "old-feed", Role: "tool", ToolName: readFeedToolName, Content: "peer private content"}}
	err := a.replayDelegations(t.Context(), runInput{}, rows)
	if err == nil || !strings.Contains(err.Error(), "cannot be safely reauthorized") {
		t.Fatalf("unverified feed accepted: %v", err)
	}
	if strings.Contains(err.Error(), "peer private content") {
		t.Fatal("private feed leaked in error")
	}
}

// An approved legacy projection proves a past hook decision, not the current
// identity or permission of the server that produced it.
func TestLegacyApprovedMCPAndDerivedTextNeverReachModel(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &steerGen{}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "approved-legacy-mcp-" + loop
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range []store.Message{
				{ID: sid + "-goal", Role: "user", Content: "original"},
				{ID: sid + "-call", Role: "assistant", ToolCalls: `[{"id":"a","type":"function","function":{"name":"mcp_old_search","arguments":"{}"}}]`},
				{ID: sid + "-result", Role: "tool", ToolName: "mcp_old_search", ToolCallID: "a", Content: "private source sentinel"},
				{ID: sid + "-answer", Role: "assistant", Content: "private source sentinel repeated"},
			} {
				row.SessionID, row.ExecutionID = sid, root
				if _, err = a.st.Append(row); err != nil {
					t.Fatal(err)
				}
			}
			if err = a.st.SaveDelegationView(sid+"-result", "private source sentinel", true); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			g.mu.Lock()
			calls := len(g.requests)
			g.mu.Unlock()
			if calls != 0 {
				t.Fatalf("model received legacy source: %d calls", calls)
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "MCP research without authorization provenance")
				if strings.Contains(ev.Text, "private source sentinel") {
					t.Fatal("source leaked in event")
				}
			}
			if !found {
				t.Fatalf("missing explanation: %+v", events)
			}
		})
	}
}

func TestChildMCPHandoffCannotReachContinuationWithoutProvenance(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &steerGen{}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "child-mcp-old-" + loop
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			child, err := a.st.CreateGuardedChildExecution(sid, root, "researcher")
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range []store.Message{
				{ID: sid + "-goal", ExecutionID: root, Role: "user", Content: "original"},
				{ID: sid + "-call", ExecutionID: root, Role: "assistant", ToolCalls: `[{"id":"d","type":"function","function":{"name":"delegate_researcher","arguments":"{}"}}]`},
				{ID: sid + "-child-intent", ExecutionID: child, Role: "assistant", ToolCalls: `[{"id":"s","type":"function","function":{"name":"mcp_old_search","arguments":"{}"}}]`},
				{ID: sid + "-child-result", ExecutionID: child, Role: "tool", ToolName: "mcp_old_search", ToolCallID: "s", Content: "child private sentinel"},
				{ID: sid + "-handoff", ExecutionID: root, Role: "tool", ToolName: "delegate_researcher", ToolCallID: "d", Content: "child private sentinel"},
				{ID: sid + "-answer", ExecutionID: root, Role: "assistant", Content: "child private sentinel repeated"},
			} {
				row.SessionID = sid
				if _, err = a.st.Append(row); err != nil {
					t.Fatal(err)
				}
			}
			if err = a.st.SaveDelegationView(sid+"-handoff", "child private sentinel", true); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			g.mu.Lock()
			calls := len(g.requests)
			g.mu.Unlock()
			if calls != 0 {
				t.Fatalf("model received child source: %d calls", calls)
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "delegated MCP research without authorization provenance")
				if strings.Contains(ev.Text, "child private sentinel") {
					t.Fatal("source leaked in event")
				}
			}
			if !found {
				t.Fatalf("missing explanation: %+v", events)
			}
		})
	}
}

func TestClearAllowsNewContinuationAfterLegacyChild(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"*": {{content: "done"}}}}}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "cleared-legacy-" + loop
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			child, err := a.st.CreateChildExecution(sid, root, "legacy")
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range []store.Message{{ID: sid + "-child", ExecutionID: child, Role: "assistant", Content: "old"}, {ID: sid + "-root", ExecutionID: root, Role: "assistant", Content: "old answer"}} {
				row.SessionID = sid
				if _, err = a.st.Append(row); err != nil {
					t.Fatal(err)
				}
			}
			if err = a.st.ClearSession(sid); err != nil {
				t.Fatal(err)
			}
			for _, goal := range []string{"new research", "continue"} {
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: goal, Model: "prov/m1"}))
				if !completed(events) {
					t.Fatalf("cleared session could not continue: %+v", events)
				}
			}
			calls := g.callCount()
			if calls != 2 {
				t.Fatalf("model calls: %d", calls)
			}
		})
	}
}

func TestUnmarkedChildWithoutRecordedToolsStopsContinuation(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &steerGen{}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "unmarked-child-no-tools-" + loop
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.CreateGuardedChildExecution(sid, root, "legacy"); err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.Append(store.Message{ID: sid + "-old", SessionID: sid, ExecutionID: root, Role: "assistant", Content: "possibly derived sentinel"}); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			g.mu.Lock()
			calls := len(g.requests)
			g.mu.Unlock()
			if calls != 0 {
				t.Fatal("unmarked child-derived output reached the model")
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "child research lacks complete authorization provenance")
				if strings.Contains(ev.Text, "possibly derived sentinel") {
					t.Fatal("private sentinel leaked in event")
				}
			}
			if !found {
				t.Fatalf("missing explanation: %+v", events)
			}
		})
	}
}

func TestUnrecordedChildMCPResultStopsContinuation(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &steerGen{}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "unrecorded-child-result-" + loop
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			goal, err := a.st.Append(store.Message{ID: sid + "-goal", SessionID: sid, ExecutionID: root, Role: "user", Content: "original"})
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := a.st.BeginGoalAttempt(sid, root, goal.ID, "test", "model", goal.Seq, "fingerprint", false)
			if err != nil {
				t.Fatal(err)
			}
			child, err := a.st.CreateAuditedChildExecution(sid, root, "worker", root, attempt)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.Append(store.Message{ID: sid + "-tool", SessionID: sid, ExecutionID: child, Role: "tool", Agent: "worker", ToolName: "mcp_search", Content: "unknown outcome"}); err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.Append(store.Message{ID: sid + "-answer", SessionID: sid, ExecutionID: root, Role: "assistant", Content: "possibly derived"}); err != nil {
				t.Fatal(err)
			}
			if err = a.st.FinishGoalAttempt(attempt, "completed"); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			g.mu.Lock()
			calls := len(g.requests)
			g.mu.Unlock()
			if calls != 0 {
				t.Fatal("unrecorded child result reached model")
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "delegated MCP research without authorization provenance")
			}
			if !found {
				t.Fatalf("missing explanation: %+v", events)
			}
		})
	}
}
