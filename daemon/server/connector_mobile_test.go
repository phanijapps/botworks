package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zbot/daemon/connectorworker"
	"zbot/daemon/server/apigen"
)

func TestMobileConnectorApprovalScope(t *testing.T) {
	oldBind := exposedBind
	exposedBind = true
	t.Cleanup(func() { exposedBind = oldBind })
	home := t.TempDir()
	ledger, err := connectorworker.OpenLedger(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	worker, lifecycle, stop := connectorworker.StartLifecycle(t.Context(), home, "", connectorworker.EventIntake(ledger, connectorworker.TargetPolicy{
		Resolve: func(_ context.Context, name string) (string, string, bool) { return name, "fixture", name == "lead" },
	}), connectorworker.Dispatch{}, nil)
	defer stop()
	workerServer := httptest.NewServer(worker)
	defer workerServer.Close()
	if err := lifecycle.ConfigureManagedWorkers(t.Context(), workerServer.URL); err != nil {
		t.Fatal(err)
	}
	defer lifecycle.StopManagedWorkers()
	archive, err := os.ReadFile(filepath.Join("..", "..", "scripts", "connectors", "echo.zip"))
	if err != nil {
		t.Fatal(err)
	}
	review, err := lifecycle.ReviewArchive(t.Context(), archive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lifecycle.InstallPackage(t.Context(), review.ReviewId, review.Commit); err != nil {
		t.Fatal(err)
	}
	s := &Server{connectorLifecycle: lifecycle, apiToken: "fixture-operator"}
	router := s.Routes()
	const mobile = "http://192.0.2.1:8787"
	const local = "http://127.0.0.1:8787"
	const mobilePath = "/api/connectors/mobile-access"
	const adminPath = "/api/admin/connectors/mobile-access"
	request := func(method, host, path, origin, peer, auth, credential, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, host+path, strings.NewReader(body))
		r.RemoteAddr = peer
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if credential != "" {
			r.Header.Set(mobileConnectorHeader, credential)
		}
		if method != "GET" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	const peer = "192.0.2.5:1234"
	const loop = "127.0.0.1:1234"
	request("POST", mobile, mobilePath, "http://evil.test", peer, "", "", "{}", 403)
	w := request("POST", mobile, mobilePath, mobile, peer, "", "", "{}", 200)
	var opened apigen.ConnectorMobileRequest
	if err := json.Unmarshal(w.Body.Bytes(), &opened); err != nil || opened.Code == "" || opened.Credential == "" {
		t.Fatal("missing request", err)
	}
	request("POST", mobile, mobilePath, mobile, peer, "", "", "{}", 409)
	request("GET", mobile, mobilePath, "", "192.0.2.6:1234", "", opened.Credential, "", 401)
	request("GET", mobile, mobilePath, "", peer, "", "incorrect-credential", "", 401)
	w = request("GET", mobile, mobilePath, "", peer, "", opened.Credential, "", 200)
	if !strings.Contains(w.Body.String(), `"state":"pending"`) || strings.Contains(w.Body.String(), opened.Credential) {
		t.Fatal("incorrect pending status")
	}
	request("POST", mobile, mobilePath+"/echo/activate", mobile, peer, "", opened.Credential, `{"agent":"lead","scope":"local"}`, 403)
	request("GET", mobile, adminPath, "", peer, "fixture-operator", opened.Credential, "", 403)
	w = request("GET", local, adminPath, "", loop, "fixture-operator", "", "", 200)
	if !strings.Contains(w.Body.String(), opened.Code) || strings.Contains(w.Body.String(), opened.Credential) {
		t.Fatal("desktop must see only the matching code")
	}
	request("PUT", local, adminPath, local, loop, "fixture-operator", "", `{"code":"stale","approve":true}`, 409)
	request("PUT", local, adminPath, local, loop, "fixture-operator", "", `{"code":"`+opened.Code+`","approve":true}`, 200)
	w = request("GET", mobile, mobilePath, "", peer, "", opened.Credential, "", 200)
	if !strings.Contains(w.Body.String(), `"state":"approved"`) || !strings.Contains(w.Body.String(), `"app_id":"echo"`) {
		t.Fatal("approval missing")
	}
	request("GET", mobile, "/api/admin/connectors", "", peer, "", opened.Credential, "", 403)
	request("POST", mobile, "/api/admin/connectors/packages/review", mobile, peer, "", opened.Credential, `{"git_url":"https://example.test/connector"}`, 403)
	request("POST", mobile, mobilePath+"/echo/activate", "http://evil.test", peer, "", opened.Credential, `{"agent":"lead","scope":"local"}`, 403)
	// The approved mobile browser starts the real Echo worker in the disposable home.
	request("POST", mobile, mobilePath+"/echo/activate", mobile, peer, "", opened.Credential, `{"agent":"lead","scope":"local"}`, 204)
	inventory, err := lifecycle.Inventory(t.Context())
	if err != nil || len(inventory.Apps) != 1 || len(inventory.Apps[0].Connections) != 1 || inventory.Apps[0].Connections[0].WorkerStatus != "manifest_received" {
		t.Fatalf("mobile worker did not announce: %v", err)
	}
	// Revoke while a previously authorized request is still decoding its body.
	body := strings.NewReader(`{"agent":"lead","scope":"local"}`)
	delayed := mobileTestReader(func(p []byte) (int, error) {
		if body.Len() == len(`{"agent":"lead","scope":"local"}`) {
			request("PUT", local, adminPath, local, loop, "fixture-operator", "", `{"code":"`+opened.Code+`","approve":false}`, 200)
		}
		return body.Read(p)
	})
	activation := httptest.NewRequest("POST", mobile+mobilePath+"/echo/activate", delayed)
	activation.RemoteAddr = peer
	activation.Header.Set("Origin", mobile)
	activation.Header.Set("Content-Type", "application/json")
	activation.Header.Set(mobileConnectorHeader, opened.Credential)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, activation)
	if w.Code != 403 {
		t.Fatalf("revoked delayed activation returned %d", w.Code)
	}
	request("GET", mobile, mobilePath, "", peer, "", opened.Credential, "", 401)
	request("POST", mobile, mobilePath+"/echo/activate", mobile, peer, "", opened.Credential, `{"agent":"lead","scope":"local"}`, 403)
	request("POST", mobile, mobilePath, mobile, peer, "", "", "{}", 200)
	s.connectorMobile.expires = time.Now().Add(-time.Second)
	request("POST", mobile, mobilePath, mobile, peer, "", "", "{}", 200)
}

type mobileTestReader func([]byte) (int, error)

func (r mobileTestReader) Read(p []byte) (int, error) { return r(p) }
