package apiconformance

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
)

func TestGenerativeSurfacePublicationOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	d := StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(context.Background()) })
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	const ward = "surface-fixture"
	attachments := filepath.Join(d.root, "vault", ward, ".attachments")
	if err := os.MkdirAll(attachments, 0o700); err != nil {
		t.Fatal(err)
	}
	images := []struct {
		file  string
		block string
		width int
	}{
		{file: "fixture.png", block: "block-3", width: 12},
		{file: "second.png", block: "block-4", width: 16},
	}
	for _, fixture := range images {
		var fixtureImage bytes.Buffer
		if err := png.Encode(&fixtureImage, image.NewRGBA(image.Rect(0, 0, fixture.width, 8))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(attachments, fixture.file), fixtureImage.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"m","object":"model","context_length":128000}]}`))
			return
		}
		var req struct {
			Messages []struct {
				Role    string
				Content string
			} `json:"messages"`
			Tools []struct{ Function struct{ Name string } } `json:"tools"`
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || json.Unmarshal(raw, &req) != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		if bytes.Contains(raw, []byte("surface-only marker")) {
			http.Error(w, "card leaked into provider history", 400)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Role == "tool" && strings.Contains(last.Content, "Result card staged") {
			if len(req.Tools) != 0 || !strings.Contains(last.Content, "complete standalone answer") {
				http.Error(w, "expected tool-free finalization", 400)
				return
			}
			writeCompletion(w, "Complete written reply", nil, "stop")
			return
		}
		if len(req.Tools) != 1 || req.Tools[0].Function.Name != "bash" {
			http.Error(w, "expected one Bash tool", 400)
			return
		}
		if !strings.Contains(req.Messages[0].Content, "fixture-card") {
			http.Error(w, "eligible layout absent", 400)
			return
		}
		if last.Role != "tool" {
			// An indirect script has no redacted publication intent. Refuse it
			// and let the model retry with an explicit publication command.
			command := `cd . && verb=publish; karta ui "$verb" --json '{"blocks":[{"component":"Summary","title":"Indirect","text":"Refuse this"}]}'`
			writeCompletion(w, "", []map[string]any{{"id": "call_indirect", "type": "function", "function": map[string]any{"name": "bash", "arguments": mustJSON(map[string]string{"command": command, "description": "Try indirect publication"})}}}, "tool_calls")
			return
		}
		if !strings.Contains(last.Content, "include a literal") {
			http.Error(w, "expected refusal of indirect script publication", 400)
			return
		}
		command := `cd . && karta ui publish --json '{"layout_id":"fixture-card","values":{"summary":"surface-only marker","chart":{"kind":"bar","unit":"runs","labels":["First"],"series":[{"name":"Total","values":[42]}]},"image":{"file":"fixture.png","alt":"Snapshot","pins":[{"x":0.5,"y":0.5,"label":"Check here"}]},"second_image":{"file":"second.png","alt":"Second reference"},"sticker":"thanks"},"review_execution_id":"unrelated-child"}'; karta ui publish --json '{"blocks":[{"component":"Summary","title":"Duplicate","text":"Discard duplicate"}]}' || true`
		writeCompletion(w, "", []map[string]any{{"id": "call_card", "type": "function", "function": map[string]any{"name": "bash", "arguments": mustJSON(map[string]string{"command": command, "description": "Stage a result card"})}}}, "tool_calls")
	}))
	defer srv.Close()
	if err = oneSchemaProvider(driver, srv.URL); err != nil {
		t.Fatal(err)
	}
	if err = waitForProvider(ctx, driver, "fake", srv.URL); err != nil {
		t.Fatal(err)
	}
	role, enabled := c.AgentTypeWard, true
	create := c.AgentCreate{Name: ward, Ward: ptrString(ward), Type: &role, GenerativeUi: &enabled}
	created, err := driver.Client.CreateAgentWithResponse(ctx, create)
	if err != nil || created.JSON201 == nil {
		t.Fatalf("create ward agent: %v %+v", err, created)
	}
	list, err := driver.Client.ListComponentLayoutsWithResponse(ctx)
	if err != nil || list.JSON200 == nil {
		t.Fatalf("catalog: %v %+v", err, list)
	}
	var agentID string
	for _, agent := range list.JSON200.Agents {
		if agent.Name == ward {
			agentID = agent.Id
		}
	}
	if agentID == "" {
		t.Fatal("missing catalog registration identity")
	}
	layout := c.ComponentLayout{Title: "Fixture Card", Description: "Use for a fixture summary.", AgentIds: &[]string{agentID},
		Blocks: []c.LayoutBlock{
			{Component: "Summary", Title: "Result", Input: "summary"},
			{Component: "Chart", Title: "Performance", Input: "chart"},
			{Component: "Image", Title: "Reference", Input: "image"},
			{Component: "Image", Title: "Second reference", Input: "second_image"},
			{Component: "Sticker", Title: "Draft sticker", Input: "sticker"},
		}}
	pub, err := driver.Client.MutateComponentLayoutWithResponse(ctx, c.ComponentMutation{Id: "fixture-card", Operation: "publish", Layout: &layout})
	if err != nil || pub.JSON200 == nil {
		t.Fatalf("publish: %v %+v", err, pub)
	}
	session, err := driver.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Agent: ptrString(ward)})
	if err != nil || session.JSON201 == nil {
		t.Fatalf("create session: %v %+v", err, session)
	}
	id := session.JSON201.Id
	sent, err := driver.Client.SendChatMessageWithResponse(ctx, c.ChatSend{SessionId: &id, Model: "fake/m", Text: "Produce the fixture card."})
	if err != nil || sent.JSON200 == nil {
		t.Fatalf("send: %v %+v", err, sent)
	}
	replay, err := driver.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &id})
	if err != nil || replay.JSON200 == nil {
		t.Fatalf("replay: %v %+v", err, replay)
	}
	var publishedID, goalID string
	for _, rows := range [][]c.ChatMessage{sent.JSON200.Messages, replay.JSON200.Messages} {
		count := 0
		for _, message := range rows {
			if message.Role == "user" {
				goalID = message.Id
			}
			raw, _ := json.Marshal(message)
			if message.Surface == nil {
				if strings.Contains(string(raw), "surface-only marker") {
					t.Fatal("raw draft persisted in another message")
				}
				continue
			}
			count++
			publishedID = message.Id
			if message.Content != "Complete written reply" || message.Surface.LayoutId == nil || *message.Surface.LayoutId != "fixture-card" ||
				message.Surface.ReviewExecutionId != nil || !strings.Contains(string(raw), "surface-only marker") ||
				message.Surface.Message.CreateSurface.CatalogId != "https://karta.local/ui/catalog/v2" || strings.Contains(string(raw), "fixture.png") {
				t.Fatalf("bad final card: %s", raw)
			}
		}
		if count != 1 {
			t.Fatalf("expected one replayable card, got %d", count)
		}
	}
	for _, fixture := range images {
		if err := os.Remove(filepath.Join(attachments, fixture.file)); err != nil {
			t.Fatal(err)
		}
		imageResponse, err := driver.Raw.GetSurfaceImage(ctx, publishedID, fixture.block)
		if err != nil {
			t.Fatal(err)
		}
		defer imageResponse.Body.Close()
		if imageResponse.StatusCode != http.StatusOK || imageResponse.Header.Get("Content-Type") != "image/png" {
			t.Fatalf("saved image %s response: %s", fixture.block, imageResponse.Status)
		}
		savedImage, err := png.Decode(imageResponse.Body)
		if err != nil || savedImage.Bounds().Dx() != fixture.width || savedImage.Bounds().Dy() != 8 {
			t.Fatalf("invalid saved image %s: %v", fixture.block, err)
		}
	}
	missing, err := driver.Raw.GetSurfaceImage(ctx, publishedID, "block-1")
	if err != nil {
		t.Fatal(err)
	}
	defer missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("a component without an image responded %s", missing.Status)
	}
	frames, errs, stop, err := driver.Stream(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	publications, recallContexts := 0, 0
	for frame := range frames {
		if frame.Event == "replay_done" {
			break
		}
		if frame.Event == "memory_recall_context" {
			var event c.TimelineEvent
			if err := json.Unmarshal([]byte(frame.Data), &event); err != nil ||
				event.MemoryRecallContext == nil || goalID == "" || event.MemoryRecallContext.GoalMessageId != goalID {
				t.Fatalf("bad recall context: %s (%v)", frame.Data, err)
			}
			recallContexts++
		}
		if frame.Event != "surface_published" {
			continue
		}
		var event c.TimelineEvent
		if err := json.Unmarshal([]byte(frame.Data), &event); err != nil || event.SurfaceMessageId == nil || *event.SurfaceMessageId != publishedID || strings.Contains(frame.Data, "surface-only marker") {
			t.Fatalf("bad replay publication: %s (%v)", frame.Data, err)
		}
		publications++
	}
	if recallContexts != 1 {
		t.Fatalf("expected one automatic recall notice, got %d", recallContexts)
	}
	if publications != 1 {
		t.Fatalf("expected one replay publication, got %d", publications)
	}
	select {
	case err := <-errs:
		if err != nil {
			t.Fatal(err)
		}
	default:
	}
}
