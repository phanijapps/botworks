// Package store owns Karta's local SQLite database at
// ~/.zbot/data/zbot.db: the eternal chat conversation, its execution
// tree, append-only messages, compaction markers, and durable timeline
// events. Pure-Go driver (modernc.org/sqlite — no cgo). Everything is
// append-only; no API here rewrites or deletes rows. History selection
// for providers goes through HistoryWindow (compaction-aware,
// exchange-complete); display reads go through Replay.
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// SchemaVersion bumps on schema changes; bootstrap is idempotent.
const SchemaVersion = 32

// Message is one conversation turn row. PromptTokens/CompletionTokens
// are REQUEST usage from the completion response (nullable; not content
// size — they bill the whole request context and are not summable as
// message size). Provider/Model carry provenance on assistant rows.
type Message struct {
	Attachments      []Attachment
	SubmissionID     string
	Surface          string
	ID               string
	SessionID        string
	ExecutionID      string
	Seq              int64
	Role             string // user|assistant|tool|system|summary
	Agent            string // the acting agent ("root" or a sub-agent's name); "" on legacy rows reads as root
	Content          string
	ResponseReplay   string `json:"-"` // private account-bound Responses history
	Reasoning        string // the model's thinking text (assistant rows; "" when none)
	ToolCalls        string // JSON array (assistant intent rows)
	ToolCallID       string
	ToolName         string
	Provider         string
	Model            string
	PromptTokens     sql.NullInt64
	CompletionTokens sql.NullInt64
	CreatedAt        time.Time
}

// Session is a conversation row (the session model: type + ward
// binding; 'default' — the eternal quick chat — is type chat).
type Session struct {
	ID        string
	Title     string
	Type      string
	Ward      string
	Agent     string
	CreatedAt time.Time
}

var schemaSQL = `
CREATE TABLE IF NOT EXISTS sessions (
    id          TEXT PRIMARY KEY,
    title       TEXT,
    type        TEXT NOT NULL DEFAULT 'chat',
    ward        TEXT,
    agent       TEXT,
    created_at  TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS executions (
    id          TEXT PRIMARY KEY,
    session_id  TEXT NOT NULL REFERENCES sessions(id),
    parent_id   TEXT REFERENCES executions(id),
    agent       TEXT NOT NULL DEFAULT 'default',
    task        TEXT,
    status      TEXT NOT NULL,
    delegation  TEXT NOT NULL DEFAULT 'root',
    error       TEXT,
    tokens_in   INTEGER NOT NULL DEFAULT 0,
    tokens_out  INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    finished_at TEXT,
    daemon_id   TEXT
);
CREATE INDEX IF NOT EXISTS idx_executions_session ON executions(session_id);
CREATE INDEX IF NOT EXISTS idx_executions_parent  ON executions(parent_id);
CREATE TABLE IF NOT EXISTS messages (
    id                TEXT PRIMARY KEY,
    session_id        TEXT NOT NULL REFERENCES sessions(id),
    execution_id      TEXT NOT NULL REFERENCES executions(id),
    seq               INTEGER NOT NULL,
    role              TEXT NOT NULL,
    content           TEXT NOT NULL,
    reasoning         TEXT,
    tool_calls        TEXT,
    tool_call_id      TEXT,
    tool_name         TEXT,
    provider          TEXT,
    model             TEXT,
    prompt_tokens     INTEGER,
    completion_tokens INTEGER,
    created_at        TEXT NOT NULL,
    UNIQUE(session_id, seq)
);
CREATE INDEX IF NOT EXISTS idx_messages_execution ON messages(execution_id);
CREATE TABLE IF NOT EXISTS compactions (
    id                 TEXT PRIMARY KEY,
    session_id         TEXT NOT NULL REFERENCES sessions(id),
    execution_id       TEXT REFERENCES executions(id),
    base_seq           INTEGER NOT NULL,
    summary_message_id TEXT NOT NULL REFERENCES messages(id),
    tokens_before      INTEGER NOT NULL,
    tokens_after       INTEGER NOT NULL,
    created_at         TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_compactions_scope ON compactions(session_id, execution_id, base_seq);
CREATE TABLE IF NOT EXISTS timeline_events (
    id           TEXT PRIMARY KEY,
    session_id   TEXT NOT NULL,
    execution_id TEXT,
    parent_id    TEXT,
    kind         TEXT NOT NULL,
    payload      TEXT NOT NULL,
    created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_events_session ON timeline_events(session_id, created_at);
CREATE TABLE IF NOT EXISTS app_settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS model_catalog (
    provider     TEXT PRIMARY KEY,
    model_ids    TEXT NOT NULL,
    refreshed_at TEXT NOT NULL
);
`

// Store is the local database handle. One writer connection keeps
// SQLite's locking simple; reads share it (SQLite serializes).
type Store struct {
	db   *sql.DB
	path string
}

// Path is the database file (reopen after a "restart" in tests).
func (s *Store) Path() string { return s.path }

// Open opens (creating if absent) the database at path with WAL mode,
// a busy timeout, and idempotent schema bootstrap.
// migrateReasoning adds the messages.reasoning column to databases created
// before it existed (guarded: absent column only). The house pattern for a
// schema with no migration framework.
// migrateSessionType carries pre-existing sessions tables to the
// session model (add-chat-modes): the toggle-era `mode` column RENAMES
// to `type` (SQLite ≥3.25), and the `ward` binding column is added.
// Fresh databases already carry both in schemaSQL. Idempotent.
type schemaExecutor interface {
	Exec(string, ...any) (sql.Result, error)
	Query(string, ...any) (*sql.Rows, error)
}

func migrateSessionType(db schemaExecutor) error {
	cols, err := tableColumns(db, "sessions")
	if err != nil {
		return err
	}
	if _, hasType := cols["type"]; !hasType {
		if _, hasMode := cols["mode"]; hasMode {
			if _, err := db.Exec(`ALTER TABLE sessions RENAME COLUMN mode TO type`); err != nil {
				return fmt.Errorf("store: migrate session type (rename): %w", err)
			}
		} else if _, err := db.Exec(`ALTER TABLE sessions ADD COLUMN type TEXT NOT NULL DEFAULT 'chat'`); err != nil {
			return fmt.Errorf("store: migrate session type (add): %w", err)
		}
	}
	if _, hasWard := cols["ward"]; !hasWard {
		if _, err := db.Exec(`ALTER TABLE sessions ADD COLUMN ward TEXT`); err != nil {
			return fmt.Errorf("store: migrate session ward: %w", err)
		}
	}
	if _, hasAgent := cols["agent"]; !hasAgent {
		if _, err := db.Exec(`ALTER TABLE sessions ADD COLUMN agent TEXT`); err != nil {
			return fmt.Errorf("store: migrate session agent: %w", err)
		}
	}
	return nil
}

// tableColumns lists one table's column names (migration guards).
func tableColumns(db schemaExecutor, table string) (map[string]bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return nil, fmt.Errorf("store: probe %s columns: %w", table, err)
	}
	defer func() { _ = rows.Close() }()
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt any
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, fmt.Errorf("store: scan %s columns: %w", table, err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %s columns rows: %w", table, err)
	}
	return cols, nil
}

// migrateMessagesAgent adds the messages.agent column (run-legibility:
// the acting agent on every row) to databases created before it existed
// (guarded: absent column only) — the house pattern.
func migrateMessagesAgent(db schemaExecutor) error {
	cols, err := tableColumns(db, "messages")
	if err != nil {
		return err
	}
	if cols["agent"] {
		return nil // already present
	}
	if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN agent TEXT NOT NULL DEFAULT ''`); err != nil {
		return fmt.Errorf("store: messages.agent migration alter: %w", err)
	}
	return nil
}

func migrateReasoning(db *sql.DB) error {
	cols, err := tableColumns(db, "messages")
	if err != nil {
		return err
	}
	if cols["reasoning"] {
		return nil // already present
	}
	if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN reasoning TEXT`); err != nil {
		return fmt.Errorf("store: reasoning migration alter: %w", err)
	}
	return nil
}

// migrateDaemonID adds executions.daemon_id to databases created before
// the lifetime stamp existed (so the boot orphan sweep can read it).
func migrateDaemonID(db *sql.DB) error {
	cols, err := tableColumns(db, "executions")
	if err != nil {
		return err
	}
	if cols["daemon_id"] {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE executions ADD COLUMN daemon_id TEXT`); err != nil {
		return fmt.Errorf("store: daemon_id migration alter: %w", err)
	}
	return nil
}

// Open opens (creating if absent) the database at path with WAL mode,
// busy timeout, and foreign keys enforced (see the schema block above),
// then applies guarded migrations for databases created before later
// columns existed.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("store: ensure %s: %w", filepath.Dir(path), err)
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	tx, err := db.Begin()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: begin schema bootstrap: %w", err)
	}
	if _, err := tx.Exec(schemaSQL + delegationResultSQL + sessionStateSQL + wardDeletionSQL + localPolicySQL + goalAttemptSQL + goalAttemptProviderSQL + goalAttemptVerdictSQL + synthesisAttemptSQL + researchIntentSQL + feedHistorySQL + childFeedAuditSQL + guardedChildFeedAuditSQL + mcpHistoryV2SQL + mcpHistorySQL + childMCPAuditSQL + childMCPHistorySQL + mcpRefusalSQL + retiredChildrenSQL + toolfreeChildSQL + nativeFetchHistorySQL + childNativeFetchSQL + nativeFetchRefusalSQL + nativeWardBindingSQL + controlHistorySQL + controlRefusalSQL + childControlHistorySQL + steeringReceiptSQL + wardReadHistorySQL + toolIntentAuditSQL + surfaceAssetsSQL + attachmentSchema + goalSubmissionSchema + sessionDraftSQL); err != nil {
		_ = tx.Rollback() //nolint:errcheck // preserve the bootstrap error
		_ = db.Close()
		return nil, fmt.Errorf("store: bootstrap schema: %w", err)
	}
	if err := tx.Commit(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: commit schema bootstrap: %w", err)
	}
	if err := migrateIntentTrigger(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrateReasoning(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrateResponseReplay(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrateSurface(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrateAttachments(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: migrate attachments: %w", err)
	}
	if err := migrateDaemonID(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrateNativeFetchNamed(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: migrate native fetch identity: %w", err)
	}
	if err := migrateSteeringReceiptAnchor(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: migrate steering receipt anchor: %w", err)
	}
	if err := migrateWardReadOutcome(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: migrate ward read outcome: %w", err)
	}
	// Guarded migrations are idempotent, but may fail after schema creation.
	// Mark the version only after all of them have succeeded.
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion)); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: set schema version: %w", err)
	}
	return &Store{db: db, path: path}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Append inserts one message with its per-session seq assigned ATOMICALLY
// inside the INSERT (the agentzero trick — no next-seq race).
func (s *Store) Append(m Message) (Message, error) {
	return appendMessage(s.db, m)
}

type messageWriter interface {
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
}

func appendMessage(db messageWriter, m Message) (Message, error) {
	if m.SessionID == "" || m.ExecutionID == "" || m.Role == "" {
		return m, fmt.Errorf("store: append requires session, execution, and role")
	}
	m.CreatedAt = time.Now().UTC()
	_, err := db.Exec(`INSERT INTO messages
		(id, session_id, execution_id, seq, role, agent, content, reasoning, tool_calls, tool_call_id, tool_name,
		 provider, model, prompt_tokens, completion_tokens, created_at, surface,response_replay)
		VALUES (?, ?, ?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM messages WHERE session_id = ?),
		        ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.SessionID, m.ExecutionID, m.SessionID,
		m.Role, m.Agent, m.Content, nullStr(m.Reasoning), nullStr(m.ToolCalls), nullStr(m.ToolCallID), nullStr(m.ToolName),
		nullStr(m.Provider), nullStr(m.Model), m.PromptTokens, m.CompletionTokens, fmtTime(m.CreatedAt), nullStr(m.Surface), nullStr(m.ResponseReplay))
	if err != nil {
		return m, fmt.Errorf("store: append: %w", err)
	}
	// Read back the assigned seq (single-writer: safe).
	row := db.QueryRow(`SELECT seq FROM messages WHERE id = ?`, m.ID)
	if err := row.Scan(&m.Seq); err != nil {
		return m, fmt.Errorf("store: append readback: %w", err)
	}
	return m, nil
}

// SessionUpdated returns the session's recency hint — the latest
// message time, falling back to creation (the list endpoint's rule;
// single-session reads reuse it for contract fidelity).
func (s *Store) SessionUpdated(sessionID string) (string, error) {
	var updated string
	err := s.db.QueryRow(`SELECT COALESCE((SELECT MAX(created_at) FROM messages WHERE session_id = ?), created_at)
		FROM sessions WHERE id = ?`, sessionID, sessionID).Scan(&updated)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: session updated: %w", err)
	}
	return updated, nil
}

// Replay returns rows with seq > afterSeq in order, bounded by limit.
func (s *Store) Replay(sessionID string, afterSeq int64, limit int) ([]Message, error) {
	rows, err := s.db.Query(`SELECT id, session_id, execution_id, seq, role, content, COALESCE(agent, ''),
		COALESCE(reasoning, ''), COALESCE(tool_calls, ''), COALESCE(tool_call_id, ''), COALESCE(tool_name, ''),
		COALESCE(provider, ''), COALESCE(model, ''), prompt_tokens, completion_tokens, created_at, COALESCE(surface, ''), attachment_meta, submission_id, COALESCE(response_replay, '')
		FROM messages WHERE session_id = ? AND seq > ? ORDER BY seq LIMIT ?`,
		sessionID, afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("store: replay: %w", err)
	}
	return scanMessages(rows)
}

// LatestSeq returns the session's highest seq (0 when empty).
func (s *Store) LatestSeq(sessionID string) (int64, error) {
	var seq sql.NullInt64
	if err := s.db.QueryRow(`SELECT MAX(seq) FROM messages WHERE session_id = ?`, sessionID).Scan(&seq); err != nil {
		return 0, fmt.Errorf("store: latest seq: %w", err)
	}
	if !seq.Valid {
		return 0, nil
	}
	return seq.Int64, nil
}

// Session returns the session row (nil when absent).
func (s *Store) Session(sessionID string) (*Session, error) {
	var sess Session
	var created string
	err := s.db.QueryRow(`SELECT id, COALESCE(title,''), COALESCE(type,'chat'), COALESCE(ward,''), COALESCE(agent,''), created_at FROM sessions WHERE id = ?`, sessionID).
		Scan(&sess.ID, &sess.Title, &sess.Type, &sess.Ward, &sess.Agent, &created)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: session: %w", err)
	}
	sess.CreatedAt, _ = time.Parse(time.RFC3339, created)
	return &sess, nil
}

func scanMessages(rows *sql.Rows) ([]Message, error) {
	defer func() { _ = rows.Close() }()
	var out []Message
	for rows.Next() {
		var m Message
		var created, attachmentMeta string
		if err := rows.Scan(&m.ID, &m.SessionID, &m.ExecutionID, &m.Seq, &m.Role, &m.Content, &m.Agent,
			&m.Reasoning, &m.ToolCalls, &m.ToolCallID, &m.ToolName, &m.Provider, &m.Model,
			&m.PromptTokens, &m.CompletionTokens, &created, &m.Surface, &attachmentMeta, &m.SubmissionID, &m.ResponseReplay); err != nil {
			return nil, fmt.Errorf("store: scan: %w", err)
		}
		if err := readAttachmentMeta(&m, attachmentMeta); err != nil {
			return nil, err
		}
		m.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, m)
	}
	return out, rows.Err()
}

func now() string                { return fmtTime(time.Now().UTC()) }
func fmtTime(t time.Time) string { return t.Format(time.RFC3339Nano) }

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// CreateChildExecution records one delegated child execution under a
// parent, returning its id. The executions table's parent_id + delegation
// columns carry the tree.
func (s *Store) CreateChildExecution(sessionID, parentExecID, agentName string) (string, error) {
	if sessionID == "" || parentExecID == "" || agentName == "" {
		return "", fmt.Errorf("store: child identity is incomplete")
	}
	id := fmt.Sprintf("exec-child-%s-%d-%d", agentName, time.Now().UnixNano(), childSeq.Add(1))
	res, err := s.db.Exec(`INSERT INTO executions (id, session_id, parent_id, agent, status, delegation, created_at)
		SELECT ?, ?, id, ?, 'running', ?, ? FROM executions WHERE id = ? AND session_id = ?`,
		id, sessionID, agentName, agentName, now(), parentExecID, sessionID)
	if err != nil {
		return "", fmt.Errorf("store: create child execution: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", fmt.Errorf("store: child execution result: %w", err)
	}
	if n != 1 {
		return "", fmt.Errorf("store: child parent is unavailable in session")
	}
	return id, nil
}

// DB exposes the raw handle for tests that need to inject schema-level
// faults (triggers, aborts). Production code must use the typed methods.
func (s *Store) DB() *sql.DB { return s.db }
