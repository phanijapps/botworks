package connectorworker

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// resumeIntent records approval independently of a daemon-lifetime worker.
type resumeIntent struct {
	ApprovedAt      int64  `json:"ApprovedAt"`
	ApprovalOrigin  string `json:"ApprovalOrigin"`
	ID              string `json:"ID"`
	App             string `json:"App"`
	Launch          string `json:"Launch"`
	Revision        string `json:"Revision"`
	Agent           string `json:"Agent"`
	AgentID         string `json:"AgentID"`
	WardID          string `json:"WardID"`
	Scope           string `json:"Scope"`
	PackageRevision string `json:"PackageRevision"`
	Tree            string `json:"Tree"`
	Definition      string `json:"Definition"`
	Runtime         string `json:"Runtime"`
	Desired         bool   `json:"Desired"`
	Automatic       bool   `json:"Automatic"`
	Cutoff          int    `json:"Cutoff"`
	State           string `json:"State"`
	Reason          string `json:"Reason"`
	Attempts        int    `json:"Attempts"`
	LastAttempt     int64  `json:"LastAttempt"`
	NextAttempt     int64  `json:"NextAttempt"`
	ReadySince      int64  `json:"ReadySince"`
}

type resumeStore interface {
	resumeIntents(context.Context) (map[string]resumeIntent, error)
	resumeIntent(context.Context, string) (resumeIntent, error)
	saveResume(context.Context, resumeIntent, string) error
	reconcileManagedWork(context.Context, string, int) error
	resetResumeApprovals(context.Context) error
}

const resumeSchema = `
CREATE TABLE IF NOT EXISTS connector_resume_intents (
 connection_id TEXT PRIMARY KEY,
 body BLOB NOT NULL
);
`

func (l *sqliteLedger) resumeIntents(ctx context.Context) (map[string]resumeIntent, error) {
	rows, err := l.db.QueryContext(ctx, "SELECT connection_id,body FROM connector_resume_intents")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]resumeIntent{}
	for rows.Next() {
		var id string
		var body []byte
		var intent resumeIntent
		if err := rows.Scan(&id, &body); err != nil {
			return nil, err
		}
		if err := decodeResumeIntent(body, id, &intent); err != nil {
			return nil, errRegistration
		}
		result[id] = intent
	}
	return result, rows.Err()
}

func decodeResumeIntent(body []byte, id string, intent *resumeIntent) error {
	if !ValidLifecycleDocument(body, intent) || json.Unmarshal(body, intent) != nil || intent.ID != id || !validResumeIntent(*intent) {
		return errRegistration
	}
	return nil
}

func validResumeIntent(intent resumeIntent) bool {
	return identifier.MatchString(intent.ID) && identifier.MatchString(intent.App) && identifier.MatchString(intent.Launch) &&
		identifier.MatchString(intent.Agent) && identifier.MatchString(intent.Scope) && identifier.MatchString(intent.Revision) &&
		commitPattern.MatchString(intent.PackageRevision) && lifecycleRevision.MatchString(intent.Tree) && lifecycleRevision.MatchString(intent.Definition) &&
		intent.Runtime != "" && len(intent.Runtime) <= 8192 && intent.Cutoff >= 0 && intent.Attempts >= 0 && intent.Attempts <= 3 &&
		intent.ApprovedAt >= 0 && (intent.ApprovalOrigin == "" || intent.ApprovalOrigin == "local_operator") &&
		intent.LastAttempt >= 0 && intent.NextAttempt >= 0 && intent.ReadySince >= 0 &&
		(!intent.Automatic || intent.AgentID != "" && intent.WardID != "") &&
		slices.Contains([]string{"stopped", "starting", "ready", "retry_wait", "attention_required", "paused"}, intent.State)
}

func (l *sqliteLedger) resumeIntent(ctx context.Context, id string) (resumeIntent, error) {
	var intent resumeIntent
	var body []byte
	err := l.db.QueryRowContext(ctx, "SELECT body FROM connector_resume_intents WHERE connection_id=?", id).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return intent, nil
	}
	if err != nil {
		return intent, err
	}
	err = decodeResumeIntent(body, id, &intent)
	return intent, err
}

func (l *sqliteLedger) saveResume(ctx context.Context, intent resumeIntent, previous string) error {
	if !validResumeIntent(intent) {
		return errRegistration
	}
	body, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	var result sql.Result
	if previous == "" {
		result, err = l.db.ExecContext(ctx, "INSERT INTO connector_resume_intents(connection_id,body) VALUES (?,?) ON CONFLICT DO NOTHING", intent.ID, body)
	} else {
		result, err = l.db.ExecContext(ctx, "UPDATE connector_resume_intents SET body=? WHERE connection_id=? AND json_extract(body,'$.Revision')=?", body, intent.ID, previous)
	}
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return ErrLifecycleStale
	}
	return err
}

// Cutoffs and intent revisions are committed together. Pausing an app retains
// its individual preferences. Resuming binds only the new reversible cutoff.
func updateResumeCutoffs(ctx context.Context, tx *sql.Tx, planInputAction, scope string, impacts []resumeCutoff) error {
	for _, impact := range impacts {
		desired := planInputAction != "enable" && (planInputAction != "disable" || scope != "app")
		state := "stopped"
		if planInputAction == "disable" && scope == "app" {
			state = "paused"
		}
		if planInputAction == "enable" {
			_, err := tx.ExecContext(ctx, `UPDATE connector_resume_intents SET body=json_set(body,'$.Revision',?,'$.Cutoff',COALESCE((SELECT generation FROM connector_lifecycle_cutoffs WHERE connection_id=?),0),'$.State','stopped','$.Reason','','$.NextAttempt',0) WHERE connection_id=?`, rand.Text(), impact.ID, impact.ID)
			if err != nil {
				return err
			}
			continue
		}
		query := `UPDATE connector_resume_intents SET body=json_set(body,'$.Revision',?,'$.State',?,'$.Reason','','$.NextAttempt',0`
		if desired {
			query += `,'$.Desired',json('false')`
		}
		query += `) WHERE connection_id=?`
		if _, err := tx.ExecContext(ctx, query, rand.Text(), state, impact.ID); err != nil {
			return err
		}
	}
	return nil
}

type resumeCutoff struct{ ID string }

// Old managed read invocations belong to the departed execution. Never
// transfer their leases or replay their payloads in a replacement worker.
func (l *sqliteLedger) reconcileManagedWork(ctx context.Context, id string, generation int) error {
	scope := integrationReceiptKey(id, "").scope
	return l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		var highWater int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(generation),0) FROM (SELECT json_extract(binding,'$.Generation') AS generation FROM connector_events WHERE scope=? UNION ALL SELECT json_extract(action,'$.Generation') FROM connector_jobs WHERE scope=? AND action IS NOT NULL)`, scope, scope).Scan(&highWater); err != nil {
			return err
		}
		if highWater > generation {
			return ErrLifecycleBlocked
		}
		if _, err := tx.ExecContext(ctx, `UPDATE connector_job_leases SET active=0 WHERE scope=? AND active=1 AND job_id IN (SELECT job_id FROM connector_jobs WHERE scope=? AND action IS NOT NULL AND status IN ('queued','leased','begun'))`, scope, scope); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE connector_jobs SET status=CASE WHEN status='begun' THEN 'failed' ELSE 'cancelled' END, action_error=CASE WHEN status='begun' THEN 'result_unavailable' ELSE 'action_cancelled' END,payload='',action_result=NULL,expires_at=?+retention*1000 WHERE scope=? AND action IS NOT NULL AND status IN ('queued','leased','begun')`, now, scope); err != nil {
			return err
		}
		var count int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM connector_jobs WHERE scope=? AND status='unknown'`, scope).Scan(&count)
		if err != nil {
			return err
		}
		if count != 0 {
			return ErrLifecycleBlocked
		}
		return nil
	})
}

func (m *Lifecycle) resumeStore() (resumeStore, error) {
	store, ok := m.ledger.(resumeStore)
	if !ok {
		return nil, errors.New("managed startup intent storage unavailable")
	}
	return store, nil
}

func (l *sqliteLedger) resetResumeApprovals(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `DELETE FROM connector_resume_intents`)
	return err
}

// ResetResumeApprovals is the explicit restore/recovery boundary.
func (m *Lifecycle) ResetResumeApprovals(ctx context.Context) error {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	store, err := m.resumeStore()
	if err != nil {
		return err
	}
	return store.resetResumeApprovals(ctx)
}
