package einohand

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"zbot/engine/einohand/lib/shellroute"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/surface"
	"zbot/zh/domain"
)

// QuickChatSurface stages one bounded card for one Quick Chat exchange.
type QuickChatSurface struct {
	staged stagedSurface
	store  *store.Store
	host   domain.WardHost
	runDir string
	home   os.FileInfo
}

// NewQuickChatSurface creates a fresh publisher for the lean chat tool plane.
func NewQuickChatSurface(db *store.Store, host domain.WardHost, runDir string, home os.FileInfo) *QuickChatSurface {
	card := &QuickChatSurface{store: db, host: host, runDir: runDir, home: home}
	card.staged.loadAssets = card.loadAssets
	return card
}

// Tool adds the inner publisher to the existing Bash facade.
func (q *QuickChatSurface) Tool() domain.Tool { return &q.staged }

// Instructions describes the card capability and its local photo sources.
func (q *QuickChatSurface) Instructions() string {
	if q.host == nil && q.runDir == "" {
		return surfaceGuide
	}
	return surfaceGuide + "\nImages come from the active ward's .attachments folder, or the chat workspace's .attachments folder when unhosted. " + surfaceImageGuide
}

// Ready reports whether a card was approved by the tool path.
func (q *QuickChatSurface) Ready() bool { return q.staged.snapshot != nil }

// RedactCall preserves the tool pair while dropping draft arguments from model history.
func (q *QuickChatSurface) RedactCall(name, arguments string) (string, bool) {
	if name != ToolName && name != shellroute.PowerShell {
		return arguments, false
	}
	return redactSurfaceArgs(arguments)
}

func (q *QuickChatSurface) loadAssets(card *surface.Snapshot) ([]store.SurfaceAsset, error) {
	q.staged.host, q.staged.reader = nil, nil
	for _, block := range card.Message.Create.Components {
		if block.Image != nil {
			return q.loadImages(card)
		}
	}
	return nil, nil
}

func (q *QuickChatSurface) loadImages(card *surface.Snapshot) ([]store.SurfaceAsset, error) {
	if q.host != nil {
		identity, err := q.host.SourceIdentity()
		if err != nil {
			return nil, errors.New("the active attachment source is unavailable")
		}
		q.staged.host, q.staged.identity = q.host, identity
		if !identity.IsUnhosted() {
			reader, ok := q.host.(domain.WardAttachmentReader)
			if !ok {
				return nil, errors.New("the active ward's attachments are unavailable")
			}
			q.staged.reader = reader
			return q.staged.prepareWardAssets(card)
		}
	}
	root, err := surface.OpenRunAttachmentRoot(q.runDir, q.home)
	if err != nil {
		return nil, errors.New("the chat workspace's attachments are unavailable")
	}
	defer func() { _ = root.Close() }()
	return prepareSurfaceAssets(card, func(file string) ([]byte, error) {
		raw, err := surface.ReadAttachment(root, file, imageMaxBytes)
		if err != nil {
			return nil, errors.New("image is unavailable in the chat workspace's .attachments folder")
		}
		return raw, nil
	})
}

// Complete saves the written reply, image assets and publication together.
func (q *QuickChatSurface) Complete(ctx context.Context, answer store.Message, eventID string) (store.Message, domain.TimelineEvent, error) {
	if !q.Ready() || strings.TrimSpace(answer.Content) == "" {
		return store.Message{}, domain.TimelineEvent{}, errors.New("a result card requires a written answer")
	}
	card := *q.staged.snapshot
	card.ReviewID = ""
	card.Message.Create.ID = answer.ID
	raw, err := json.Marshal(card)
	if err != nil {
		return store.Message{}, domain.TimelineEvent{}, err
	}
	answer.Surface = string(raw)
	event := domain.TimelineEvent{
		ID: eventID, SessionID: answer.SessionID, ExecutionID: answer.ExecutionID, Agent: "root",
		Kind: domain.EventSurfacePublished, Text: "Result card published", SurfaceMessageID: answer.ID, Timestamp: time.Now().UTC(),
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return store.Message{}, domain.TimelineEvent{}, err
	}
	persist := func() error {
		var err error
		answer, err = q.store.CompleteChatSurface(ctx, answer, store.Event{
			ID: eventID, SessionID: event.SessionID, ExecutionID: event.ExecutionID, Kind: string(event.Kind),
			Payload: string(payload), CreatedAt: event.Timestamp.Format(time.RFC3339Nano),
		}, q.staged.assets)
		return err
	}
	if q.staged.host != nil {
		err = q.staged.host.WithSourceCommitSameEpoch(q.staged.identity, func() error { return nil }, persist)
	} else {
		err = persist()
	}
	return answer, event, err
}
