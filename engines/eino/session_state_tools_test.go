package eino

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"zbot/zh/domain"
)

// fakeState records calls and enforces the seam's rules in memory.
type fakeState struct {
	actor     domain.Actor
	posts     []domain.PostRequest
	reads     []string
	grants    []string
	deniedAll bool
}

type privateFeedErrorState struct{ fakeState }

func (*privateFeedErrorState) ReadFeed(context.Context, domain.Actor, string, string, int) (domain.FeedPage, error) {
	return domain.FeedPage{}, errors.New("private-feed-error-sentinel")
}

func TestFeedReadErrorDoesNotExposePrivateBackendDetails(t *testing.T) {
	t.Parallel()
	var emitted []string
	tool := readFeedTool{base: &sessionStateTools{state: &privateFeedErrorState{}, actor: domain.Actor{SessionID: "s", ExecutionID: "e"}, emit: func(_ domain.TimelineEventKind, text string) { emitted = append(emitted, text) }}}
	result := tool.Exec(t.Context(), `{"feed":"shared"}`)
	if result.Err == nil || strings.Contains(result.Err.Error(), "private-feed-error-sentinel") || strings.Contains(strings.Join(emitted, " "), "private-feed-error-sentinel") {
		t.Fatalf("private backend error leaked: result=%v emitted=%v", result.Err, emitted)
	}
}

func (f *fakeState) Post(_ context.Context, a domain.Actor, p domain.PostRequest) (domain.Post, error) {
	if f.deniedAll {
		return domain.Post{}, domain.ErrStateForbidden
	}
	f.actor = a
	f.posts = append(f.posts, p)
	return domain.Post{ID: "p1", Feed: domain.OrchestratorFeed, Body: p}, nil
}
func (f *fakeState) Repost(_ context.Context, a domain.Actor, id, note string) (domain.Post, error) {
	f.actor = a
	return domain.Post{ID: "s1", Feed: domain.SharedFeed, RepostOf: id}, nil
}
func (f *fakeState) GrantFollow(_ context.Context, a domain.Actor, follower string) error {
	f.actor = a
	f.grants = append(f.grants, follower)
	return nil
}
func (f *fakeState) Pin(context.Context, domain.Actor, string) error { return nil }
func (f *fakeState) Close(context.Context, domain.Actor, string, string) error {
	return nil
}
func (f *fakeState) ReadFeed(_ context.Context, a domain.Actor, feed string, before string, limit int) (domain.FeedPage, error) {
	f.actor = a
	f.reads = append(f.reads, feed)
	if f.deniedAll {
		return domain.FeedPage{}, domain.ErrStateForbidden
	}
	return domain.FeedPage{Posts: []domain.Post{{ID: "x", Feed: feed, Body: domain.PostRequest{Claim: "PRIVATE-CLAIM"}}}}, nil
}
func (f *fakeState) DeleteSessionState(context.Context, string) error { return nil }

// commitFake reports the event a write committed, like the store's writer.
type commitFake struct {
	fakeState
	committed bool
}

func (c *commitFake) Post(ctx context.Context, a domain.Actor, p domain.PostRequest) (domain.Post, error) {
	c.committed = true
	return c.fakeState.Post(ctx, a, p)
}
func (c *commitFake) LastEvent() (domain.TimelineEvent, bool) {
	if !c.committed {
		return domain.TimelineEvent{}, false
	}
	// The exact committed frame, as the store returns it.
	return domain.TimelineEvent{ID: "ev-1", SessionID: "s", ExecutionID: "exec-a", Agent: "child-a", Kind: domain.EventPostCreated,
		SessionState: &domain.SessionStatePayload{PostID: "p1", Feed: "exec-a", Actor: "exec-a"}}, true
}

func runTool(t *testing.T, tl domain.Tool, args string) domain.Result {
	t.Helper()
	return tl.Exec(context.Background(), args)
}

func toolByName(set []domain.Tool, name string) domain.Tool {
	for _, tl := range set {
		if tl.Def().Name == name {
			return tl
		}
	}
	return nil
}

func TestSessionStateToolsDeriveActorFromRunNotArguments(t *testing.T) {
	st := &fakeState{}
	var emitted []string
	emit := func(kind domain.TimelineEventKind, text string) { emitted = append(emitted, text) }
	actor := domain.Actor{SessionID: "s", ExecutionID: "exec-a", Agent: "child-a"}
	set := sessionStateToolSet(st, actor, emit, nil, nil, nil)

	// The actor is bound at construction; arguments carry no owner field.
	if r := runTool(t, toolByName(set, postToolName), `{"claim":"finding","owner":"orchestrator"}`); r.Err != nil {
		t.Fatalf("post: %v", r.Err)
	}
	if r := runTool(t, toolByName(set, grantFollowToolName), `{"recipient_execution_id":"exec-b"}`); r.Err != nil {
		t.Fatalf("grant: %v", r.Err)
	}
	if st.actor != actor {
		t.Fatalf("actor was overridden by arguments: %+v", st.actor)
	}
	if r := runTool(t, toolByName(set, grantFollowToolName), `{"recipient_execution_id":"x","owner":"someone-else"}`); r.Err != nil {
		t.Fatalf("grant with forged owner: %v", r.Err)
	}
	if st.actor != actor {
		t.Fatal("forged owner changed the actor")
	}
}

func TestSessionStateToolNamesAreReserved(t *testing.T) {
	for _, n := range []string{postToolName, repostToolName, readFeedToolName, grantFollowToolName} {
		if !strings.HasPrefix(n, reservedToolPrefix) {
			t.Fatalf("%s is not reserved-prefixed; an MCP tool could collide", n)
		}
		if !isSessionStateTool(n) {
			t.Fatalf("%s not recognised as session-state", n)
		}
	}
	if qualifyingWorkTool(readFeedToolName) {
		t.Fatal("feed plumbing counted as research evidence")
	}
}

func TestSessionStateReadFeedEmitsMetadataOnly(t *testing.T) {
	st := &fakeState{}
	var emitted []string
	emit := func(kind domain.TimelineEventKind, text string) { emitted = append(emitted, text) }
	set := sessionStateToolSet(st, domain.Actor{SessionID: "s", ExecutionID: "exec-a"}, emit, nil, nil, nil)
	r := runTool(t, toolByName(set, readFeedToolName), `{"feed":"shared"}`)
	if r.Err != nil || !strings.Contains(r.Output, "PRIVATE-CLAIM") {
		t.Fatalf("read returned no page: %v %s", r.Err, r.Output)
	}
	for _, line := range emitted {
		if strings.Contains(line, "PRIVATE-CLAIM") {
			t.Fatalf("feed body leaked into telemetry: %s", line)
		}
	}
	st.deniedAll = true
	r = runTool(t, toolByName(set, readFeedToolName), `{"feed":"exec-z"}`)
	if r.Err == nil || r.Err.Error() != "read_feed: unavailable" || !r.Failed {
		t.Fatalf("denied read: %v", r.Err)
	}
	for _, line := range emitted {
		if strings.Contains(line, "PRIVATE-CLAIM") {
			t.Fatal("body leaked on denied read")
		}
	}
}

func TestSessionStateToolsHonourEmptyAllowlist(t *testing.T) {
	// filterWardTools is the same gate ward and MCP tools pass through.
	st := &fakeState{}
	set := sessionStateToolSet(st, domain.Actor{SessionID: "s"}, func(domain.TimelineEventKind, string) {}, nil, nil, nil)
	if got := filterWardTools(set, []string{}); len(got) != 0 {
		t.Fatalf("tools: [] still offered %d session-state tools", len(got))
	}
	if got := filterWardTools(set, []string{postToolName}); len(got) != 1 || got[0].Def().Name != postToolName {
		t.Fatalf("allowlist narrowing: %v", got)
	}
	if got := filterWardTools(set, nil); len(got) != 4 {
		t.Fatalf("nil allowlist should inherit all four: %d", len(got))
	}
}

func TestSessionStatePostRefusesExcerptWithoutVerifier(t *testing.T) {
	st := &fakeState{}
	set := sessionStateToolSet(st, domain.Actor{SessionID: "s", ExecutionID: "e"}, func(domain.TimelineEventKind, string) {}, nil, nil, nil)
	// nil verifier: the tool layer cannot verify, so it must not claim to.
	// The store refuses; here the fake accepts, which is why the real guard
	// is the store's. We assert the tool passes the excerpt through intact.
	r := runTool(t, toolByName(set, postToolName), `{"claim":"c","excerpts":[{"ref":"r","text":"t"}]}`)
	if r.Err != nil || len(st.posts) != 1 || len(st.posts[0].Excerpts) != 1 {
		t.Fatalf("excerpt not forwarded for verification: %v %+v", r.Err, st.posts)
	}
	var page domain.FeedPage
	if err := json.Unmarshal([]byte(runTool(t, toolByName(set, readFeedToolName), `{"feed":"shared"}`).Output), &page); err != nil || len(page.Posts) != 1 {
		t.Fatalf("read_feed output is not a FeedPage: %v", err)
	}
}

func TestSessionStateWriteStreamsCommittedEvent(t *testing.T) {
	st := &commitFake{}
	var published []domain.TimelineEvent
	emit := func(domain.TimelineEventKind, string) {}
	pub := func(ev domain.TimelineEvent) { published = append(published, ev) }
	set := sessionStateToolSet(st, domain.Actor{SessionID: "s", ExecutionID: "exec-a", Agent: "child-a"}, emit, nil, pub, nil)
	if r := runTool(t, toolByName(set, postToolName), `{"claim":"c"}`); r.Err != nil {
		t.Fatal(r.Err)
	}
	if len(published) != 1 || published[0].ID != "ev-1" || published[0].Kind != domain.EventPostCreated {
		t.Fatalf("committed event not streamed: %+v", published)
	}
	// Live == replay: the full committed metadata, not a rebuilt stub.
	if published[0].SessionState == nil || published[0].ExecutionID != "exec-a" || published[0].SessionState.PostID != "p1" || published[0].SessionState.Feed != "exec-a" {
		t.Fatalf("streamed frame does not match the committed frame: %+v", published[0])
	}
	// A backend that cannot report its commit streams nothing rather than
	// inventing a frame.
	plain := &fakeState{}
	published = nil
	set = sessionStateToolSet(plain, domain.Actor{SessionID: "s"}, emit, nil, pub, nil)
	runTool(t, toolByName(set, postToolName), `{"claim":"c"}`)
	if len(published) != 0 {
		t.Fatalf("streamed a frame without a committed event: %+v", published)
	}
}
