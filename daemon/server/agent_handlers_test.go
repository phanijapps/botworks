package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
)

func newAgentTestServer(t *testing.T) (*Server, string, string) {
	t.Helper()
	home := t.TempDir()
	agDir := filepath.Join(home, "agents")
	if err := os.MkdirAll(agDir, 0o755); err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	reg.LoadAll(registry.Dirs{Agents: agDir})
	srv := New(nil, nil, nil, nil, nil, nil, nil, reg, nil, nil, nil, "test")
	return srv, home, agDir
}

func TestAgentCRUDHandlersRoundTripAndErrors(t *testing.T) {
	srv, home, agDir := newAgentTestServer(t)
	h := srv.Routes()
	folder := t.TempDir()

	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "http://localhost:8787"+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		h.ServeHTTP(w, req)
		return w
	}

	// 1. Create with full workflow fields including empty tools:[] and mcps:[].
	createBody := `{"name":"coder","display_name":"Coder","description":"Writes Go","folder":` + mustJSONStr(t, folder) + `,"tools":[],"mcps":[],"skills":false,"memory_recall":false,"memory_recall_limit":4,"compaction":"clear","max_steps":30,"max_parallel":4,"allowed_subagents":["reviewer"],"system_prompt":"Line A\nLine B\n"}`
	res := do(http.MethodPost, "/api/agents", createBody)
	if res.Code != http.StatusCreated {
		t.Fatalf("POST /api/agents = %d: %s", res.Code, res.Body.String())
	}
	var detail map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail["name"] != "coder" || detail["system_prompt"] != "Line A\nLine B\n" || detail["skills"] != false || detail["memory_recall"] != false {
		t.Fatalf("unexpected create detail: %+v", detail)
	}
	if tools, ok := detail["tools"].([]any); !ok || len(tools) != 0 {
		t.Fatalf("expected explicit empty tools [], got %#v", detail["tools"])
	}
	if mcps, ok := detail["mcps"].([]any); !ok || len(mcps) != 0 {
		t.Fatalf("expected explicit empty mcps [], got %#v", detail["mcps"])
	}

	// 2. Duplicate create -> 409 duplicate_name.
	if dup := do(http.MethodPost, "/api/agents", `{"name":"coder"}`); dup.Code != http.StatusConflict || !strings.Contains(dup.Body.String(), "duplicate_name") {
		t.Fatalf("duplicate create = %d: %s", dup.Code, dup.Body.String())
	}
	// 3. System agent create/delete -> 409 system_agent.
	if sys := do(http.MethodPost, "/api/agents", `{"name":"intent-analyst"}`); sys.Code != http.StatusConflict || !strings.Contains(sys.Body.String(), "system_agent") {
		t.Fatalf("system agent create = %d: %s", sys.Code, sys.Body.String())
	}
	if sysDel := do(http.MethodDelete, "/api/agents/intent-analyst", ""); sysDel.Code != http.StatusConflict || !strings.Contains(sysDel.Body.String(), "system_agent") {
		t.Fatalf("system agent delete = %d: %s", sysDel.Code, sysDel.Body.String())
	}
	// 4. Ancestor folder ("/", parent of home) -> 400 invalid_manifest; trailing JSON -> 400.
	if anc := do(http.MethodPost, "/api/agents", `{"name":"bad","folder":`+mustJSONStr(t, filepath.Dir(home))+`}`); anc.Code != http.StatusBadRequest {
		t.Fatalf("ancestor folder = %d: %s", anc.Code, anc.Body.String())
	}
	if tr := do(http.MethodPost, "/api/agents", `{"name":"ok"}{"extra":1}`); tr.Code != http.StatusBadRequest {
		t.Fatalf("trailing JSON = %d: %s", tr.Code, tr.Body.String())
	}
	// Oversized request body (>512 KiB) fails with 400 before parsing.
	oversized := `{"name":"huge","system_prompt":"` + strings.Repeat("a", (512<<10)+1024) + `"}`
	if big := do(http.MethodPost, "/api/agents", oversized); big.Code != http.StatusBadRequest {
		t.Fatalf("oversized body = %d: %s", big.Code, big.Body.String())
	}
	// 5. GET detail -> 200; unknown -> 404.
	if g := do(http.MethodGet, "/api/agents/coder", ""); g.Code != http.StatusOK || !strings.Contains(g.Body.String(), "Line B") {
		t.Fatalf("GET /api/agents/coder = %d: %s", g.Code, g.Body.String())
	}
	if miss := do(http.MethodGet, "/api/agents/nope", ""); miss.Code != http.StatusNotFound {
		t.Fatalf("GET missing = %d", miss.Code)
	}
	// 6. PATCH full-replace -> 200.
	if u := do(http.MethodPatch, "/api/agents/coder", `{"description":"New desc","ward":"My Ward","system_prompt":"New prompt"}`); u.Code != http.StatusOK || !strings.Contains(u.Body.String(), "My Ward") {
		t.Fatalf("PATCH /api/agents/coder = %d: %s", u.Code, u.Body.String())
	}
	// 7. Leftover .md file surfaces in GET /api/agents load_errors with kind "agent".
	if err := os.WriteFile(filepath.Join(agDir, "legacy.md"), []byte("---\nname: legacy\n---\nhi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv.reg.LoadAll(registry.Dirs{Agents: agDir})
	listRes := do(http.MethodGet, "/api/agents", "")
	if listRes.Code != http.StatusOK || !strings.Contains(listRes.Body.String(), `"kind":"agent"`) || !strings.Contains(listRes.Body.String(), "legacy.md") {
		t.Fatalf("GET /api/agents load_errors missing kind:agent: %d %s", listRes.Code, listRes.Body.String())
	}
	// 8. DELETE -> 204, then 404.
	if d := do(http.MethodDelete, "/api/agents/coder", ""); d.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d: %s", d.Code, d.Body.String())
	}
	if d2 := do(http.MethodDelete, "/api/agents/coder", ""); d2.Code != http.StatusNotFound {
		t.Fatalf("second DELETE = %d", d2.Code)
	}
}

func mustJSONStr(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
