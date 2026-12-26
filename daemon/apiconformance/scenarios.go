package apiconformance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

// Scenarios holds one entry per id in contracts/conformance-scenarios.json
// (TestManifestCoverage fails on an id without one, and on a scenario with no id).
var Scenarios = []Scenario{
	{ID: "health", Run: scenarioHealth},
	{ID: "health.memory-embeddings", Run: scenarioHealthMemory},
	{ID: "knowledge.types", Run: scenarioKnowledgeTypes},
	{ID: "memory.search", Run: scenarioMemorySearch},
	{ID: "knowledge.entities", Run: scenarioKnowledgeEntities},
	{ID: "knowledge.relationship", Run: scenarioKnowledgeRelationship},
	{ID: "distillation.status", Run: scenarioDistillationStatus},
	{ID: "memory.forget", Run: scenarioForget},
	{ID: "knowledge.paths", Run: scenarioKnowledgePaths},
	{ID: "knowledge.graph", Run: scenarioKnowledgeGraph},
	{ID: "memory.dream", Run: scenarioDream},
	{ID: "memory.flagged", Run: scenarioFlagged},
	{ID: "memory.proposals", Run: scenarioProposals},
	{ID: "knowledge.merge", Run: scenarioMerge}, // folds a seeded entity: after everything that reads them
	{ID: "wards.list", Run: scenarioWardsList, NeedsVault: true},
	{ID: "wards.unwired", Run: scenarioWardsUnwired, NeedsNoVault: true, DaemonOnly: true},
	{ID: "wards.leave-and-delete", Run: scenarioWardsLeaveAndDelete, NeedsVault: true, ProductOnly: true},
	{ID: "sessions.list", Run: scenarioSessionsList},
	{ID: "sessions.create", Run: scenarioSessionsCreate},
	{ID: "sessions.get", Run: scenarioSessionsGet},
	{ID: "sessions.state", Run: scenarioSessionsState},
	{ID: "transcript.paging", Run: scenarioTranscriptPaging},
	{ID: "preferences.get-reserves", Run: scenarioPreferencesGetReserves},
	{ID: "preferences.put-409", Run: scenarioPreferencesPut409},
	{ID: "models.list", Run: scenarioModelsList},
	{ID: "models.catalog-refresh", Run: scenarioCatalogRefreshDisabled},
	{ID: "chat.send.provider-failure", Run: scenarioChatSendProviderFailure},
	{ID: "chat.stream.provider-failure", Run: scenarioChatStreamProviderFailure},
	{ID: "chat.cached-tokens", Run: scenarioChatCachedTokens},
	{ID: "chat.skill-load", Run: scenarioChatSkillLoad},
	{ID: "chat.skill-pick", Run: scenarioChatSkillPick},
	{ID: "research.skill-load", Run: scenarioResearchSkillLoad},
	{ID: "chat.skill-suggest", Run: scenarioChatSkillSuggest},
	{ID: "chat.skill-read", Run: scenarioChatSkillRead},
	// the shell is the product's: a skill's script runs there, never on the headless daemon
	{ID: "chat.skill-run", Run: scenarioChatSkillRun, ProductOnly: true},
	{ID: "skills.suggestions", Run: scenarioSkillsSuggestions},
	{ID: "events.opens", Run: scenarioEventsOpens},
	{ID: "events.unknown-session", Run: scenarioEventsUnknownSession},
	{ID: "session.warden-marker", Run: scenarioSessionWardenMarker, NeedsVault: true},
	{ID: "sessions.cursor", Run: scenarioSessionsCursor},
	// a build-configuration scenario (23): no client half in the manifest, like wards.unwired
	{ID: "research.one-schema-run", Run: scenarioResearchOneSchema, DaemonOnly: true, ProductOnly: true},
	{ID: "research.shell-by-default", Run: scenarioResearchShellByDefault, DaemonOnly: true, ProductOnly: true},
	{ID: "research.delegated-review", Run: scenarioResearchDelegation, DaemonOnly: true, ProductOnly: true},
	{ID: "research.mcp-url-server", Run: scenarioResearchMcpUrlServer, DaemonOnly: true, ProductOnly: true},
	{ID: "chat.one-schema-run", Run: scenarioChatOneSchema, DaemonOnly: true, ProductOnly: true},
	{ID: "chat.shell-by-default", Run: scenarioChatShellByDefault, DaemonOnly: true, ProductOnly: true},
	{ID: "agents.crud", Run: scenarioAgentsCRUD, DaemonOnly: true},
	{ID: "agents.dollar-lifecycle", Run: scenarioAgentsDollarLifecycle, DaemonOnly: true, ProductOnly: true},
}

// scenarioHealthMemory (memory-recall-embeddings D-E1): a fresh home has
// no model cache, so the producer is off with the cold_cache code and
// the configured model is named — clients branch on the code, never on
// free text.
func scenarioHealthMemory(ctx context.Context, d *Driver) error {
	r, err := d.Client.GetHealthWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("%w", err)
	}
	if r.JSON200 == nil || r.JSON200.Memory == nil {
		return fmt.Errorf("health carries no memory state: %+v", r.JSON200)
	}
	e := r.JSON200.Memory.Embeddings
	if e.Producer != "off" || e.Reason != "cold_cache" || e.Model == "" || e.Pending < 0 {
		return fmt.Errorf("memory.embeddings = %+v", e)
	}
	return nil
}

// scenarioKnowledgeTypes (knowledge-ontology D-O10): the registry lists
// its seed roots with definitions; a proposal is created by the trusted
// path (three matching sessions through a scripted apply are the real
// route — here the daemon's own registry has the roots, so the decision
// is exercised on a proposal the scenario can make: none exists in a
// fresh home, so the scenario asserts the list, the detail, a 404, the
// protected-root 409 and the stale-revision 409 — the decision path
// without needing a proposal).
func scenarioKnowledgeTypes(ctx context.Context, d *Driver) error {
	kind := c.ListKnowledgeTypesParamsKindEntity
	r, err := d.Client.ListKnowledgeTypesWithResponse(ctx, &c.ListKnowledgeTypesParams{Kind: &kind})
	if err != nil {
		return fmt.Errorf("%w", err)
	}
	if r.JSON200 == nil || len(r.JSON200.Items) != 10 { // the entity roots: seven seeds + document, event, claim (knowledge-graph B5)
		return fmt.Errorf("entity roots = %+v", r.JSON200)
	}
	for _, t := range r.JSON200.Items {
		if t.Definition == "" || t.Key == "" || t.Id != "entity:"+t.Key || t.Status != c.KnowledgeTypeStatusAccepted {
			return fmt.Errorf("seed root %+v", t)
		}
	}
	g, err := d.Client.GetKnowledgeTypeWithResponse(ctx, "entity:tool")
	if err != nil || g.JSON200 == nil || g.JSON200.Type.Definition == "" {
		return fmt.Errorf("detail: %+v (%w)", g, err)
	}
	if n, err := d.Client.GetKnowledgeTypeWithResponse(ctx, "entity:nope"); err != nil || n.JSON404 == nil {
		return fmt.Errorf("unknown type must be 404: %+v (%w)", n, err)
	}
	// a seed root cannot be retired: the typed 409
	p, err := d.Client.DecideKnowledgeTypeWithResponse(ctx, "entity:tool", c.KnowledgeTypeDecision{ExpectedRevision: 1, Action: c.KnowledgeTypeDecisionAction("retire")})
	if err != nil || p.JSON409 == nil || p.JSON409.Code != c.KnowledgeTypeConflictCode("protected_root") {
		return fmt.Errorf("protected root: %+v (%w)", p, err)
	}
	// a stale revision: the typed 409 with the current one
	p, err = d.Client.DecideKnowledgeTypeWithResponse(ctx, "entity:tool", c.KnowledgeTypeDecision{ExpectedRevision: 99, Action: c.KnowledgeTypeDecisionAction("retire")})
	if err != nil || p.JSON409 == nil || p.JSON409.Code != c.KnowledgeTypeConflictCode("stale_revision") || p.JSON409.CurrentRevision == nil || *p.JSON409.CurrentRevision != 1 {
		return fmt.Errorf("stale revision: %+v (%w)", p, err)
	}
	// relations are listed too (the vocabulary the distiller has been using)
	rk := c.ListKnowledgeTypesParamsKindRelation
	if rr, err := d.Client.ListKnowledgeTypesWithResponse(ctx, &c.ListKnowledgeTypesParams{Kind: &rk}); err != nil || rr.JSON200 == nil || len(rr.JSON200.Items) != 25 { // the relation roots: ten seeds + fifteen (knowledge-graph B5)
		return fmt.Errorf("relation roots: %+v (%w)", rr, err)
	}
	return nil
}

func scenarioHealth(ctx context.Context, d *Driver) error {
	r, err := d.Client.GetHealthWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("%w", err)
	}
	if r.JSON200 == nil {
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	if r.JSON200.Service != "zbotd" || r.JSON200.Status != "ok" || r.JSON200.Version == "" {
		return fmt.Errorf("health = %+v", *r.JSON200)
	}
	return nil
}

func scenarioWardsList(ctx context.Context, d *Driver) error {
	r, err := d.Client.ListWardsWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("%w", err)
	}
	if r.JSON200 == nil {
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	want, err := filepath.Abs(filepath.Join(d.daemon.root, "vault"))
	if err != nil {
		return fmt.Errorf("vault path: %w", err)
	}
	got, err := filepath.Abs(r.JSON200.VaultRoot)
	if err != nil {
		return fmt.Errorf("vault_root %q: %w", r.JSON200.VaultRoot, err)
	}
	if got != want {
		return fmt.Errorf("vault_root = %q, want the fixture's %q", got, want)
	}
	return nil
}

func scenarioSessionsList(ctx context.Context, d *Driver) error {
	r, err := d.Client.ListSessionsWithResponse(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w", err)
	}
	if r.JSON200 == nil {
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	if r.JSON200.Sessions == nil {
		return fmt.Errorf("sessions = null, want an array (empty is fine)")
	}
	return nil
}

func scenarioSessionsCreate(ctx context.Context, d *Driver) error {
	title := "conformance"
	r, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil {
		return fmt.Errorf("%w", err)
	}
	if r.JSON201 == nil {
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	if r.JSON201.Id == "" || r.JSON201.Type != "research" {
		return fmt.Errorf("created = %+v", *r.JSON201)
	}
	return nil
}

func scenarioSessionsGet(ctx context.Context, d *Driver) error {
	title := "conformance get"
	created, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if created.JSON201 == nil {
		return fmt.Errorf("create: status %s", status(created.HTTPResponse))
	}
	r, err := d.Client.GetSessionWithResponse(ctx, created.JSON201.Id)
	if err != nil {
		return fmt.Errorf("get: %w", err)
	}
	if r.JSON200 == nil || r.JSON200.Id != created.JSON201.Id {
		return fmt.Errorf("get: status %s", status(r.HTTPResponse))
	}
	missing, err := d.Client.GetSessionWithResponse(ctx, "no-such-session")
	if err != nil {
		return fmt.Errorf("unknown id: %w", err)
	}
	if missing.JSON404 == nil || missing.JSON404.Code == "" {
		return fmt.Errorf("unknown id: status %s, typed 404 = %+v", status(missing.HTTPResponse), missing.JSON404)
	}
	return nil
}

func scenarioSessionsState(ctx context.Context, d *Driver) error {
	title := "conformance state"
	created, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if created.JSON201 == nil {
		return fmt.Errorf("create: status %s", status(created.HTTPResponse))
	}
	r, err := d.Client.GetSessionStateWithResponse(ctx, created.JSON201.Id)
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	if r.JSON200 == nil || r.JSON200.Session.Id != created.JSON201.Id {
		return fmt.Errorf("state: status %s", status(r.HTTPResponse))
	}
	return nil
}

func scenarioTranscriptPaging(ctx context.Context, d *Driver) error {
	title := "conformance transcript"
	created, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if created.JSON201 == nil {
		return fmt.Errorf("create: status %s", status(created.HTTPResponse))
	}
	sid := created.JSON201.Id
	page, err := d.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &sid})
	if err != nil {
		return fmt.Errorf("page 1: %w", err)
	}
	if page.JSON200 == nil {
		return fmt.Errorf("page 1: status %s", status(page.HTTPResponse))
	}
	if page.JSON200.Truncated {
		return fmt.Errorf("a fresh session's first page is truncated")
	}
	// after_seq past the end: an empty page, the cursor unchanged.
	huge := 1 << 30
	empty, err := d.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &sid, AfterSeq: &huge})
	if err != nil {
		return fmt.Errorf("page after the end: %w", err)
	}
	if empty.JSON200 == nil {
		return fmt.Errorf("page after the end: status %s", status(empty.HTTPResponse))
	}
	if len(empty.JSON200.Messages) != 0 || empty.JSON200.NextCursor != huge {
		return fmt.Errorf("after_seq ignored: %+v", *empty.JSON200)
	}
	// backward (web-replay-parity): a fresh session's last page is empty,
	// not truncated; both cursors together are a 400.
	zero := 0
	tail, err := d.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &sid, BeforeSeq: &zero})
	if err != nil {
		return fmt.Errorf("the last page of a fresh session: %w", err)
	}
	if tail.JSON200 == nil || tail.JSON200.Truncated || len(tail.JSON200.Messages) != 0 {
		return fmt.Errorf("the last page of a fresh session: status %s, %+v", status(tail.HTTPResponse), tail.JSON200)
	}
	both, err := d.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &sid, AfterSeq: &huge, BeforeSeq: &zero})
	if err != nil {
		return fmt.Errorf("both cursors: %w", err)
	}
	if both.JSON400 == nil || both.JSON400.Code != "invalid_request" {
		return fmt.Errorf("both cursors: status %s, typed 400 = %+v", status(both.HTTPResponse), both.JSON400)
	}
	return nil
}

func scenarioPreferencesGetReserves(ctx context.Context, d *Driver) error {
	r, err := d.Client.GetUiPreferencesWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("%w", err)
	}
	if r.JSON200 == nil {
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	if r.JSON200.Epoch == nil || *r.JSON200.Epoch < 1 {
		return fmt.Errorf("GET reserved no epoch: %+v", *r.JSON200)
	}
	if r.JSON200.Seq != nil {
		return fmt.Errorf("GET carried a seq (%d)", *r.JSON200.Seq)
	}
	doc, _ := UiPrefsFiles(d.daemon.home)
	if _, err := os.Stat(doc); err == nil {
		return errors.New("a GET wrote the preferences document")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat the preferences document: %w", err)
	}
	return nil
}

func scenarioPreferencesPut409(ctx context.Context, d *Driver) error {
	g, err := d.Client.GetUiPreferencesWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("get: %w", err)
	}
	if g.JSON200 == nil || g.JSON200.Epoch == nil {
		return fmt.Errorf("get: status %s", status(g.HTTPResponse))
	}
	var body c.PutUiPreferencesJSONRequestBody
	if err := json.Unmarshal([]byte(`{"layout":{"left_mode":"rail"},"appearance":{"theme":"graphite"}}`), &body); err != nil {
		return err
	}
	body.Epoch, body.Seq = *g.JSON200.Epoch, 1
	ok, err := d.Client.PutUiPreferencesWithResponse(ctx, body)
	if err != nil {
		return fmt.Errorf("the greater pair was refused: %w", err)
	}
	if ok.JSON200 == nil {
		return fmt.Errorf("the greater pair was refused: status %s", status(ok.HTTPResponse))
	}
	again, err := d.Client.PutUiPreferencesWithResponse(ctx, body)
	if err != nil {
		return fmt.Errorf("the same pair again: %w", err)
	}
	if again.JSON409 == nil || again.JSON409.Code != "stale_write" {
		return fmt.Errorf("the same pair again: status %s, typed 409 = %+v", status(again.HTTPResponse), again.JSON409)
	}
	return nil
}

func scenarioModelsList(ctx context.Context, d *Driver) error {
	r, err := d.Client.ListModelsWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("%w", err)
	}
	if r.JSON200 == nil {
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	if r.JSON200.Models == nil {
		return fmt.Errorf("models = null, want an array (empty without a provider)")
	}
	return nil
}

// scenarioChatSendProviderFailure: the sync send's 502 is the exchange
// itself — ChatExchangeFailure, `error` present and TYPED in a client
// generated from the contract (contract-parity closed the gap where the
// contract called it ProviderFailure and the decode came out empty).
func scenarioChatSendProviderFailure(ctx context.Context, d *Driver) error {
	r, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "nope/model-1", Text: "hello"})
	if err != nil {
		return fmt.Errorf("%w", err)
	}
	if r.JSON502 == nil {
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	// the persisted rows and cursor travel with the failure
	if len(r.JSON502.Messages) == 0 || r.JSON502.EndCursor < 1 {
		return fmt.Errorf("the 502 exchange lost its rows/cursor: %d rows, cursor %d", len(r.JSON502.Messages), r.JSON502.EndCursor)
	}
	// and the error is typed — a non-empty code and reason, decoded by the GENERATED client
	if r.JSON502.Error.Code == "" || r.JSON502.Error.Reason == "" || r.JSON502.Error.Message == "" {
		return fmt.Errorf("the typed 502 error is incomplete: %+v", r.JSON502.Error)
	}
	return nil
}

func scenarioEventsOpens(ctx context.Context, d *Driver) error {
	title := "conformance events"
	created, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if created.JSON201 == nil {
		return fmt.Errorf("create: status %s", status(created.HTTPResponse))
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	frames, errs, stop, err := d.Stream(ctx, created.JSON201.Id)
	if err != nil {
		return err
	}
	defer stop()
	select {
	case f, open := <-frames:
		if !open {
			return fmt.Errorf("the stream closed at once")
		}
		// The FIRST frame is the replay boundary's control frame for a fresh
		// session (nothing to replay): `event: replay_done`, count 0.
		if f.Event != "replay_done" {
			return fmt.Errorf("the first frame is %q, want the replay_done control frame", f.Event)
		}
		var done struct {
			Type        string `json:"type"`
			LastEventID string `json:"last_event_id"`
			Count       int    `json:"count"`
		}
		if err := json.Unmarshal([]byte(f.Data), &done); err != nil || done.Type != "replay_done" || done.Count != 0 || done.LastEventID != "" {
			if err != nil {
				return fmt.Errorf("the control frame's data does not decode: %w (%s)", err, f.Data)
			}
			return fmt.Errorf("the control frame = %+v, want type replay_done, count 0, no last id", done)
		}
	case err := <-errs:
		return fmt.Errorf("the stream failed: %w", err)
	case <-time.After(300 * time.Millisecond):
		// open and idle: exactly the contract for a quiet session
	}
	if r, err := d.Client.GetHealthWithResponse(ctx); err != nil || r.JSON200 == nil {
		return fmt.Errorf("the daemon is not healthy with a stream open: %w (status %s)", err, status(r.HTTPResponse))
	}
	return nil
}

// status names a response for messages.
func status(r *http.Response) string {
	if r == nil {
		return "?"
	}
	return r.Status
}

// scenarioChatStreamProviderFailure exercises the STREAMING send the web
// client uses: a 200 text/event-stream whose terminal exchange frame
// carries the provider failure as `error` — asserted on the wire, decoded
// with the sse package (the generated …WithResponse variant would block).
func scenarioChatStreamProviderFailure(ctx context.Context, d *Driver) error {
	res, err := d.Raw.StreamChatMessage(ctx, c.SendChatMessageJSONRequestBody{Model: "nope/model-1", Text: "hello"})
	if err != nil {
		return fmt.Errorf("open the chat stream: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the chat stream answered %s", res.Status)
	}
	frames := make(chan sse.Frame, 64)
	errs := make(chan error, 1)
	go func() {
		errs <- sse.Stream(ctx, res.Body, frames)
		close(frames)
	}()
	var terminal *c.ChatExchange
	for f := range frames {
		if f.Event != "chat_exchange" {
			continue
		}
		var ex c.ChatExchange
		if err := json.Unmarshal([]byte(f.Data), &ex); err == nil {
			terminal = &ex
		}
	}
	if err := <-errs; err != nil {
		return fmt.Errorf("the chat stream ended: %w", err)
	}
	if terminal == nil || terminal.Error == nil {
		return fmt.Errorf("the stream's terminal exchange carried no provider error")
	}
	return nil
}
