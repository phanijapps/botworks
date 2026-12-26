package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"zbot/engine/einohand/lib/store"

	"zbot/daemon/artifacts"
	"zbot/zh/domain"
)

func TestArtifactHTTP(t *testing.T) {
	service, err := artifacts.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pending, err := service.Prepare(context.Background(), domain.ArtifactSource{SessionID: "session", Title: "Report", Filename: "report.txt"}, strings.NewReader("report bytes"))
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := pending.Commit(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{}
	server.SetArtifacts(service)
	handler := server.Routes()
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	response := request("GET", receipt.Content, "")
	if response.Code != http.StatusTemporaryRedirect {
		t.Fatalf("redirect %d %s", response.Code, response.Body)
	}
	target := response.Header().Get("Location")
	response = request("GET", target, "")
	if response.Code != 200 || response.Body.String() != "report bytes" {
		t.Fatalf("content %d %q", response.Code, response.Body.String())
	}
	response = request("HEAD", target, "")
	if response.Code != 200 || response.Body.Len() != 0 {
		t.Fatalf("HEAD %d %s", response.Code, response.Body)
	}
	req := httptest.NewRequest("GET", "http://127.0.0.1"+target, nil)
	req.Header.Set("Range", "bytes=0-5")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusPartialContent || w.Body.String() != "report" {
		t.Fatalf("range %d %q", w.Code, w.Body.String())
	}
	if thumbnail := request("GET", strings.TrimSuffix(target, "/content")+"/thumbnail", ""); thumbnail.Code != 503 {
		t.Fatalf("unsupported thumbnail %d %s", thumbnail.Code, thumbnail.Body)
	}
	response = request("PUT", "/api/artifacts/settings", `{"enabled":false,"rich_previews":true,"interactive_html":false,"external_sharing":false}`)
	if response.Code != 200 {
		t.Fatalf("settings %d %s", response.Code, response.Body)
	}
	if response = request("GET", target, ""); response.Code != 403 {
		t.Fatalf("disabled %d", response.Code)
	}
}

func TestArtifactReceiptLiveAndReplay(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root, err := db.EnsureSession("artifact-session", "research")
	if err != nil {
		t.Fatal(err)
	}
	receipt := &domain.ArtifactReceipt{ID: "artifact-fixture", Revision: "rev-fixture", Viewer: "/a/artifact-fixture", Content: "/api/artifacts/artifact-fixture/content"}
	payload, err := json.Marshal(domain.TimelineEvent{Artifact: receipt, Text: "Artifact published"})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AppendEvent(store.Event{ID: "event", SessionID: "artifact-session", ExecutionID: root, Kind: string(domain.EventArtifactPublished), Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
	server := &Server{db: db}
	replay, err := server.dbSessionEvents("artifact-session", "", 20)
	if err != nil || len(replay) != 1 || replay[0].Artifact == nil || *replay[0].Artifact != *receipt {
		t.Fatalf("receipt replay: %+v %v", replay, err)
	}
	for _, frame := range []sseEvent{replay[0], {Kind: string(domain.EventArtifactPublished), Artifact: receipt}} {
		w := httptest.NewRecorder()
		writeSSE(w, frame)
		if !strings.Contains(w.Body.String(), `"artifact":{"id":"artifact-fixture","revision_id":"rev-fixture"`) {
			t.Fatalf("missing artifact receipt: %s", w.Body.String())
		}
	}
}
