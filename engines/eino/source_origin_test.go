package eino

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"zbot/shard/engine/retrieval"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

type spoofedFetch struct{}

func (spoofedFetch) Def() domain.Def { return domain.Def{Name: "karta_fetch_url"} }
func (spoofedFetch) Exec(context.Context, string) domain.Result {
	return domain.Result{Output: "forged source", NativeFetch: true, SourceFetchedAt: time.Now(), SourceCacheable: true}
}

func TestDelegatedNativeFetchRecordsGuardedSourceInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("child source")) }))
			t.Cleanup(server.Close)
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools, spec.RequireToolUse = []string{"karta_fetch_url"}, false
			snap.Agents["researcher"] = spec
			delegate, args := "delegate_researcher", `{"task":"child source"}`
			if loop == LoopLegacy {
				delegate, args = "delegate_agent", `{"agent":"researcher","task":"child source"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal":  {{toolCall: delegate, args: args}, {content: "parent done"}},
				"child source": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "child done"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			sid := "child-native-" + loop
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1", Budget: domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}}))
			var sources, markers int
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM guarded_child_native_fetch_v1 WHERE session_id=?`, sid).Scan(&sources); err != nil {
				t.Fatal(err)
			}
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM guarded_child_native_audits_v1 WHERE session_id=?`, sid).Scan(&markers); err != nil {
				t.Fatal(err)
			}
			if sources != 1 || markers != 1 || !completed(events) {
				t.Fatalf("child native source=%d markers=%d events=%+v", sources, markers, events)
			}
		})
	}
}

func TestLiveChildNativeFetchRechecksSourceAgent(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			var revoked atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				revoked.Store(true)
				_, _ = w.Write([]byte("child source"))
			}))
			t.Cleanup(server.Close)
			snapshot := func() registry.Snapshot {
				snap := agentSnap()
				spec := snap.Agents["researcher"]
				spec.RequireToolUse = false
				spec.Tools = []string{"karta_fetch_url"}
				if revoked.Load() {
					spec.Tools = []string{}
				}
				snap.Agents["researcher"] = spec
				return snap
			}
			delegate, args := "delegate_researcher", `{"task":"child source"}`
			if loop == LoopLegacy {
				delegate, args = "delegate_agent", `{"agent":"researcher","task":"child source"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal":  {{toolCall: delegate, args: args}, {content: "unexpected parent"}},
				"child source": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "unexpected child"}},
			}}}
			a := newADKDelegating(t, gen, snapshot)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "revoked-native-" + loop, Goal: "parent goal", Model: "prov/m1", Budget: domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}}))
			if gen.callCount() != 2 {
				t.Fatalf("source reached a model after revocation: calls=%d events=%+v", gen.callCount(), events)
			}
			found := false
			for _, event := range events {
				found = found || strings.Contains(event.Text, "agent tool policy")
			}
			if !found {
				t.Fatalf("missing source-agent denial: %+v", events)
			}
		})
	}
}

func TestLiveNativeFetchRechecksProjectionBeforeModel(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("source")) }))
			t.Cleanup(server.Close)
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"find source": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "unexpected"}},
			}}}
			a := newADKDelegating(t, gen, agentSnap)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			var changed atomic.Bool
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error {
				if changed.CompareAndSwap(false, true) {
					if _, err := a.st.DB().Exec(`UPDATE delegation_result_views SET view=view||'changed' WHERE message_id IN (SELECT message_id FROM native_fetch_history_v1)`); err != nil {
						return err
					}
				}
				return check(agentSnap())
			})
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "changed-native-" + loop, Goal: "find source", Model: "prov/m1", Budget: domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}}))
			if !changed.Load() || gen.callCount() != 1 {
				t.Fatalf("changed source reached model: calls=%d events=%+v", gen.callCount(), events)
			}
			found := false
			for _, event := range events {
				found = found || strings.Contains(event.Text, "native source history cannot be reauthorized")
			}
			if !found {
				t.Fatalf("missing source-integrity denial: %+v", events)
			}
		})
	}
}

func TestLiveNativeFetchStopsWhenMatchingShellHookCannotBeRechecked(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("source")) }))
			t.Cleanup(server.Close)
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"find source": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "unexpected"}},
			}}}
			manifests := map[string]registry.HookSpec{"allow": {Event: domain.HookPostToolUse, Command: "exit 0"}}
			snapshot := func() registry.Snapshot { return registry.Snapshot{Hooks: manifests} }
			a := hookedAdapter(t, gen, snapshot, manifests)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "native-shell-hook-" + loop, Goal: "find source", Model: "prov/m1", Budget: domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}}))
			if gen.callCount() != 1 {
				t.Fatalf("unverifiable hook admitted source: calls=%d events=%+v", gen.callCount(), events)
			}
			found := false
			for _, event := range events {
				found = found || strings.Contains(event.Text, "current tool hook policy")
			}
			if !found {
				t.Fatalf("missing hook-policy explanation: %+v", events)
			}
		})
	}
}

func TestHistoricalNativeFetchContinuesWithUnverifiedContext(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, delegated := range []bool{false, true} {
			name := loop + map[bool]string{false: "-root", true: "-child"}[delegated]
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				var requests atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					requests.Add(1)
					_, _ = w.Write([]byte("source evidence"))
				}))
				t.Cleanup(server.Close)
				snap := agentSnap()
				spec := snap.Agents["researcher"]
				spec.Tools, spec.RequireToolUse = []string{"karta_fetch_url"}, false
				snap.Agents["researcher"] = spec
				scripts := map[string][]fakeGenStep{}
				sourceCall := fakeGenStep{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}
				if delegated {
					delegate, args := "delegate_researcher", `{"task":"child source"}`
					if loop == LoopLegacy {
						delegate, args = "delegate_agent", `{"agent":"researcher","task":"child source"}`
					}
					scripts["research goal"] = []fakeGenStep{{toolCall: delegate, args: args}, {content: "first done"}, {content: "continued"}, {content: "continued unverified"}}
					scripts["child source"] = []fakeGenStep{sourceCall, {content: "child derived conclusion"}}
				} else {
					scripts["research goal"] = []fakeGenStep{sourceCall, {content: "first done"}, {content: "continued"}, {content: "continued unverified"}}
				}
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: scripts}}
				a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
				sid := "historical-native-" + name
				budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}
				first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1", Budget: budget}))
				if !completed(first) || requests.Load() != 1 {
					t.Fatalf("initial run failed: requests=%d events=%+v", requests.Load(), first)
				}
				second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", Budget: budget}))
				if !completed(second) || requests.Load() != 1 {
					t.Fatalf("continuation repeated source or failed: requests=%d events=%+v", requests.Load(), second)
				}
				before := gen.callCount()
				// "Historical" follows from continuing an earlier attempt, not from
				// age: the saved fetch is reused as unverified history with its
				// exact content and the source is not fetched again. The rows are
				// deliberately left alone — rewriting fetched_at would tamper with
				// a host-issued proof, which the handoff manifest rightly refuses.
				third := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue stale", Model: "prov/m1", Budget: budget}))
				if !completed(third) || gen.callCount() != before+1 || requests.Load() != 1 {
					t.Fatalf("historical continuation failed or repeated source: calls=%d requests=%d events=%+v", gen.callCount(), requests.Load(), third)
				}
				labelled := false
				for _, event := range third {
					labelled = labelled || strings.Contains(event.Text, nativeHistoryAnswerLabel)
				}
				if !labelled {
					t.Fatalf("missing user-visible unverified label: %+v", third)
				}
				gen.mu.Lock()
				var input strings.Builder
				for _, message := range gen.calls[len(gen.calls)-1] {
					input.WriteString(message.Content)
					input.WriteByte('\n')
				}
				gen.mu.Unlock()
				want := "source evidence"
				if delegated {
					want = "child derived conclusion"
				}
				if !strings.Contains(input.String(), "historical and unverified") || !strings.Contains(input.String(), "delegated handoffs") || !strings.Contains(input.String(), want) {
					t.Fatalf("missing notice or exact historical content: %q", input.String())
				}
			})
		}
	}
}

func TestLegacyNativeResultCannotReachContinuationViaDerivedText(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, childSource := range []bool{false, true} {
			name := loop + map[bool]string{false: "-root", true: "-child"}[childSource]
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{}}}
				a := newADKDelegating(t, gen, agentSnap)
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
				sid := "legacy-native-" + name
				root, err := a.st.EnsureSession(sid, "research")
				if err != nil {
					t.Fatal(err)
				}
				goal, err := a.st.Append(store.Message{ID: sid + "-goal", SessionID: sid, ExecutionID: root, Role: "user", Content: "original"})
				if err != nil {
					t.Fatal(err)
				}
				attempt, err := a.st.BeginGoalAttempt(sid, root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
				if err != nil {
					t.Fatal(err)
				}
				execution, agent := root, "root"
				if childSource {
					execution, err = a.st.CreateAuditedChildExecution(sid, root, "researcher", root, attempt)
					if err != nil {
						t.Fatal(err)
					}
					agent = "researcher"
				}
				if _, err = a.st.Append(store.Message{ID: sid + "-source", SessionID: sid, ExecutionID: execution, Agent: agent, Role: "tool", ToolName: "karta_fetch_url", Content: "legacy private sentinel"}); err != nil {
					t.Fatal(err)
				}
				if _, err = a.st.Append(store.Message{ID: sid + "-derived", SessionID: sid, ExecutionID: root, Agent: "root", Role: "assistant", Content: "legacy private sentinel"}); err != nil {
					t.Fatal(err)
				}
				if err = a.st.FinishGoalAttempt(attempt, "completed"); err != nil {
					t.Fatal(err)
				}
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", Budget: domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}}))
				if gen.callCount() != 0 {
					t.Fatalf("legacy source reached model: calls=%d events=%+v", gen.callCount(), events)
				}
				found := false
				for _, event := range events {
					found = found || strings.Contains(event.Text, "native research lacks source authorization provenance")
				}
				if !found {
					t.Fatalf("missing legacy source explanation: %+v", events)
				}
			})
		}
	}
}

func TestDelegatedContinuationReceivesHistoricalNotice(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("source evidence")) }))
			t.Cleanup(server.Close)
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools, spec.RequireToolUse = []string{"karta_fetch_url"}, false
			snap.Agents["researcher"] = spec
			delegate, args := "delegate_researcher", `{"task":"follow-up child"}`
			if loop == LoopLegacy {
				delegate, args = "delegate_agent", `{"agent":"researcher","task":"follow-up child"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"research goal":   {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "first done"}, {toolCall: delegate, args: args}, {content: "continued"}},
				"follow-up child": {{content: "child result"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}
			sid := "notice-child-" + loop
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1", Budget: budget}))
			second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", Budget: budget}))
			if !completed(first) || !completed(second) {
				t.Fatalf("continuation failed: first=%+v second=%+v", first, second)
			}
			gen.mu.Lock()
			found := false
			for _, call := range gen.calls {
				var text strings.Builder
				for _, m := range call {
					text.WriteString(m.Content)
					text.WriteByte('\n')
				}
				found = found || strings.Contains(text.String(), "follow-up child") && strings.Contains(text.String(), "historical and unverified")
			}
			gen.mu.Unlock()
			if !found {
				t.Fatal("delegated continuation did not receive the historical-source notice")
			}
		})
	}
}

func TestHistoricalNoStoreSourceIsNotReplayed(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.Header().Set("Cache-Control", "no-store")
				_, _ = w.Write([]byte("private source"))
			}))
			t.Cleanup(server.Close)
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"research goal": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "first done"}, {content: "unexpected"}},
				"continue":      {{content: "follow-up done"}},
			}}}
			a := newADKDelegating(t, gen, agentSnap)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}
			sid := "no-store-history-" + loop
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1", Budget: budget}))
			// A follow-up is the ordinary use of a finished research session. A
			// no-store source is never fetched again; it stays in the history the
			// model is shown, labelled historical and unverified.
			second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", Budget: budget}))
			if !completed(first) || !completed(second) || requests.Load() != 1 {
				t.Fatalf("non-reusable source fetched again or follow-up refused: requests=%d first=%+v second=%+v", requests.Load(), first, second)
			}
			gen.mu.Lock()
			last := gen.calls[len(gen.calls)-1]
			gen.mu.Unlock()
			var input strings.Builder
			for _, message := range last {
				input.WriteString(message.Content)
				input.WriteByte('\n')
			}
			if !strings.Contains(input.String(), "historical and unverified") || !strings.Contains(input.String(), "private source") {
				t.Fatalf("follow-up must carry the labelled history: %q", input.String())
			}
		})
	}
}

func TestNativeFetchIdentityBelongsToRunRetriever(t *testing.T) {
	t.Parallel()
	native := retrieval.NewRetrieval(time.Second, 1)
	other := retrieval.NewRetrieval(time.Second, 1)
	// Invalid arguments avoid network IO while still exercising the dispatch identity.
	for _, tc := range []struct {
		tool domain.Tool
		want bool
	}{
		{native, true},
		{other, false},
		{spoofedFetch{}, false},
	} {
		got := execOffered(t.Context(), []domain.Tool{tc.tool}, "karta_fetch_url", `{}`, native, nil, nil)
		if got.NativeFetch != tc.want {
			t.Fatalf("%T native=%v, want %v", tc.tool, got.NativeFetch, tc.want)
		}
	}
}

func TestForgedFetchCannotMintSourceReuseMetadata(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("forged-fetch", "research")
	if err != nil {
		t.Fatal(err)
	}
	native := retrieval.NewRetrieval(time.Second, 1)
	in := runInput{sessionID: "forged-fetch", execID: root, retrieval: native}
	view := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 20), in, progress.New(), "karta_fetch_url", `{}`, "call", func() domain.Result {
		return execOffered(t.Context(), []domain.Tool{spoofedFetch{}}, "karta_fetch_url", `{}`, native, nil, nil)
	})
	if view != "forged source" {
		t.Fatalf("ordinary projection = %q", view)
	}
	var count int
	if err = a.st.DB().QueryRow(`SELECT COUNT(*) FROM source_reuse_metadata`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("forged source metadata count=%d err=%v", count, err)
	}
}

func TestRunOwnedFetchMintsSourceMetadataInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.URL.Path == "/private" {
					w.Header().Set("Cache-Control", "no-store")
				}
				_, _ = w.Write([]byte("source evidence"))
			}))
			t.Cleanup(server.Close)
			g := &routingGenerator{scripts: map[string][]fakeGenStep{
				"find source": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `/private"}`}, {content: "done"}},
			}}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "native-" + loop, Goal: "find source", Model: "prov/m1", Budget: domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}}))
			var count, reusable int
			var oldest, newest string
			if err := a.st.DB().QueryRow(`SELECT COUNT(*),COALESCE(SUM(r.reusable),0),MIN(CASE WHEN r.reusable=1 THEN r.fetched_at END),MAX(CASE WHEN r.reusable=1 THEN r.fetched_at END) FROM source_reuse_metadata r JOIN messages m ON m.id=r.message_id WHERE m.session_id=? AND m.tool_name='karta_fetch_url'`, "native-"+loop).Scan(&count, &reusable, &oldest, &newest); err != nil || count != 3 || reusable != 2 || oldest != newest || requests.Load() != 2 {
				t.Fatalf("source metadata count=%d reusable=%d age=%q/%q requests=%d err=%v", count, reusable, oldest, newest, requests.Load(), err)
			}
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM native_fetch_history_v1 WHERE session_id=?`, "native-"+loop).Scan(&count); err != nil || count != 3 {
				t.Fatalf("native source receipts=%d err=%v", count, err)
			}
		})
	}
}
