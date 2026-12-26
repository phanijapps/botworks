package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"zbot/zh/domain"
)

// sessionStateToolNames are the four model-facing session-state tools. All
// go through the normal tool plane and hooks; all are denied by `tools: []`
// because they live in the engine's extras, gated by the inherited allowlist.
const (
	postToolName        = reservedToolPrefix + "post"
	repostToolName      = reservedToolPrefix + "repost"
	readFeedToolName    = reservedToolPrefix + "read_feed"
	grantFollowToolName = reservedToolPrefix + "grant_follow"
	pinToolName         = reservedToolPrefix + "pin"
	closeToolName       = reservedToolPrefix + "close"
)

var sessionStateToolNames = map[string]bool{postToolName: true, repostToolName: true, readFeedToolName: true, grantFollowToolName: true, pinToolName: true, closeToolName: true}

// sessionStateTools adapts domain.SessionState into the tool plane for one
// run. The actor is derived from the run, never from arguments, so a reader
// can never name an owner or read a feed it was not admitted to.
type sessionStateTools struct {
	state  domain.SessionState
	actor  domain.Actor
	emit   emitFunc
	verify domain.ExcerptVerifier // nil = excerpts refused
	// publish streams the event committed by a write onto the bus, after
	// the transaction has succeeded (constitution rule 4: every mutation is
	// observable). nil = no live streaming (replay still carries the row).
	publish func(domain.TimelineEvent)
	// onMutation is invoked after a write commits and its frame is streamed.
	onMutation func(sessionID string)
}

// streamCommitted publishes the event a backend just committed, when the
// backend can report it. The frame reuses the committed row's ID so live and
// replayed frames correlate.
func (b *sessionStateTools) streamCommitted() {
	if b.publish == nil {
		return
	}
	c, ok := b.state.(domain.EventCommitter)
	if !ok {
		return
	}
	ev, ok := c.LastEvent()
	if !ok {
		return
	}
	// Publish the committed frame verbatim: same ID, attribution, kind,
	// session-state payload and timestamp as the durable row, so live and
	// replayed frames are identical (Pin/Close included).
	b.publish(ev)
	if b.onMutation != nil {
		b.onMutation(ev.SessionID)
	}
}

// postTool writes a structured post to the actor's own feed.
type postTool struct{ base *sessionStateTools }

func (postTool) Def() domain.Def {
	return domain.Def{
		Name:        postToolName,
		Description: "Record a finding or note in YOUR OWN feed. Other agents see it only if you repost it or they follow you. Keep the claim short. Excerpts must be exact substrings of the approved result they cite. Free text is not screened; do not paste denied output.",
		ParamsJSON:  `{"type":"object","properties":{"claim":{"type":"string","description":"short statement"},"refs":{"type":"array","items":{"type":"string"},"description":"approved result references or post IDs this cites"},"excerpts":{"type":"array","items":{"type":"object","properties":{"ref":{"type":"string"},"text":{"type":"string"}},"required":["ref","text"]}}},"required":["claim"]}`,
	}
}

func (p postTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var req domain.PostRequest
	if err := json.Unmarshal([]byte(argsJSON), &req); err != nil {
		return domain.Result{Err: fmt.Errorf("post: arguments: %w", err)}
	}
	post, err := p.base.state.Post(ctx, p.base.actor, req)
	if err != nil {
		return domain.Result{Err: err, Failed: true}
	}
	p.base.streamCommitted()
	return domain.Result{Output: fmt.Sprintf("Posted %s to your feed.", post.ID)}
}

// repostTool promotes a post into the shared feed.
type repostTool struct{ base *sessionStateTools }

func (repostTool) Def() domain.Def {
	return domain.Def{
		Name:        repostToolName,
		Description: "Promote a post into the SHARED feed every agent in this session reads. You may repost your own posts; the orchestrator may repost anyone's. Add a short note when the finding needs framing.",
		ParamsJSON:  `{"type":"object","properties":{"post_id":{"type":"string"},"note":{"type":"string"}},"required":["post_id"]}`,
	}
}

func (r repostTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var args struct {
		PostID string `json:"post_id"`
		Note   string `json:"note"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || args.PostID == "" {
		return domain.Result{Err: errors.New("repost: post_id required"), Failed: true}
	}
	staged, ok := r.base.state.(interface {
		PrepareRepost(context.Context, domain.Actor, string, string) (string, string, error)
		CommitRepost(context.Context, domain.Actor, string, string, string) (domain.Post, error)
	})
	if !ok {
		return domain.Result{Err: errors.New("repost: safe staging unavailable"), Failed: true}
	}
	source, candidate, err := staged.PrepareRepost(ctx, r.base.actor, args.PostID, args.Note)
	if err != nil {
		return domain.Result{Err: err, Failed: true}
	}
	// Promotion becomes visible only after PostToolUse approves it. This
	// prevents other children from reading a denied repost during the hook.
	return domain.Result{Output: candidate, AfterApproval: func() (string, error) {
		post, err := staged.CommitRepost(ctx, r.base.actor, args.PostID, args.Note, source)
		if err != nil {
			return "", err
		}
		r.base.streamCommitted()
		return fmt.Sprintf("Reposted %s as shared post %s.", args.PostID, post.ID), nil
	}}
}

// readFeedTool returns one bounded page of a feed the actor may read.
type readFeedTool struct{ base *sessionStateTools }

func (readFeedTool) Def() domain.Def {
	return domain.Def{
		Name:        readFeedToolName,
		Description: "Read one page of a feed, newest first: \"shared\" for the session record, your own execution ID, or a peer's execution ID you follow. Each page names the next cursor; stop when it is empty. Reads never return another agent's private feed without a follow.",
		ParamsJSON:  `{"type":"object","properties":{"feed":{"type":"string"},"before":{"type":"string","description":"cursor from the previous page"},"limit":{"type":"integer","description":"1-100, default 50"}},"required":["feed"]}`,
	}
}

func (r readFeedTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var args struct {
		Feed   string `json:"feed"`
		Before string `json:"before"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || args.Feed == "" {
		return domain.Result{Err: errors.New("read_feed: feed required"), Failed: true}
	}
	page, err := r.base.state.ReadFeed(ctx, r.base.actor, args.Feed, args.Before, args.Limit)
	if err != nil {
		// Metadata only: never a body in telemetry.
		r.base.emit(domain.EventAgentStep, "engine: read_feed denied")
		return domain.Result{Err: errors.New("read_feed: unavailable"), Failed: true}
	}
	r.base.emit(domain.EventAgentStep, fmt.Sprintf("engine: read_feed page=%d allowed", len(page.Posts)))
	out, _ := json.Marshal(page)
	return domain.Result{Output: string(out)}
}

// grantFollowTool lets a feed's owner admit a follower. The owner is the
// authenticated caller; the reader names only the recipient.
type grantFollowTool struct{ base *sessionStateTools }

func (grantFollowTool) Def() domain.Def {
	return domain.Def{
		Name:        grantFollowToolName,
		Description: "Let another execution in this session read YOUR feed. Name the recipient's execution ID; you cannot grant access to anyone else's feed. The grant lasts for this session and is not inherited.",
		ParamsJSON:  `{"type":"object","properties":{"recipient_execution_id":{"type":"string"}},"required":["recipient_execution_id"]}`,
	}
}

func (g grantFollowTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var args struct {
		Recipient string `json:"recipient_execution_id"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || args.Recipient == "" {
		return domain.Result{Err: errors.New("grant_follow: recipient_execution_id required"), Failed: true}
	}
	if err := g.base.state.GrantFollow(ctx, g.base.actor, args.Recipient); err != nil {
		return domain.Result{Err: err, Failed: true}
	}
	g.base.streamCommitted()
	return domain.Result{Output: fmt.Sprintf("Granted %s a follow on your feed.", args.Recipient)}
}

// pinTool / closeTool let the ORCHESTRATOR curate the shared feed; the store
// refuses anyone else. Like every mutation, the committed frame is streamed.
type pinTool struct{ base *sessionStateTools }

func (pinTool) Def() domain.Def {
	return domain.Def{Name: pinToolName, Description: "Pin a post in the SHARED feed so readers see it first. Orchestrator only.",
		ParamsJSON: `{"type":"object","properties":{"post_id":{"type":"string"}},"required":["post_id"]}`}
}

func (p pinTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var args struct {
		PostID string `json:"post_id"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || args.PostID == "" {
		return domain.Result{Err: errors.New("pin: post_id required"), Failed: true}
	}
	if err := p.base.state.Pin(ctx, p.base.actor, args.PostID); err != nil {
		return domain.Result{Err: err, Failed: true}
	}
	p.base.streamCommitted()
	return domain.Result{Output: fmt.Sprintf("Pinned %s.", args.PostID)}
}

type closeTool struct{ base *sessionStateTools }

func (closeTool) Def() domain.Def {
	return domain.Def{Name: closeToolName, Description: "Close a post in the SHARED feed, optionally naming the post that supersedes it. Orchestrator only.",
		ParamsJSON: `{"type":"object","properties":{"post_id":{"type":"string"},"superseded_by":{"type":"string"}},"required":["post_id"]}`}
}

func (c closeTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var args struct {
		PostID       string `json:"post_id"`
		SupersededBy string `json:"superseded_by"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || args.PostID == "" {
		return domain.Result{Err: errors.New("close: post_id required"), Failed: true}
	}
	if err := c.base.state.Close(ctx, c.base.actor, args.PostID, args.SupersededBy); err != nil {
		return domain.Result{Err: err, Failed: true}
	}
	c.base.streamCommitted()
	return domain.Result{Output: fmt.Sprintf("Closed %s.", args.PostID)}
}

// sessionStateToolSet returns the feed tools bound to one run's actor. Pin
// and close are included only for the orchestrator; the store is the final
// gate either way.
func sessionStateToolSet(state domain.SessionState, actor domain.Actor, emit emitFunc, verify domain.ExcerptVerifier, publish func(domain.TimelineEvent), onMutation func(string)) []domain.Tool {
	base := &sessionStateTools{state: state, actor: actor, emit: emit, verify: verify, publish: publish, onMutation: onMutation}
	set := []domain.Tool{postTool{base}, repostTool{base}, readFeedTool{base}, grantFollowTool{base}}
	if actor.Orchestrator {
		set = append(set, pinTool{base}, closeTool{base})
	}
	return set
}

// isSessionStateTool reports whether name belongs to this set (so the
// plane can reserve the names and the evidence policy can exclude them).
func isSessionStateTool(name string) bool { return sessionStateToolNames[strings.TrimSpace(name)] }
