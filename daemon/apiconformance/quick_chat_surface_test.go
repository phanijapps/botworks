package apiconformance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

func TestQuickChatGalleryOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	daemon := StartDaemon(ctx, t)
	t.Cleanup(func() { daemon.Stop(context.Background()) })
	driver, err := NewDriver(daemon)
	if err != nil {
		t.Fatal(err)
	}
	const sessionID = "default"
	attachments := filepath.Join(daemon.home, "runs", sessionID, ".attachments")
	if err := os.MkdirAll(attachments, 0o700); err != nil {
		t.Fatal(err)
	}
	fixtures := []struct {
		file, block string
		width       int
	}{{"gallery-a.png", "block-1", 12}, {"gallery-b.png", "block-2", 16}}
	for _, fixture := range fixtures {
		var content bytes.Buffer
		if err := png.Encode(&content, image.NewRGBA(image.Rect(0, 0, fixture.width, 8))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(attachments, fixture.file), content.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var modelRequests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"m","object":"model","context_length":128000}]}`))
			return
		}
		var req struct {
			Messages []struct{ Role, Content string }
			Tools    []struct{ Function struct{ Name string } }
			Stream   bool
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || json.Unmarshal(raw, &req) != nil || len(req.Messages) == 0 {
			http.Error(w, "invalid model request", http.StatusBadRequest)
			return
		}
		if bytes.Contains(raw, []byte("private-gallery-marker")) {
			http.Error(w, "raw card leaked into model history", http.StatusBadRequest)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		switch modelRequests.Add(1) {
		case 1:
			if !req.Stream || len(req.Tools) != 1 || req.Tools[0].Function.Name != "bash" ||
				!strings.Contains(req.Messages[0].Content, "chat workspace") {
				http.Error(w, "Quick Chat did not offer the Bash card capability", http.StatusBadRequest)
				return
			}
			command := `karta 'ui' "publish" --json '{"blocks":[{"component":"Image","title":"First","image":{"file":"gallery-a.png","alt":"private-gallery-marker"}},{"component":"Image","title":"Second","image":{"file":"gallery-b.png","alt":"Second reference"}}]}'`
			writeGalleryChunk(w, "", []map[string]any{{"index": 0, "id": "call-gallery", "type": "function", "function": map[string]any{
				"name": "bash", "arguments": mustJSON(map[string]string{"command": command, "description": "Stage a gallery"}),
			}}}, "tool_calls")
		case 2:
			if !req.Stream || len(req.Tools) != 0 || last.Role != "tool" || !strings.Contains(last.Content, "Result card staged") {
				http.Error(w, "expected a tool-free reply after staging", http.StatusBadRequest)
				return
			}
			writeGalleryChunk(w, "Both images are in the gallery.", nil, "stop")
		case 3:
			writeCompletion(w, "A plain follow-up.", nil, "stop")
		default:
			http.Error(w, "unexpected additional model request", http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	if err := oneSchemaProvider(driver, srv.URL); err != nil {
		t.Fatal(err)
	}
	if err := waitForProvider(ctx, driver, "fake", srv.URL); err != nil {
		t.Fatal(err)
	}
	answer := streamGalleryAnswer(ctx, t, driver)
	if answer.Content != "Both images are in the gallery." || answer.Surface == nil ||
		len(answer.Surface.Message.CreateSurface.Components) != 3 || modelRequests.Load() != 2 {
		t.Fatalf("missing gallery or extra model rounds: %+v (%d requests)", answer, modelRequests.Load())
	}
	for _, fixture := range fixtures {
		if err := os.Remove(filepath.Join(attachments, fixture.file)); err != nil {
			t.Fatal(err)
		}
		resp, err := driver.Raw.GetSurfaceImage(ctx, answer.Id, fixture.block)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		picture, err := png.Decode(resp.Body)
		if resp.StatusCode != http.StatusOK || err != nil || picture.Bounds().Dx() != fixture.width {
			t.Fatalf("saved image %s: %s %v", fixture.block, resp.Status, err)
		}
	}
	followup, err := driver.Client.SendChatMessageWithResponse(ctx, c.ChatSend{Model: "fake/m", Text: "Thanks."})
	if err != nil || followup.JSON200 == nil || len(followup.JSON200.Messages) == 0 {
		t.Fatalf("Quick Chat follow-up: %v %+v", err, followup)
	}
	if tail := followup.JSON200.Messages[len(followup.JSON200.Messages)-1]; tail.Surface != nil {
		t.Fatal("the next exchange inherited the previous card")
	}
	replay, err := driver.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: ptrString(sessionID)})
	if err != nil || replay.JSON200 == nil {
		t.Fatalf("Quick Chat replay: %v %+v", err, replay)
	}
	var saved int
	for _, row := range replay.JSON200.Messages {
		if row.Id == answer.Id && row.Surface != nil {
			saved++
		}
	}
	if saved != 1 {
		t.Fatalf("expected one saved gallery, got %d", saved)
	}
}

func writeGalleryChunk(w http.ResponseWriter, content string, calls []map[string]any, finish string) {
	delta := map[string]any{"role": "assistant", "content": content}
	if len(calls) > 0 {
		delta["tool_calls"] = calls
	}
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", mustJSON(map[string]any{
		"id": "chatcmpl-fake", "object": "chat.completion.chunk", "created": 1, "model": "m",
		"choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": finish}},
		"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
	}))
}

func streamGalleryAnswer(ctx context.Context, t *testing.T, driver *Driver) c.ChatMessage {
	t.Helper()
	// A child context lets early assertion failures stop the frame reader.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	res, err := driver.Raw.StreamChatMessage(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "Compare the two images."})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("Quick Chat stream status: %s", res.Status)
	}
	frames, errs := make(chan sse.Frame, 32), make(chan error, 1)
	go func() {
		errs <- sse.Stream(ctx, res.Body, frames)
		close(frames)
	}()
	var terminal c.ChatExchange
	for frame := range frames {
		if frame.Event == "chat_exchange" {
			if err := json.Unmarshal([]byte(frame.Data), &terminal); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := <-errs; err != nil || terminal.Error != nil || len(terminal.Messages) == 0 {
		t.Fatalf("Quick Chat stream ended without an answer: %v %+v", err, terminal)
	}
	return terminal.Messages[len(terminal.Messages)-1]
}
