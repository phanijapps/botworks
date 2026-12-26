package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	zbotstore "zbot/engine/einohand/lib/store"
)

func insertLegacyAnalystRow(t *testing.T, db *zbotstore.Store, sessionID, rootID, task string) string {
	t.Helper()
	id := fmt.Sprintf("exec-intent-%d", time.Now().UnixNano())
	if _, err := db.DB().Exec(`INSERT INTO executions (id, session_id, parent_id, agent, task, status, delegation, created_at)
		VALUES (?, ?, ?, 'intent-analyst', ?, 'running', 'intent-analyst', ?)`,
		id, sessionID, rootID, task, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRetrySynthesisUnavailable(t *testing.T) {
	server := &Server{}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8787/api/sessions/research/synthesis-retries", strings.NewReader(`{"source_attempt_id":"a"}`))
	req.Header.Set("Content-Type", "application/json")
	server.Routes().ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503 unavailable, got %d: %s", w.Code, w.Body.String())
	}
}
