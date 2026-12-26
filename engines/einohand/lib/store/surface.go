package store

import (
	"context"
	"database/sql"
	"errors"
)

const surfaceAssetsSQL = `
CREATE TABLE IF NOT EXISTS surface_assets (
    message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    block_id TEXT NOT NULL,
    mime TEXT NOT NULL CHECK(mime IN ('image/png', 'image/jpeg')),
    data BLOB NOT NULL,
    PRIMARY KEY (message_id, block_id)
);
`

// SurfaceAsset is a normalized raster image owned by a result card block.
type SurfaceAsset struct {
	BlockID string
	MIME    string
	Data    []byte
}

// SurfaceImage reads the saved image for the given reply and block.
func (s *Store) SurfaceImage(messageID, blockID string) (SurfaceAsset, error) {
	asset := SurfaceAsset{BlockID: blockID}
	err := s.db.QueryRow("SELECT mime, data FROM surface_assets WHERE message_id=? AND block_id=?", messageID, blockID).Scan(&asset.MIME, &asset.Data)
	return asset, err
}

func migrateSurface(db *sql.DB) error {
	cols, err := tableColumns(db, "messages")
	if err != nil || cols["surface"] {
		return err
	}
	_, err = db.Exec("ALTER TABLE messages ADD COLUMN surface TEXT")
	return err
}

// CompleteSurface commits the final reply, its surface, and the publication event together.
func (s *Store) CompleteSurface(message Message, event Event, tokensIn, tokensOut int64, assets ...SurfaceAsset) error {
	return s.CompleteSubmittedSurface("", message, event, tokensIn, tokensOut, assets...)
}

// CompleteSubmittedSurface commits a result card and any goal receipt with the final reply.
func (s *Store) CompleteSubmittedSurface(runID string, message Message, event Event, tokensIn, tokensOut int64, assets ...SurfaceAsset) (err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	if _, err := appendMessage(tx, message); err != nil {
		return err
	}
	if err := appendSurfaceParts(tx, message.ID, event, assets); err != nil {
		return err
	}
	if err := finishExecution(tx, message.ExecutionID, "completed", "", tokensIn, tokensOut); err != nil {
		return err
	}
	if runID != "" {
		if err := setSubmissionAnswer(tx, runID, message); err != nil {
			return err
		}
		if err := finishGoalSubmission(tx, runID, "completed", ""); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func appendSurfaceParts(tx *sql.Tx, messageID string, event Event, assets []SurfaceAsset) error {
	for _, asset := range assets {
		if _, err := tx.Exec("INSERT INTO surface_assets(message_id,block_id,mime,data) VALUES (?,?,?,?)", messageID, asset.BlockID, asset.MIME, asset.Data); err != nil {
			return err
		}
	}
	if err := appendEvent(tx, event); err != nil {
		return err
	}
	return nil
}

// CompletedDelegation reports whether the companion completion is on the timeline.
func (s *Store) CompletedDelegation(sessionID, rootID, childID string) (bool, error) {
	var ok bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM timeline_events
	 WHERE session_id=? AND execution_id=? AND kind='delegation_completed'
	 AND json_extract(payload,'$.delegation.execution_id')=?
	 AND json_extract(payload,'$.delegation.status')='completed')`, sessionID, rootID, childID).Scan(&ok)
	return ok, err
}

// SavedSurface reads a stored assistant result and its session's current ward.
func (s *Store) SavedSurface(ctx context.Context, sessionID, messageID string) (surface, ward string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT m.surface, COALESCE(s.ward,'')
		FROM messages m JOIN sessions s ON s.id=m.session_id
		WHERE m.session_id=? AND m.id=? AND m.role='assistant' AND m.surface IS NOT NULL AND m.surface<>''`, sessionID, messageID).Scan(&surface, &ward)
	return
}

// SavedSpeechText returns only the visible content of a saved assistant reply.
func (s *Store) SavedSpeechText(ctx context.Context, sessionID, messageID string) (string, error) {
	var content string
	err := s.db.QueryRowContext(ctx, `SELECT content FROM messages WHERE session_id=? AND id=? AND role='assistant' AND content<>''`, sessionID, messageID).Scan(&content)
	return content, err
}
