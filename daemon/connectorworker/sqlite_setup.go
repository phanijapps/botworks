package connectorworker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const setupSchema = `
CREATE TABLE IF NOT EXISTS connector_setup_settings (
	scope TEXT PRIMARY KEY,
	body BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS connector_setup_flows (
	connection_id TEXT PRIMARY KEY,
	stamp TEXT NOT NULL,
	state_hash TEXT NOT NULL,
	ref TEXT NOT NULL,
	expires INTEGER NOT NULL,
	claimed INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS connector_setup_links (
	connection_id TEXT PRIMARY KEY,
	body BLOB NOT NULL,
	ref TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS connector_setup_accounts (
	app_id TEXT NOT NULL,
	account_id TEXT NOT NULL,
	connection_id TEXT NOT NULL UNIQUE,
	PRIMARY KEY(app_id,account_id)
);
CREATE TABLE IF NOT EXISTS connector_setup_refs (
	ref TEXT PRIMARY KEY,
	eligible INTEGER NOT NULL
);
`

type setupSettings struct {
	Revision string
	Values   map[string]any
	Refs     map[string]string
}

type accountLink struct {
	Stamp, Account, Ref, Epoch string
	Scopes                     []string
	Expires                    int64
	Revoked, Reconnect         bool
}

type setupFlow struct {
	Stamp, State, Ref string
	Expires           int64
	Claimed           bool
}

func (l *sqliteLedger) setupSettings(ctx context.Context, key string) (setupSettings, error) {
	value := setupSettings{Revision: "initial", Values: map[string]any{}, Refs: map[string]string{}}
	var raw []byte
	err := l.db.QueryRowContext(ctx, `SELECT body FROM connector_setup_settings WHERE scope=?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return value, nil
	}
	if err != nil {
		return value, err
	}
	err = json.Unmarshal(raw, &value)
	return value, err
}

func (l *sqliteLedger) saveSetupSettings(ctx context.Context, key string, value setupSettings) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = l.db.ExecContext(ctx, `INSERT INTO connector_setup_settings(scope,body) VALUES(?,?)
		ON CONFLICT(scope) DO UPDATE SET body=excluded.body`, key, raw)
	return err
}

func (l *sqliteLedger) setupLink(ctx context.Context, id string) (accountLink, error) {
	var out accountLink
	var raw []byte
	err := l.db.QueryRowContext(ctx, `SELECT body FROM connector_setup_links WHERE connection_id=?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}

func (l *sqliteLedger) saveSetupLink(ctx context.Context, id, app string, value accountLink) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return l.jobTransaction(ctx, func(tx *sql.Tx, _ int64) error {
		if value.Ref != "" {
			result, err := tx.ExecContext(ctx, `INSERT INTO connector_setup_accounts(app_id,account_id,connection_id) VALUES(?,?,?)
				ON CONFLICT(app_id,account_id) DO UPDATE SET connection_id=excluded.connection_id WHERE connection_id=excluded.connection_id
				ON CONFLICT(connection_id) DO NOTHING`, app, value.Account, id)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				return ErrSetupAccountInUse
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO connector_setup_links(connection_id,body,ref) VALUES(?,?,?)
			ON CONFLICT(connection_id) DO UPDATE SET body=excluded.body, ref=excluded.ref`, id, raw, value.Ref)
		return err
	})
}

func (l *sqliteLedger) setupFlow(ctx context.Context, id string) (setupFlow, error) {
	var f setupFlow
	err := l.db.QueryRowContext(ctx, `SELECT stamp,state_hash,ref,expires,claimed FROM connector_setup_flows WHERE connection_id=?`, id).
		Scan(&f.Stamp, &f.State, &f.Ref, &f.Expires, &f.Claimed)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrSetupStale
	}
	return f, err
}

func (l *sqliteLedger) saveSetupFlow(ctx context.Context, id string, f setupFlow) error {
	_, err := l.db.ExecContext(ctx, `INSERT INTO connector_setup_flows(connection_id,stamp,state_hash,ref,expires) VALUES(?,?,?,?,?)
		ON CONFLICT(connection_id) DO UPDATE SET stamp=excluded.stamp,state_hash=excluded.state_hash,ref=excluded.ref,expires=excluded.expires,claimed=0`,
		id, f.Stamp, f.State, f.Ref, f.Expires)
	return err
}

func (l *sqliteLedger) claimSetupFlow(ctx context.Context, id string, f setupFlow) error {
	res, err := l.db.ExecContext(ctx, `UPDATE connector_setup_flows SET claimed=1 WHERE connection_id=? AND ref=? AND expires>? AND claimed=0`,
		id, f.Ref, l.now().UnixMilli())
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return ErrSetupStale
	}
	return err
}

func (l *sqliteLedger) clearSetupFlow(ctx context.Context, id, ref string) error {
	_, err := l.db.ExecContext(ctx, `DELETE FROM connector_setup_flows WHERE connection_id=? AND ref=?`, id, ref)
	return err
}

func (l *sqliteLedger) stageReference(ctx context.Context, ref string) error {
	_, err := l.db.ExecContext(ctx, `INSERT INTO connector_setup_refs(ref,eligible) VALUES(?,?)`,
		ref, l.now().Add(20*time.Minute).UnixMilli())
	return err
}

func (l *sqliteLedger) outdatedSetupReferences(ctx context.Context) ([]string, error) {
	now := l.now().UnixMilli()
	if _, err := l.db.ExecContext(ctx, `DELETE FROM connector_setup_flows WHERE expires<=?`, now); err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT ref FROM connector_setup_refs r WHERE eligible<=?
		AND NOT EXISTS (SELECT 1 FROM connector_setup_links a WHERE a.ref=r.ref)
		AND NOT EXISTS (SELECT 1 FROM connector_setup_flows f WHERE f.ref=r.ref)
		AND NOT EXISTS (SELECT 1 FROM connector_setup_settings s, json_each(s.body,'$.Refs') j WHERE j.value=r.ref)
		LIMIT 32`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []string
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

func (l *sqliteLedger) forgetSetupReference(ctx context.Context, ref string) error {
	_, err := l.db.ExecContext(ctx, `DELETE FROM connector_setup_refs WHERE ref=?`, ref)
	return err
}

func (l *sqliteLedger) revokeSetup(ctx context.Context, id string) error {
	return l.jobTransaction(ctx, func(tx *sql.Tx, _ int64) error { return revokeSetupInTx(ctx, tx, id) })
}

func (l *sqliteLedger) markSetupReferenceReady(ctx context.Context, ref string) error {
	_, err := l.db.ExecContext(ctx, `UPDATE connector_setup_refs SET eligible=? WHERE ref=?`, l.clockMillis(), ref)
	return err
}

func revokeSetupInTx(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM connector_setup_flows WHERE connection_id=?`, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO connector_setup_links(connection_id,body,ref) VALUES(?,'{"Revoked":true}','')
		ON CONFLICT(connection_id) DO UPDATE SET body=excluded.body,ref=''`, id)
	return err
}
