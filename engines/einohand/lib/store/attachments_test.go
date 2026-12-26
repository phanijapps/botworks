package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestChatAttachmentOwnershipAndLimits(t *testing.T) {
	ctx := t.Context()
	db, err := Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	const session = "default"
	epoch, err := db.AttachmentEpoch(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	a, err := db.StageAttachment(ctx, session, epoch, "same.txt", 4, 8, strings.NewReader("abcd"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.StageAttachment(ctx, session, epoch, "same.txt", 4, 8, strings.NewReader("efgh"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ChatAttachment(ctx, session, a.ID); !errors.Is(err, ErrAttachmentMissing) {
		t.Fatalf("unclaimed bytes were downloaded: %v", err)
	}
	root, err := db.EnsureSession(session, "chat")
	if err != nil {
		t.Fatal(err)
	}
	row := Message{ID: "msg-a", SessionID: session, ExecutionID: root, Role: "user"}
	send := AttachmentSend{ID: "first", Files: []string{a.ID, b.ID}, MaxFile: 4, MaxMessage: 7}
	if _, err := db.AppendAttachmentMessage(ctx, row, send, ""); !errors.Is(err, ErrAttachmentLimit) {
		t.Fatalf("combined limit: %v", err)
	}
	send.MaxMessage = 8
	saved, err := db.AppendAttachmentMessage(ctx, row, send, "")
	if err != nil || len(saved.Attachments) != 2 {
		t.Fatalf("save at the exact limit: %+v %v", saved, err)
	}
	tail, err := db.Tail(session, 0, 10)
	if err != nil || len(tail) != 1 || tail[0].SubmissionID != send.ID || tail[0].Attachments[1] != b {
		t.Fatalf("attachment history mismatch: %+v %v", tail, err)
	}
	send.MaxFile = 1
	if duplicate, _, err := db.AttachmentRetry(ctx, session, send); err != nil || duplicate == nil || duplicate.ID != row.ID {
		t.Fatalf("accepted message replay under lower limits: %+v %v", duplicate, err)
	}
	send.Text = "changed"
	if _, _, err := db.AttachmentRetry(ctx, session, send); !errors.Is(err, ErrAttachmentConflict) {
		t.Fatalf("changed retry did not conflict: %v", err)
	}
	if _, err := db.ChatAttachment(ctx, "other", a.ID); !errors.Is(err, ErrAttachmentMissing) {
		t.Fatalf("cross-session download: %v", err)
	}
	if err := db.ClearSession(session); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ChatAttachment(ctx, session, a.ID); !errors.Is(err, ErrAttachmentMissing) {
		t.Fatalf("cleared file remains available: %v", err)
	}
	if _, err := db.StageAttachment(ctx, session, epoch, "late.txt", 4, 8, strings.NewReader("late")); !errors.Is(err, ErrAttachmentMissing) {
		t.Fatalf("a transfer from before clear completed: %v", err)
	}
}

func TestRecoverAnUndeliveredSteerWithSavedAttachments(t *testing.T) {
	ctx := t.Context()
	db, err := Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	root, err := db.EnsureSession("test", "research")
	if err != nil {
		t.Fatal(err)
	}
	file, err := db.StageAttachment(ctx, "test", 0, "one.txt", 4, 8, strings.NewReader("data"))
	if err != nil {
		t.Fatal(err)
	}
	send := AttachmentSend{ID: "submission", Files: []string{file.ID}, MaxFile: 4, MaxMessage: 8}
	queued := domain.TimelineEvent{ID: "steer", SessionID: "test", ExecutionID: root,
		Steering: &domain.SteeringEvent{SubmissionID: "steer", Status: "queued", HasAttachments: true}}
	payload, _ := json.Marshal(queued)
	if err := db.AppendQueuedSteering(WithAttachmentSend(ctx, send), Event{
		ID: queued.ID, SessionID: "test", ExecutionID: root, Kind: "agent_step", Payload: string(payload),
	}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AppendAttachmentMessage(ctx, Message{ID: "msg-one", SessionID: "test", ExecutionID: root, Role: "user"}, send, "steer"); err != nil {
		t.Fatal(err)
	}
	outcome := domain.TimelineEvent{ID: "outcome", SessionID: "test", ExecutionID: root,
		Steering: &domain.SteeringEvent{SubmissionID: "steer", Status: "undelivered"}}
	payload, _ = json.Marshal(outcome)
	if err := db.AppendSteeringOutcome(ctx, Event{ID: outcome.ID, SessionID: "test", ExecutionID: root, Kind: "session", Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
	_, status, saved, files, err := db.AttachmentSubmission(ctx, "test", "steer")
	if err != nil || status != "undelivered" || !saved || len(files) != 1 {
		t.Fatalf("undelivered file recovery: %s %t %+v %v", status, saved, files, err)
	}
	send.ID = "follow-up"
	second, err := db.AppendAttachmentMessage(ctx, Message{ID: "msg-two", SessionID: "test", ExecutionID: root, Role: "user"}, send, "")
	if err != nil || len(second.Attachments) != 1 || second.Attachments[0].ID == file.ID {
		t.Fatalf("follow-up did not preserve the original file: %+v %v", second, err)
	}
	for _, id := range []string{file.ID, second.Attachments[0].ID} {
		var downloaded strings.Builder
		if err := db.CopyChatAttachment(ctx, "test", id, &downloaded); err != nil || downloaded.String() != "data" {
			t.Fatalf("download after recovery: %q %v", downloaded.String(), err)
		}
	}
}

func TestPartialAndExpiredChatAttachments(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.StageAttachment(ctx, "default", 0, "partial", 8, 8, strings.NewReader("short")); err == nil {
		t.Fatal("accepted partial content")
	}
	file, err := db.StageAttachment(ctx, "default", 0, "valid", 4, 8, strings.NewReader("body"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`UPDATE chat_attachments SET expires=1 WHERE id=?`, file.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.ValidateAttachmentFiles(ctx, "default", AttachmentSend{Files: []string{file.ID}, MaxFile: 4, MaxMessage: 8}, false); !errors.Is(err, ErrAttachmentMissing) {
		t.Fatalf("expired file was eligible to send: %v", err)
	}
}
