package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"time"
)

const attachmentSchema = `
CREATE TABLE IF NOT EXISTS attachment_epochs (session_id TEXT PRIMARY KEY, epoch INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS chat_attachment_submissions (
 session_id TEXT NOT NULL, id TEXT NOT NULL, digest TEXT NOT NULL, steer_id TEXT,
 message_id TEXT,
 PRIMARY KEY (session_id, id)
);
CREATE TABLE IF NOT EXISTS chat_attachments (
 id TEXT PRIMARY KEY, session_id TEXT NOT NULL, name TEXT NOT NULL, size INTEGER NOT NULL,
 expires INTEGER NOT NULL, submission_id TEXT, position INTEGER NOT NULL DEFAULT 0,
 message_id TEXT
);
CREATE INDEX IF NOT EXISTS chat_attachment_session ON chat_attachments(session_id);
CREATE INDEX IF NOT EXISTS chat_attachment_expiry ON chat_attachments(expires) WHERE submission_id IS NULL;
CREATE TABLE IF NOT EXISTS chat_attachment_chunks (
 id TEXT REFERENCES chat_attachments(id) ON DELETE CASCADE, part INTEGER NOT NULL, body BLOB NOT NULL,
 PRIMARY KEY(id, part)
);

CREATE TRIGGER IF NOT EXISTS delete_message_attachments AFTER DELETE ON messages BEGIN
 DELETE FROM chat_attachments WHERE message_id=OLD.id;
 DELETE FROM chat_attachment_submissions WHERE message_id=OLD.id;
END;
`

const attachmentSessionTrigger = `CREATE TRIGGER IF NOT EXISTS delete_session_attachments AFTER DELETE ON sessions BEGIN
 INSERT INTO attachment_epochs(session_id,epoch) VALUES(OLD.id,1)
 ON CONFLICT(session_id) DO UPDATE SET epoch=epoch+1;
 DELETE FROM chat_attachments WHERE session_id=OLD.id;
 DELETE FROM chat_attachment_submissions WHERE session_id=OLD.id;
END;
`

const attachmentChunkSize = 64 << 10

// Attachment describes a file without exposing its contents or local path.
type Attachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

var (
	// ErrAttachmentMissing covers expired, deleted and foreign references.
	ErrAttachmentMissing = errors.New("attachment unavailable or expired")
	// ErrAttachmentLimit reports the configured size or pending-storage limit.
	ErrAttachmentLimit = errors.New("attachment limits exceeded")
	// ErrAttachmentConflict reports a changed or already claimed submission.
	ErrAttachmentConflict = errors.New("attachment submission conflicts with an existing send")
)

func migrateAttachments(db *sql.DB) error {
	cols, err := tableColumns(db, "messages")
	if err != nil {
		return err
	}
	if !cols["attachment_meta"] {
		if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN attachment_meta TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if !cols["submission_id"] {
		if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN submission_id TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if _, err := db.Exec(attachmentSessionTrigger); err != nil {
		return err
	}
	_, err = db.Exec(`DELETE FROM chat_attachments WHERE submission_id IS NULL AND expires <= ?`, time.Now().Unix())
	return err
}

const attachmentEpochQuery = `SELECT COALESCE((SELECT epoch FROM attachment_epochs WHERE session_id=?),0)
 WHERE ?='default' OR EXISTS (SELECT 1 FROM sessions WHERE id=?)`

// AttachmentEpoch captures the generation before accepting any uploaded bytes.
func (s *Store) AttachmentEpoch(ctx context.Context, session string) (int64, error) {
	var epoch int64
	err := s.db.QueryRowContext(ctx, attachmentEpochQuery, session, session, session).Scan(&epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrSessionMissing
	}
	return epoch, err
}

func newAttachmentID() (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	return "att-" + hex.EncodeToString(nonce[:]), nil
}

// StageAttachment commits complete bytes read from a bounded spool. Slow
// transfers happen outside the database writer transaction.
func (s *Store) StageAttachment(ctx context.Context, session string, epoch int64, name string, size, messageLimit int64, body io.Reader) (Attachment, error) {
	id, err := newAttachmentID()
	if err != nil {
		return Attachment{}, err
	}
	file := Attachment{ID: id, Name: name, Size: size}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Attachment{}, err
	}
	defer rollbackAttachment(tx)
	t := time.Now()
	if _, err := tx.ExecContext(ctx, `DELETE FROM chat_attachments WHERE submission_id IS NULL AND expires <= ?`, t.Unix()); err != nil {
		return Attachment{}, err
	}
	var current, pending, total, count int64
	if err := tx.QueryRowContext(ctx, attachmentEpochQuery, session, session, session).Scan(&current); err != nil || current != epoch {
		return Attachment{}, ErrAttachmentMissing
	}
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(size),0), COALESCE(SUM(CASE WHEN session_id=? THEN size ELSE 0 END),0),COUNT(*)
		FROM chat_attachments WHERE submission_id IS NULL`, session).Scan(&total, &pending, &count); err != nil {
		return Attachment{}, err
	}
	if size < 0 || size > messageLimit || pending > 2*messageLimit-size || total > 4*messageLimit-size || count >= 128 {
		return Attachment{}, ErrAttachmentLimit
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO chat_attachments(id,session_id,name,size,expires) VALUES(?,?,?,?,?)`,
		file.ID, session, name, size, t.Add(time.Hour).Unix()); err != nil {
		return Attachment{}, err
	}
	buf := make([]byte, attachmentChunkSize)
	for part, remaining := 0, size; remaining > 0; part++ {
		chunk := buf[:min(int64(len(buf)), remaining)]
		if _, err := io.ReadFull(body, chunk); err != nil {
			return Attachment{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO chat_attachment_chunks(id,part,body) VALUES(?,?,?)`, file.ID, part, chunk); err != nil {
			return Attachment{}, err
		}
		remaining -= int64(len(chunk))
	}
	return file, tx.Commit()
}

func rollbackAttachment(tx *sql.Tx) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		log.Printf("store: attachment transaction rollback failed: %v", err)
	}
}

// ChatAttachment resolves a committed attachment in its own conversation.
func (s *Store) ChatAttachment(ctx context.Context, session, id string) (Attachment, error) {
	file := Attachment{ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT name,size FROM chat_attachments WHERE id=? AND session_id=? AND message_id IS NOT NULL`, id, session).Scan(&file.Name, &file.Size)
	if errors.Is(err, sql.ErrNoRows) {
		return Attachment{}, ErrAttachmentMissing
	}
	return file, err
}

// CopyChatAttachment streams a committed file to a caller in its conversation.
func (s *Store) CopyChatAttachment(ctx context.Context, session, id string, out io.Writer) error {
	rows, err := s.db.QueryContext(ctx, `SELECT c.body FROM chat_attachment_chunks c JOIN chat_attachments a ON a.id=c.id
		WHERE a.id=? AND a.session_id=? AND a.message_id IS NOT NULL ORDER BY c.part`, id, session)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var chunk []byte
		if err := rows.Scan(&chunk); err != nil {
			return err
		}
		if n, err := out.Write(chunk); err != nil || n != len(chunk) {
			return fmt.Errorf("write attachment: %w", errors.Join(err, io.ErrShortWrite))
		}
	}
	return rows.Err()
}

// ListChatAttachments lists saved files that an agent can resolve after compaction.
func (s *Store) ListChatAttachments(ctx context.Context, session string) ([]Attachment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,a.name,a.size FROM chat_attachments a
		JOIN messages m ON a.message_id=m.id WHERE a.session_id=? ORDER BY m.seq DESC,a.id LIMIT 100`, session)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	files := []Attachment{}
	for rows.Next() {
		var file Attachment
		if err := rows.Scan(&file.ID, &file.Name, &file.Size); err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	return files, rows.Err()
}
