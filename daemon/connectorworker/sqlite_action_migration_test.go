//go:build unix

package connectorworker

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestConnectorActionMigrationPreservesReplyAndDrain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old-ledger.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(ON)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	legacy, _, _ := strings.Cut(jobTable, ",\n    action BLOB")
	legacy = strings.Replace(legacy, "acceptance_id TEXT UNIQUE", "acceptance_id TEXT NOT NULL UNIQUE", 1) + "\n);"
	schema := strings.Replace(ledgerSchema, jobTable, legacy, 1)
	_, err = db.ExecContext(t.Context(), schema+`
		INSERT INTO connector_events(scope,event_id,acceptance_id,payload,binding,session_id,agent,ward,reserved,status)
			VALUES('integration:a','old-event','acceptance','{}','{}','session','lead','ward',1,'completed');
		INSERT INTO connector_jobs(job_id,acceptance_id,scope,payload,budget,retention,evidence_key,attempt,status)
			VALUES('old-reply','acceptance','integration:a','{}',2,120,'',1,'begun');
		INSERT INTO connector_job_leases(job_id,attempt,scope,owner,claim_id,mode,token,expires,retained)
			VALUES('old-reply',1,'integration:a','owner','old-claim','execute','token',100,1000);
		INSERT INTO connector_draining_leases(job_id,attempt,deadline) VALUES('old-reply',1,90);`)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateActionJobs(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := migrateActionJobs(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var status, token string
	var deadline int
	if err := db.QueryRowContext(t.Context(), `SELECT j.status,l.token,d.deadline
		FROM connector_jobs j JOIN connector_job_leases l USING(job_id) JOIN connector_draining_leases d USING(job_id,attempt)
		WHERE j.job_id='old-reply'`).Scan(&status, &token, &deadline); err != nil || status != jobBegun || token != "token" || deadline != 90 {
		t.Fatalf("existing reply changed after migration: %q %q %d %v", status, token, deadline, err)
	}
	if _, err := db.ExecContext(t.Context(), `DELETE FROM connector_events WHERE acceptance_id='acceptance'`); err != nil {
		t.Fatal(err)
	}
	var drains int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM connector_draining_leases`).Scan(&drains); err != nil || drains != 0 {
		t.Fatalf("migrated reply lost its cascade: %d %v", drains, err)
	}
}
