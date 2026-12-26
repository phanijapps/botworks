package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

	"zbot/zh/domain"
)

// NativeFetchHistoryReference identifies a host-recorded root fetch without
// carrying source text or tool arguments outside the store.
type NativeFetchHistoryReference struct {
	MessageID, SessionID, ExecutionID, Agent, AttemptID string
	ArgsDigest, ViewDigest, FetchedAt                   string
	Seq, RowID, Bytes                                   int64
	SourceNamed, Reusable                               bool
	Ward                                                domain.WardSourceIdentity
}

// firstUnrecordedNativeFetch conservatively treats every result as potentially
// visible in later derived text, including failed or denied calls.
func firstUnrecordedNativeFetch(ctx context.Context, db queryer, sessionID, rootID string, rows []Message, refs []NativeFetchHistoryReference) (int64, error) {
	byID := make(map[string]int64, len(refs))
	for _, ref := range refs {
		byID[ref.MessageID] = ref.Seq
	}
	var first int64
	checked := 0
	for _, row := range rows {
		if nonSourceNativeFetch(row.Content) {
			continue
		}
		if row.Role == "tool" && row.ToolName == "karta_fetch_url" && (row.Seq <= 0 || byID[row.ID] != row.Seq) && (first == 0 || row.Seq < first) {
			checked++
			if checked > 128 {
				return 0, fmt.Errorf("native refusal history exceeds coverage limits")
			}
			valid, err := validNativeFetchRefusal(ctx, db, sessionID, rootID, row.ID, row.Seq)
			if err != nil {
				return 0, err
			}
			if valid {
				continue
			}
			first = row.Seq
			if first <= 0 {
				return -1, nil
			}
		}
	}
	return first, nil
}

// nativeFetchSnapshot retains only bounded receipt identities. Validation is
// repeated under the later admission lease, since this snapshot may go stale.
func nativeFetchSnapshot(ctx context.Context, tx *sql.Tx, sessionID, rootID string) ([]NativeFetchHistoryReference, error) {
	return nativeFetchSnapshotForAttempt(ctx, tx, sessionID, rootID, "")
}

func nativeFetchSnapshotForAttempt(ctx context.Context, tx *sql.Tx, sessionID, rootID, attemptID string) ([]NativeFetchHistoryReference, error) {
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(h.message_id AS BLOB))<=512 THEN h.message_id ELSE '' END,CASE WHEN length(CAST(h.agent AS BLOB))<=256 THEN h.agent ELSE '' END,CASE WHEN length(CAST(h.attempt_id AS BLOB))<=512 THEN h.attempt_id ELSE '' END,h.source_named,CASE WHEN length(CAST(h.args_digest AS BLOB))=64 THEN h.args_digest ELSE '' END,CASE WHEN length(CAST(h.view_digest AS BLOB))=64 THEN h.view_digest ELSE '' END,CASE WHEN length(CAST(h.fetched_at AS BLOB))<=64 THEN h.fetched_at ELSE NULL END,h.reusable,h.view_rowid,h.view_bytes,COALESCE(m.seq,0),CASE WHEN length(CAST(w.ward AS BLOB))<=256 THEN w.ward ELSE NULL END,CASE WHEN length(CAST(w.token AS BLOB))<=64 THEN w.token ELSE NULL END,CASE WHEN length(CAST(w.policy AS BLOB))<=64 THEN w.policy ELSE NULL END FROM native_fetch_history_v1 h LEFT JOIN messages m ON m.id=h.message_id LEFT JOIN native_fetch_ward_v1 w ON w.message_id=h.message_id AND w.session_id=h.session_id WHERE h.session_id=? AND h.execution_id=? AND (?='' OR h.attempt_id=?) LIMIT 129`, sessionID, rootID, attemptID, attemptID)
	if err != nil {
		return nil, err
	}
	var refs []NativeFetchHistoryReference
	var total int64
	for rows.Next() {
		var r NativeFetchHistoryReference
		var named int
		var reusable sql.NullInt64
		var fetched, ward, token, policy sql.NullString
		r.SessionID, r.ExecutionID = sessionID, rootID
		if err = rows.Scan(&r.MessageID, &r.Agent, &r.AttemptID, &named, &r.ArgsDigest, &r.ViewDigest, &fetched, &reusable, &r.RowID, &r.Bytes, &r.Seq, &ward, &token, &policy); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if len(refs) >= 128 || r.MessageID == "" || r.Agent == "" || r.AttemptID == "" || (named != 0 && named != 1) || (named == 0 && r.Agent != "root") || !fetched.Valid || !reusable.Valid || (reusable.Int64 != 0 && reusable.Int64 != 1) || len(r.ArgsDigest) != 64 || len(r.ViewDigest) != 64 || r.RowID <= 0 || r.Bytes < 0 || r.Bytes > 32*1024*1024 || r.Seq <= 0 {
			_ = rows.Close()
			return nil, fmt.Errorf("native fetch receipt is missing or invalid")
		}
		if !ward.Valid || !token.Valid || !policy.Valid {
			_ = rows.Close()
			return nil, fmt.Errorf("native fetch ward provenance is unavailable")
		}
		r.Ward = domain.WardSourceIdentity{Ward: ward.String, Token: token.String, Policy: policy.String}
		if !validNativeWardIdentity(r.Ward) {
			_ = rows.Close()
			return nil, fmt.Errorf("native fetch ward provenance is invalid")
		}
		total += r.Bytes
		if total > 32*1024*1024 {
			_ = rows.Close()
			return nil, fmt.Errorf("native fetch history exceeds safety limits")
		}
		if _, err = time.Parse(time.RFC3339Nano, fetched.String); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("native fetch time is invalid")
		}
		r.SourceNamed, r.Reusable, r.FetchedAt = named == 1, reusable.Int64 == 1, fetched.String
		refs = append(refs, r)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		if err := validateNativeFetchReference(ctx, tx, ref); err != nil {
			return nil, err
		}
	}
	return refs, nil
}

// validateNativeFetchReference binds the exact occurrence, source metadata,
// approved view and persisted call inside the caller's SQLite snapshot.
func validateNativeFetchReference(ctx context.Context, db queryer, r NativeFetchHistoryReference) error {
	var view sql.NullString
	var callID string
	var start int64
	err := db.QueryRowContext(ctx, `SELECT CASE WHEN h.view_bytes BETWEEN 0 AND 33554432 AND v.rowid=h.view_rowid AND v.readable=1 AND length(CAST(v.view AS BLOB))=h.view_bytes THEN v.view ELSE NULL END,COALESCE(m.tool_call_id,''),a.start_seq FROM native_fetch_history_v1 h JOIN messages m ON m.id=h.message_id AND m.session_id=h.session_id AND m.execution_id=h.execution_id AND m.seq=? AND m.role='tool' AND m.agent=h.agent AND m.tool_name='karta_fetch_url' JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id AND e.parent_id IS NULL AND e.delegation='root' JOIN goal_attempts a ON a.id=h.attempt_id AND a.session_id=h.session_id AND a.execution_id=h.execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) JOIN source_reuse_metadata s ON s.message_id=h.message_id AND s.fetched_at=h.fetched_at AND s.reusable=h.reusable JOIN native_fetch_ward_v1 w ON w.message_id=h.message_id AND w.session_id=h.session_id JOIN sessions sess ON sess.id=h.session_id AND COALESCE(sess.ward,'')=w.ward LEFT JOIN delegation_result_views v ON v.message_id=h.message_id WHERE h.message_id=? AND h.session_id=? AND h.execution_id=? AND h.agent=? AND h.source_named=? AND h.attempt_id=? AND h.args_digest=? AND h.fetched_at=? AND h.reusable=? AND h.view_rowid=? AND h.view_bytes=? AND h.view_digest=? AND w.ward=? AND w.token=? AND w.policy=? AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq)`, r.Seq, r.MessageID, r.SessionID, r.ExecutionID, r.Agent, r.SourceNamed, r.AttemptID, r.ArgsDigest, r.FetchedAt, r.Reusable, r.RowID, r.Bytes, r.ViewDigest, r.Ward.Ward, r.Ward.Token, r.Ward.Policy).Scan(&view, &callID, &start)
	if err != nil || !view.Valid || callID == "" {
		return fmt.Errorf("native fetch receipt or ward binding changed or is unavailable")
	}
	viewHash := sha256.Sum256([]byte(view.String))
	if hex.EncodeToString(viewHash[:]) != r.ViewDigest {
		return fmt.Errorf("native fetch approved view changed")
	}
	args, err := nativeFetchCallArgs(ctx, db, r.SessionID, r.ExecutionID, start, r.Seq, callID)
	if err != nil {
		return err
	}
	argsHash := sha256.Sum256([]byte(args))
	if hex.EncodeToString(argsHash[:]) != r.ArgsDigest {
		return fmt.Errorf("native fetch call changed")
	}
	return nil
}
