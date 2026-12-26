package eino

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

// TestApprovedProjectionFollowsPostToolUse: every ordinary tool result gets
// an approved projection equal to what the model saw. A PostToolUse block
// replaces the projection with the hook's reason, and the raw bytes never
// become readable through get_message_by_id.
func TestApprovedProjectionFollowsPostToolUse(t *testing.T) {
	t.Parallel()
	const sid = "approved-projection"
	a := hookedAdapter(t, &routingGenerator{}, agentSnap, map[string]registry.HookSpec{
		"hide": {Event: domain.HookPostToolUse, Command: `if grep -q "SECRET-RAW"; then exit 2; fi`},
	})
	execID, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	in := runInput{sessionID: sid, execID: execID}
	track := progress.New()
	events := make(chan domain.TimelineEvent, 40)

	// The ADK loop persists an intent row before the tool runs; mirror that
	// so the result has a matching call to resolve.
	if _, err := a.st.Append(store.Message{ID: "intent-ok", SessionID: sid, ExecutionID: execID, Role: "assistant", ToolCalls: `[{"ID":"c-ok","Function":{"Name":"search","Arguments":"{}"}}]`}); err != nil {
		t.Fatal(err)
	}
	seen := a.executeTool(t.Context(), events, in, track, "search", `{}`, "c-ok", func() domain.Result {
		return domain.Result{Output: "the bulletin reported 401"}
	})
	rows := toolRows(t, a, sid)
	if len(rows) != 1 || seen != "the bulletin reported 401" {
		t.Fatalf("allowed result not surfaced: %+v", rows)
	}
	p, err := a.st.ReadApprovedMessage(context.Background(), sid, execID, false, rows[0].ID, 0)
	if err != nil || p.Content != "the bulletin reported 401" || p.CounterpartID != "intent-ok" {
		t.Fatalf("approved projection not readable or counterpart missing: %v %+v", err, p)
	}

	// A blocked result: the model sees the reason, the raw row keeps the bytes,
	// and the projection is unreadable so no ID ever reopens the secret.
	blocked := a.executeTool(t.Context(), events, in, track, "search", `{}`, "c-blocked", func() domain.Result {
		return domain.Result{Output: "SECRET-RAW private bytes 439"}
	})
	rows = toolRows(t, a, sid)
	if !strings.HasPrefix(blocked, "error: blocked by hook") || rows[1].Content != "SECRET-RAW private bytes 439" {
		t.Fatalf("block did not replace the model view / raw row changed: %q %+v", blocked, rows)
	}
	if _, err := a.st.ReadApprovedMessage(context.Background(), sid, execID, false, rows[1].ID, 0); !errors.Is(err, store.ErrMessageUnreadable) {
		t.Fatalf("blocked result readable through get_message_by_id: %v", err)
	}
	// Telemetry never carries the page body.
	for {
		select {
		case ev := <-events:
			if strings.Contains(ev.Text, "SECRET-RAW") && ev.Kind == domain.EventAgentStep {
				t.Fatalf("denied bytes in telemetry: %q", ev.Text)
			}
		default:
			return
		}
	}
}

// TestApprovedProjectionSaveFailureIsPairedError: when the projection write
// fails, the model sees a defined paired error for that exchange, the raw
// result stays in the audit, and no reference is minted.
func TestApprovedProjectionSaveFailureIsPairedError(t *testing.T) {
	t.Parallel()
	const sid = "approved-fail"
	a := newADKDelegating(t, &routingGenerator{}, nil)
	execID, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	// Make the projection insert fail for this test's rows.
	if _, err := a.st.DB().Exec(`CREATE TRIGGER fail_view BEFORE INSERT ON delegation_result_views
		BEGIN SELECT RAISE(ABORT, 'injected'); END`); err != nil {
		t.Fatal(err)
	}
	in := runInput{sessionID: sid, execID: execID}
	seen := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 20), in, progress.New(), "search", `{}`, "c-1", func() domain.Result {
		return domain.Result{Output: "evidence 417"}
	})
	if seen != "error: could not persist the approved result view" {
		t.Fatalf("save failure not surfaced as paired error: %q", seen)
	}
	rows := toolRows(t, a, sid)
	if len(rows) != 1 || rows[0].Content != "evidence 417" {
		t.Fatalf("audit row missing or altered: %+v", rows)
	}
	if _, err := a.st.ReadApprovedMessage(context.Background(), sid, execID, false, rows[0].ID, 0); !errors.Is(err, store.ErrMessageUnreadable) {
		t.Fatalf("a reference was minted despite the failed save: %v", err)
	}
}

// TestGetMessageToolReopensWithoutReplay: the model-facing reader returns the
// approved page by ID and the original tool is not executed again.
func TestGetMessageToolReopensWithoutReplay(t *testing.T) {
	t.Parallel()
	const sid = "get-message-tool"
	a := newADKDelegating(t, &routingGenerator{}, nil)
	execID, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	in := runInput{sessionID: sid, execID: execID}
	if _, err := a.st.Append(store.Message{ID: "intent-1", SessionID: sid, ExecutionID: execID, Role: "assistant", ToolCalls: `[{"ID":"c-1","Function":{"Name":"search","Arguments":"{}"}}]`}); err != nil {
		t.Fatal(err)
	}
	runs := 0
	a.executeTool(t.Context(), make(chan domain.TimelineEvent, 20), in, progress.New(), "search", `{}`, "c-1", func() domain.Result {
		runs++
		return domain.Result{Output: "figure 417 from the revision"}
	})
	rows := toolRows(t, a, sid)
	var emitted []string
	tl := getMessageTool{base: &sessionStateTools{actor: domain.Actor{SessionID: sid, ExecutionID: execID}, emit: func(_ domain.TimelineEventKind, s string) { emitted = append(emitted, s) }}, reader: a.st, session: sid}
	res := tl.Exec(context.Background(), `{"id":"`+rows[0].ID+`"}`)
	if res.Err != nil || !strings.Contains(res.Output, "figure 417") || !strings.Contains(res.Output, `"counterpart_id"`) {
		t.Fatalf("reader did not return the approved page: %v %s", res.Err, res.Output)
	}
	if runs != 1 {
		t.Fatalf("reading replayed the tool: %d runs", runs)
	}
	if res := tl.Exec(context.Background(), `{"id":"nope"}`); !errors.Is(res.Err, store.ErrMessageUnreadable) || !res.Failed {
		t.Fatalf("unknown id not refused: %v", res.Err)
	}
	for _, line := range emitted {
		if strings.Contains(line, "figure 417") {
			t.Fatalf("page body leaked into telemetry: %q", line)
		}
	}
	if !strings.HasPrefix(getMessageToolName, reservedToolPrefix) {
		t.Fatal("reader name is not reserved")
	}
	if qualifyingWorkTool(getMessageToolName) {
		t.Fatal("reader counted as research evidence")
	}
}

// TestFeedReadIsNotSavedAsReadersApprovedProjection: a peer's post body that
// arrives through read_feed must not become the reader's own approved
// result, or a later post excerpt could cite it as reader-owned and bypass
// the source's promotion restriction (review P1).
func TestFeedReadIsNotSavedAsReadersApprovedProjection(t *testing.T) {
	t.Parallel()
	const sid = "feedread-provenance"
	a := newADKDelegating(t, &routingGenerator{}, nil)
	execID, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	in := runInput{sessionID: sid, execID: execID}
	peer, err := a.st.CreateChildExecution(sid, execID, "peer")
	if err != nil {
		t.Fatal(err)
	}
	writer := a.st.SessionStateOf().Writer(nil)
	if _, err = writer.Post(t.Context(), domain.Actor{SessionID: sid, ExecutionID: peer, Agent: "peer"}, domain.PostRequest{Claim: "PEER finding 439"}); err != nil {
		t.Fatal(err)
	}
	actor := domain.Actor{SessionID: sid, ExecutionID: execID, Agent: "root", Orchestrator: true}
	page, err := writer.ReadFeed(t.Context(), actor, peer, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"feed": peer})
	if err != nil {
		t.Fatal(err)
	}
	seen := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 20), in, progress.New(), readFeedToolName, string(args), "c-feed", func() domain.Result {
		return domain.Result{Output: string(body)}
	})
	if !strings.Contains(seen, "PEER finding 439") {
		t.Fatalf("feed read did not return its page: %q", seen)
	}
	rows := toolRows(t, a, sid)
	if len(rows) != 1 {
		t.Fatalf("expected one tool row, got %d", len(rows))
	}
	replay, err := a.st.ExactRootWindow(t.Context(), sid, execID, 100, exactHistoryMaxBytes)
	if err != nil || len(replay) != 1 {
		t.Fatalf("feed snapshot: %+v %v", replay, err)
	}
	if err := a.replayDelegations(t.Context(), in, replay); err != nil || replay[0].Content != seen {
		t.Fatalf("authorized feed replay: %+v %v", replay, err)
	}
	// The read result has NO approved projection: get_message_by_id refuses it.
	if _, err := a.st.ReadApprovedMessage(context.Background(), sid, execID, false, rows[0].ID, 0); !errors.Is(err, store.ErrMessageUnreadable) {
		t.Fatalf("feed read saved as the reader's approved projection: %v", err)
	}
	// And the verifier refuses to cite it as reader-owned.
	ok, _ := a.st.NewApprovedViewVerifier().VerifyExcerpt(context.Background(), domain.Actor{SessionID: sid, ExecutionID: execID}, rows[0].ID, "PEER finding 439")
	if ok {
		t.Fatal("verifier accepted a peer's post as the reader's own approved view")
	}
}

// TestPinStreamsCommittedFrame: curation publishes the exact committed
// frame, so live and replayed pin events match.
func TestPinStreamsCommittedFrame(t *testing.T) {
	t.Parallel()
	const sid = "pin-stream"
	a := newADKDelegating(t, &routingGenerator{}, nil)
	execID, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	orch := domain.Actor{SessionID: sid, ExecutionID: execID, Orchestrator: true, Agent: "root"}
	w := a.st.SessionStateOf().Writer(nil)
	p, err := w.Post(context.Background(), orch, domain.PostRequest{Claim: "shared finding"})
	if err != nil {
		t.Fatal(err)
	}
	sp, err := w.Repost(context.Background(), orch, p.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	var published []domain.TimelineEvent
	set := sessionStateToolSet(w, orch, func(domain.TimelineEventKind, string) {}, nil, func(ev domain.TimelineEvent) { published = append(published, ev) }, nil)
	toolByName(set, pinToolName).Exec(context.Background(), `{"post_id":"`+sp.ID+`"}`)
	if len(published) != 1 || published[0].Kind != domain.EventPostPinned || published[0].SessionState == nil || published[0].SessionState.PostID != sp.ID {
		t.Fatalf("pin did not stream its committed frame: %+v", published)
	}
	// Replay yields the same metadata.
	events, _ := a.st.Events(sid, "", 50)
	var replayed bool
	for _, e := range events {
		if e.Kind == "post_pinned" && strings.Contains(e.Payload, sp.ID) {
			replayed = true
		}
	}
	if !replayed {
		t.Fatal("pin event not durable for replay")
	}
}

func TestBlockedFeedReadReplaysOnlyRefusal(t *testing.T) {
	t.Parallel()
	const sid = "blocked-feed-history"
	a := hookedAdapter(t, &routingGenerator{}, agentSnap, map[string]registry.HookSpec{
		"hide": {Event: domain.HookPostToolUse, Command: `if grep -q "SECRET-FEED"; then exit 2; fi`},
	})
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	in := runInput{sessionID: sid, execID: root}
	seen := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 20), in, progress.New(), readFeedToolName, `{"feed":"shared"}`, "blocked-feed", func() domain.Result { return domain.Result{Output: `{"posts":[{"claim":"SECRET-FEED"}]}`} })
	if !strings.Contains(seen, "feed result not approved") || strings.Contains(seen, "SECRET-FEED") {
		t.Fatalf("bad blocked result: %q", seen)
	}
	rows := toolRows(t, a, sid)
	if len(rows) != 1 {
		t.Fatalf("rows: %+v", rows)
	}
	if err = a.replayDelegations(t.Context(), in, rows); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rows[0].Content, "feed result not approved") || strings.Contains(rows[0].Content, "SECRET-FEED") {
		t.Fatal("raw blocked feed replayed")
	}
}
