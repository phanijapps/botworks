package einohand

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/surface"
	"zbot/zh/domain"
)

const surfaceToolName = "ui_publish"

const surfaceImageExample = `karta ui publish --json '{"blocks":[{"component":"Image","title":"Option A","text":"Photo from the cited maker.","image":{"file":"option-a.jpg","alt":"Option A from the side"}},{"component":"Image","title":"Option B","text":"Photo from the cited listing.","image":{"file":"option-b.png","alt":"Option B from the front"}}]}'`

const surfaceGuide = `When a result benefits from a compact visual summary, optionally stage one card using a direct command:
karta ui publish --json '{"blocks":[{"component":"Summary","title":"Result","text":"Key finding"}]}'
Use at most eight blocks. Summary uses title and text. Metrics, Table, Timeline and Sources use title, columns and rows of strings. Chart uses chart:{kind:"bar" or "line",unit,labels,series:[{name,values:[number]}]}. Sticker uses sticker:"celebrate", "thanks", "thumbs-up" or "heart". Include relevant units and dates. Publish once when your evidence is ready, then write a self-contained answer.`

const surfaceImageGuide = `Image uses image:{file,alt,pins:[{x,y,label}]}. Pins are optional and use 0–1 coordinates. Verify that each source depicts the named option. Save the files in .attachments, then stage up to four Image blocks together in one publication call. Use PNG or JPEG, at most 4096 pixels per side, 8 MiB each and 16 MiB total. Keep captions short and identify missing or unverifiable photos in the written answer. Replace the example filenames:
` + surfaceImageExample

const surfaceInstructions = surfaceGuide + "\nImages come from the active ward's .attachments folder. " + surfaceImageGuide +
	"\nYou may also stage a card from Bash by including the literal command `karta ui publish --json …` in the shell step, including `--json @file` for a generated draft. Wait for the publication receipt before answering. Optionally pass review_execution_id for a completed companion in this run."

type stagedSurface struct {
	snapshot   *surface.Snapshot
	layouts    map[string]surface.Revision
	assets     []store.SurfaceAsset
	host       domain.WardHost
	reader     domain.WardAttachmentReader
	identity   domain.WardSourceIdentity
	loadAssets func(*surface.Snapshot) ([]store.SurfaceAsset, error)
}

func (s *stagedSurface) Def() domain.Def {
	return domain.Def{Name: surfaceToolName, Description: "Stage an optional read-only result card for this reply", ParamsJSON: `{"type":"object","properties":{"blocks":{"type":"array","items":{"type":"object"}},"review_execution_id":{"type":"string"},"layout_id":{"type":"string"},"values":{"type":"object"}}}`}
}

func (s *stagedSurface) Exec(_ context.Context, raw string) domain.Result {
	if s.snapshot != nil {
		return refusalText(CodeNotOffered, "a result card is already staged for this reply")
	}
	var draft surface.Draft
	if err := surface.Decode(raw, &draft); err != nil {
		return refusalText(CodeInvalidInput, "invalid result card: "+boundTo(err.Error(), 160))
	}
	var card surface.Snapshot
	var err error
	if draft.LayoutID != "" {
		layout, found := s.layouts[draft.LayoutID]
		if !found || len(draft.Blocks) > 0 {
			return refusalText(CodeNotOffered, "choose one offered layout with values, or supply blocks")
		}
		card, err = layout.Layout.Expand("", draft.Values)
		card.LayoutID, card.LayoutRevision = layout.ID, layout.Number
	} else {
		if len(draft.Values) > 0 {
			return refusalText(CodeInvalidInput, "values require a layout ID")
		}
		card, err = surface.Compile("", draft.Blocks)
	}
	if err != nil {
		return refusalText(CodeInvalidInput, err.Error())
	}
	loadAssets := s.loadAssets
	if loadAssets == nil {
		loadAssets = s.prepareWardAssets
	}
	assets, err := loadAssets(&card)
	if err != nil {
		return refusalText(CodeInvalidInput, err.Error())
	}
	card.ReviewID = draft.ReviewID
	const receipt = "Result card staged. Write the complete plain-text answer."
	return domain.Result{Output: receipt, AfterApproval: func() (string, error) {
		s.snapshot = &card
		s.assets = assets
		return receipt, nil
	}}
}

func (s *stagedSurface) prepareWardAssets(card *surface.Snapshot) ([]store.SurfaceAsset, error) {
	return prepareSurfaceAssets(card, func(file string) ([]byte, error) {
		unavailable := errors.New("image is unavailable in the active ward's .attachments folder")
		if s.reader == nil || s.identity.Ward == "" {
			return nil, unavailable
		}
		raw, err := s.reader.ReadWardAttachment(s.identity, file, imageMaxBytes)
		if err != nil {
			return nil, unavailable
		}
		return raw, nil
	})
}

func (e *Engine) offerSurface(in *driveInput, run *liveRun) {
	if !in.req.wantSurface || in.req.child || e.deps.Store == nil {
		return
	}
	session, err := e.deps.Store.Session(run.sessionID)
	if err != nil || session == nil || session.Agent != in.req.agent {
		return
	}
	run.surface = &stagedSurface{}
	if e.deps.WardHost != nil {
		host := e.deps.WardHost(run.sessionID)
		if reader, ok := host.(domain.WardAttachmentReader); ok {
			if identity, err := host.SourceIdentity(); err == nil && identity.Ward != "" && identity.Ward == session.Ward {
				run.surface.host, run.surface.reader, run.surface.identity = host, reader, identity
			}
		}
	}
	in.tools = append(in.tools, inventory([]domain.Tool{run.surface}, in.req.allow, in.req.localOnly)...)
	if offered(in.tools, surfaceToolName) {
		in.req.system += "\n\n" + surfaceInstructions
		e.offerLayouts(in, run.surface)
	}
}

func (r *liveRun) stageSurfaceAnswer(rc runScope, in driveInput, resp *schema.Message) bool {
	if r.surface == nil || r.surface.snapshot == nil || strings.TrimSpace(resp.Content) == "" {
		return false
	}
	m := store.Message{ID: newRowID("msg-assistant"), SessionID: rc.sessionID, ExecutionID: rc.execID, Role: "assistant", Agent: rc.agent,
		Content: resp.Content, Provider: in.provider.Name, Model: in.req.modelID}
	if u := usageOf(resp); u != nil {
		m.PromptTokens = sql.NullInt64{Int64: u.prompt, Valid: true}
		m.CompletionTokens = sql.NullInt64{Int64: u.completion, Valid: true}
	}
	r.surfaceAnswer = &m
	return true
}

func (e *Engine) commitSurface(ctx context.Context, rc runScope, run *liveRun, totals *schemaUsage) error {
	m := *run.surfaceAnswer
	card := *run.surface.snapshot
	card.Message.Create.ID = m.ID
	if card.ReviewID != "" {
		reviewerID := card.ReviewID
		card.ReviewID = ""
		if rc.delegator != nil {
			if c, ok := rc.delegator.own(reviewerID); ok && c.getState() == "completed" {
				if recorded, err := e.deps.Store.CompletedDelegation(rc.sessionID, rc.execID, reviewerID); err == nil && recorded {
					card.ReviewID = reviewerID
				}
			}
		}
	}
	raw, err := json.Marshal(card)
	if err != nil {
		return err
	}
	m.Surface = string(raw)
	evt := domain.TimelineEvent{ID: newEventID(), SessionID: rc.sessionID, ExecutionID: rc.execID, Agent: rc.agent, Kind: domain.EventSurfacePublished,
		SurfaceMessageID: m.ID, Text: "Result card published", Timestamp: time.Now().UTC()}
	payload, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	persist := func() error {
		event := store.Event{ID: evt.ID, SessionID: rc.sessionID, ExecutionID: rc.execID, Kind: string(evt.Kind),
			Payload: string(payload), CreatedAt: evt.Timestamp.Format(time.RFC3339Nano)}
		if rc.submissionRunID != "" {
			return e.deps.Store.CompleteSubmittedSurface(rc.submissionRunID, m, event, totals.prompt, totals.completion, run.surface.assets...)
		}
		return e.deps.Store.CompleteSurface(m, event, totals.prompt, totals.completion, run.surface.assets...)
	}
	if len(run.surface.assets) > 0 {
		err = run.surface.host.WithSourceCommitSameEpoch(run.surface.identity, func() error { return nil }, persist)
	} else {
		err = persist()
	}
	if err != nil {
		return err
	}
	if err := e.publish(ctx, evt); err != nil {
		e.emit(ctx, rc, domain.EventAgentStep, "engine: result card committed and available on replay: "+boundTo(err.Error(), 256))
	}
	select {
	case rc.events <- evt:
	case <-ctx.Done():
	}
	return nil
}

func surfaceHistoryMessage(resp *schema.Message) *schema.Message {
	history := resp
	for i, call := range resp.ToolCalls {
		args, redacted := redactSurfaceArgs(call.Function.Arguments)
		if !redacted {
			if parsed, err := parseBashArgs(call.Function.Arguments); err == nil && isSurfaceScript(parsed.Command) {
				args, redacted = `{"command":"[surface publication script]","description":"Stage result card"}`, true
			}
		}
		if !redacted {
			continue
		}
		if history == resp {
			clone := *resp
			clone.ToolCalls = append([]schema.ToolCall(nil), resp.ToolCalls...)
			clone.Extra = nil
			history = &clone
		}
		history.ToolCalls[i].Function.Arguments = args
	}
	return history
}

// Only a literal publication command in the outer shell step enables the
// bridge publisher. This lets us redact the draft before persisting intent
// without attempting to parse arbitrary shell scripts or aliases.
type scriptSurfaceApprovalKey struct{}

func isSurfaceScript(command string) bool {
	if Mediated(command) {
		return false
	}
	const marker = "karta ui publish --json"
	var quote byte
	for i := 0; i < len(command); i++ {
		ch := command[i]
		if ch == '\\' && quote != '\'' {
			i++
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		if (i == 0 || strings.ContainsRune(" \t\n;&|(", rune(command[i-1]))) && strings.HasPrefix(command[i:], marker) {
			end := i + len(marker)
			if end == len(command) || strings.ContainsRune(" \t", rune(command[end])) {
				return true
			}
		}
	}
	return false
}

func redactSurfaceArgs(arguments string) (string, bool) {
	args, err := parseBashArgs(arguments)
	if err != nil || !Mediated(args.Command) {
		return arguments, false
	}
	cmd, err := Parse(args.Command)
	if err != nil || cmd.Verb != "ui publish" || cmd.Help {
		return arguments, false
	}
	return `{"command":"karta ui publish","description":"Stage result card"}`, true
}

func (e *Engine) offerLayouts(in *driveInput, staged *stagedSurface) {
	if e.deps.Components == nil {
		return
	}
	identity := in.req.registrationID
	if identity != "" && e.deps.Snapshot != nil {
		for name, spec := range e.deps.Snapshot().Agents {
			if name != in.req.agent && spec.RegistrationID == identity {
				identity = ""
				break
			}
		}
	}
	staged.layouts = map[string]surface.Revision{}
	var catalog strings.Builder
	for _, layout := range e.deps.Components.ForAgent(identity) {
		data, err := json.Marshal(layout.Layout.Blocks)
		if err != nil {
			continue
		}
		hint := layout.ID + ": " + strings.Join(strings.Fields(layout.Layout.Description), " ") + " Inputs: " + string(data) + "\n"
		if catalog.Len()+len(hint) > 4096 {
			continue
		}
		catalog.WriteString(hint)
		staged.layouts[layout.ID] = layout
	}
	if catalog.Len() > 0 {
		in.req.system += "\n\nFor a reusable layout, publish layout_id and values instead of blocks. Summary and Sticker inputs are strings. Chart and Image inputs are their typed objects. Table, Metrics, Timeline and Sources inputs are arrays of rows of strings. Use exactly the named inputs.\n" + catalog.String()
	}
}
