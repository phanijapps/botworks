package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/wardtest"
)

func TestOnboardingStarterAndProgress(t *testing.T) {
	home := t.TempDir()
	dirs := registry.Dirs{Agents: filepath.Join(home, "agents"), Skills: filepath.Join(home, "skills")}
	for _, dir := range []string{dirs.Agents, dirs.Skills} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Fresh homes seed companion examples. They are not configured ward assistants.
	if err := os.WriteFile(filepath.Join(dirs.Agents, "planner-agent.example.yaml"), []byte("name: planner-agent\ndescription: Example planner\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	reg.LoadAll(dirs)
	ward, err := wardtest.New(filepath.Join(t.TempDir(), "vault"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{home: home, reg: reg, wards: ward}
	routes := s.Routes()
	request := func(method, path, body string, forwarded bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost:8787"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Content-Type", "application/json")
		if forwarded {
			req.Header.Set("X-Forwarded-For", "192.0.2.1")
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, req)
		return w
	}
	read := func() apigen.OnboardingState {
		t.Helper()
		w := request(http.MethodGet, "/api/onboarding", "", false)
		var state apigen.OnboardingState
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil {
			t.Fatalf("GET %d %s", w.Code, w.Body)
		}
		return state
	}
	initial := read()
	if initial.Status != "available" || !initial.Operator || len(initial.Collections) != 6 {
		t.Fatalf("initial: %+v", initial)
	}
	// A configured companion is an existing installation, even without a ward.
	custom := filepath.Join(dirs.Agents, "custom.yaml")
	if err := os.WriteFile(custom, []byte("name: custom-agent\ndescription: Custom assistant\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reg.LoadAll(dirs)
	if got := read(); got.Status != "existing" {
		t.Fatalf("custom agent: %+v", got)
	}
	if err := os.Remove(custom); err != nil {
		t.Fatal(err)
	}
	reg.LoadAll(dirs)
	var names []string
	for _, pack := range initial.Collections {
		for _, skill := range pack.Skills {
			names = append(names, skill.Name)
		}
	}
	if len(names) != 42 {
		t.Fatalf("skills %d", len(names))
	}
	if w := request(http.MethodPut, "/api/onboarding", `{"revision":0,"status":"in_progress"}`, true); w.Code != 403 {
		t.Fatalf("proxy mutation %d", w.Code)
	}
	if w := request(http.MethodPut, "/api/onboarding", `{"revision":0,"status":"in_progress"}`, false); w.Code != 200 {
		t.Fatalf("start %d %s", w.Code, w.Body)
	}
	if got := read(); got.Status != "in_progress" || got.Revision != 1 {
		t.Fatalf("progress %+v", got)
	}
	if w := request(http.MethodPut, "/api/onboarding", `{"revision":0,"status":"skipped"}`, false); w.Code != 409 {
		t.Fatalf("stale %d", w.Code)
	}
	body, _ := json.Marshal(map[string]any{"skills": names})
	if w := request(http.MethodPost, "/api/onboarding/skills", string(body), true); w.Code != 403 {
		t.Fatalf("proxy install %d", w.Code)
	}
	if w := request(http.MethodPost, "/api/onboarding/skills", `{"skills":["missing"]}`, false); w.Code != 400 {
		t.Fatalf("unknown %d", w.Code)
	}
	w := request(http.MethodPost, "/api/onboarding/skills", string(body), false)
	if w.Code != 200 {
		t.Fatalf("install %d %s", w.Code, w.Body)
	}
	var result apigen.SkillInstallResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 42 {
		t.Fatalf("results %d", len(result.Results))
	}
	for _, item := range result.Results {
		if item.Status != "created" {
			t.Fatalf("install %+v", item)
		}
	}
	if got := len(reg.Snapshot().Skills); got != 42 {
		t.Fatalf("registry %d", got)
	}
	w = request(http.MethodPost, "/api/onboarding/skills", string(body), false)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	for _, item := range result.Results {
		if item.Status != "skipped" {
			t.Fatalf("retry %+v", item)
		}
	}
	if w := request(http.MethodPut, "/api/onboarding", `{"revision":1,"status":"skipped"}`, false); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if read().Status != "skipped" {
		t.Fatal("skip not persisted")
	}
}
