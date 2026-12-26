package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
)

const delegationLifecycleMaxBytes = 1024 * 1024

func saveExactDelegationLifecycle(tx *sql.Tx, messageID, sessionID, childID string, completion Event) error {
	rows, err := tx.Query(`SELECT CASE WHEN length(CAST(started.id AS BLOB))<=512 THEN started.id ELSE '' END,started.rowid,CASE WHEN length(CAST(started.payload AS BLOB))<=? THEN started.payload END FROM messages m JOIN timeline_events started ON started.session_id=m.session_id AND started.execution_id=? AND started.kind='delegation_started' WHERE m.id=? AND m.session_id=? AND CASE WHEN json_valid(started.payload) THEN json_extract(started.payload,'$.delegation.call_id')=m.tool_call_id AND json_extract(started.payload,'$.delegation.execution_id')=started.execution_id ELSE 0 END ORDER BY started.rowid LIMIT 2`, delegationLifecycleMaxBytes, childID, messageID, sessionID)
	if err != nil {
		return err
	}
	var startID string
	var startRow int64
	var startPayload sql.NullString
	count := 0
	for rows.Next() {
		count++
		if err := rows.Scan(&startID, &startRow, &startPayload); err != nil {
			_ = rows.Close()
			return err
		}
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	if count != 1 || startID == "" || !startPayload.Valid || len(completion.Payload) > delegationLifecycleMaxBytes || len(completion.ID) > 512 {
		return errors.New("delegation: lifecycle identity unavailable or ambiguous")
	}
	var completionRow int64
	if err := tx.QueryRow(`SELECT rowid FROM timeline_events WHERE id=? AND session_id=? AND execution_id=? AND kind='delegation_completed'`, completion.ID, sessionID, childID).Scan(&completionRow); err != nil || completionRow <= startRow {
		return errors.New("delegation: completion lifecycle is unavailable")
	}
	startDigest, completionDigest := sha256.Sum256([]byte(startPayload.String)), sha256.Sum256([]byte(completion.Payload))
	_, err = tx.Exec(`INSERT INTO delegation_exact_lifecycle_v1(message_id,start_id,start_rowid,start_digest,completion_id,completion_rowid,completion_digest) VALUES(?,?,?,?,?,?,?)`, messageID, startID, startRow, hex.EncodeToString(startDigest[:]), completion.ID, completionRow, hex.EncodeToString(completionDigest[:]))
	return err
}
