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
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/registry"
)

func TestSharedSkillSourceToggle(t *testing.T) {
	home, shared := t.TempDir(), t.TempDir()
	managed := filepath.Join(home, "skills")
	for _, dir := range []string{filepath.Join(home, "config"), managed, filepath.Join(shared, "example")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(shared, "example", "SKILL.md"), []byte("---\nname: example\ndescription: Example skill\n---\nShared instructions"), 0600); err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	reg.LoadAll(registry.Dirs{Skills: managed, SharedSkills: shared})
	s := &Server{reg: reg, home: home}
	routes := s.Routes()
	request := func(method, path, body string, remote bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost:8787"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		if remote {
			req.Header.Set("X-Forwarded-For", "192.0.2.1")
		}
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, req)
		return w
	}
	endpoint := "/api/skill-sources/shared"
	if w := request(http.MethodPut, endpoint, `{"enabled":true}`, true); w.Code != 403 {
		t.Fatalf("remote: %d", w.Code)
	}
	if w := request(http.MethodPut, endpoint, `{}`, false); w.Code != 400 {
		t.Fatalf("missing enabled: %d", w.Code)
	}
	w := request(http.MethodPut, endpoint, `{"enabled":true}`, false)
	var status apigen.SharedSkillSource
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &status) != nil || !status.Enabled || status.Count != 1 {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	if _, enabled, err := config.SharedSkillSource(home); err != nil || !enabled {
		t.Fatalf("persisted: %v %v", enabled, err)
	}
	w = request(http.MethodGet, "/api/skills/example", "", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"shared":true`) {
		t.Fatalf("detail: %d %s", w.Code, w.Body)
	}
	if w := request(http.MethodDelete, "/api/skills/example", "", false); w.Code != 409 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := request(http.MethodPut, endpoint, `{"enabled":false}`, false); w.Code != 200 {
		t.Fatalf("disable: %d %s", w.Code, w.Body)
	}
	if w := request(http.MethodGet, "/api/skills/example", "", false); w.Code != 404 {
		t.Fatalf("disabled detail: %d", w.Code)
	}
	if _, err := os.Stat(filepath.Join(shared, "example", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
}
