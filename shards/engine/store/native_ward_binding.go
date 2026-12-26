package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"

	"zbot/zh/domain"
)

const nativeWardBindingSQL = `
CREATE TABLE IF NOT EXISTS native_fetch_ward_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 ward TEXT NOT NULL,
 token TEXT NOT NULL,
 policy TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_native_fetch_ward_v1_session ON native_fetch_ward_v1(session_id);
`

// NativeWardGuard holds the ward capability across a staged source write. It
// must call prepare exactly once and return only after rechecking the ward.
type NativeWardGuard func(prepare func() error) error

func saveNativeWardBinding(ctx context.Context, tx *sql.Tx, messageID, sessionID string, ward domain.WardSourceIdentity) error {
	if !validNativeWardIdentity(ward) {
		return fmt.Errorf("store: invalid ward source identity")
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO native_fetch_ward_v1(message_id,session_id,ward,token,policy) SELECT ?,id,?,?,? FROM sessions WHERE id=? AND COALESCE(ward,'')=?`, messageID, ward.Ward, ward.Token, ward.Policy, sessionID, ward.Ward)
	if err != nil {
		return fmt.Errorf("store: save source ward binding: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return fmt.Errorf("store: source ward binding changed")
	}
	return nil
}

func validNativeWardIdentity(ward domain.WardSourceIdentity) bool {
	if ward.Ward == "" {
		return ward.Token == "unhosted-v1" && ward.Policy == "unhosted-v1"
	}
	if len(ward.Ward) > 256 || len(ward.Token) != 64 || len(ward.Policy) != 64 {
		return false
	}
	if _, err := hex.DecodeString(ward.Token); err != nil {
		return false
	}
	_, err := hex.DecodeString(ward.Policy)
	return err == nil
}

func passNativeWardGuard(prepare func() error) error { return prepare() }

func (s *Store) commitGuardedNative(ctx context.Context, guard NativeWardGuard, prepare func(*sql.Tx) (NativeFetchHistoryReference, error)) (NativeFetchHistoryReference, error) {
	if guard == nil {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: source ward guard unavailable")
	}
	var tx *sql.Tx
	var ref NativeFetchHistoryReference
	var prepareErr error
	calls := 0
	defer func() {
		if tx != nil {
			_ = tx.Rollback() //nolint:errcheck // preserve the original transaction error
		}
	}()
	err := guard(func() error {
		calls++
		if calls != 1 {
			return fmt.Errorf("store: source prepared more than once")
		}
		tx, prepareErr = s.db.BeginTx(ctx, nil)
		if prepareErr != nil {
			return prepareErr
		}
		ref, prepareErr = prepare(tx)
		return prepareErr
	})
	if err != nil {
		return NativeFetchHistoryReference{}, err
	}
	if calls != 1 || tx == nil {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: source ward guard did not prepare exactly once")
	}
	if prepareErr != nil {
		return NativeFetchHistoryReference{}, prepareErr
	}
	if err = tx.Commit(); err != nil {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: commit native source: %w", err)
	}
	return ref, nil
}
