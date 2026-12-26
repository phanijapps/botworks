//go:build webkit && linux

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"zbot/desktop/webkitprobe"
)

func TestWindowChatAttachments(t *testing.T) {
	t.Cleanup(ensureDisplay(t))
	dist := filepath.Join("..", "agent-jk", "ui", "dist")
	static := http.FileServer(http.Dir(dist))
	var saved atomic.Bool
	releaseReply := make(chan struct{})
	finishReply := sync.OnceFunc(func() { close(releaseReply) })
	file := map[string]any{"id": "att-0123456789abcdef0123456789abcdef", "name": "native notes.txt", "size": 12}
	row := map[string]any{"id": "msg-user", "seq": 1, "role": "user", "content": "", "created_at": "2026-12-15T00:00:00Z", "attachments": []any{file}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var response any
		switch r.URL.Path {
		case "/api/models":
			response = map[string]any{"models": []any{map[string]string{"provider": "local", "id": "fixture"}}}
		case "/api/chat/default-model":
			response = map[string]string{"model": "local/fixture"}
		case "/api/chat/attachment-limits":
			response = map[string]int{"max_file_bytes": 1 << 20, "max_message_bytes": 2 << 20, "max_files": 8}
		case "/api/sessions/default/attachments":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != "WebKit bytes" || r.URL.Query().Get("name") != file["name"] {
				http.Error(w, "incorrect upload", http.StatusBadRequest)
				return
			}
			response = file
		case "/api/chat/send":
			var body struct {
				Text          string   `json:"text"`
				AttachmentIDs []string `json:"attachment_ids"`
				SubmissionID  string   `json:"submission_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Text != "" || body.SubmissionID == "" || len(body.AttachmentIDs) != 1 || body.AttachmentIDs[0] != file["id"] {
				http.Error(w, "incorrect message references", http.StatusBadRequest)
				return
			}
			select {
			case <-releaseReply:
			case <-r.Context().Done():
				return
			}
			raw, _ := json.Marshal(map[string]any{"messages": []any{row}, "end_cursor": 1})
			saved.Store(true)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: chat_exchange\ndata: " + string(raw) + "\n\n"))
			return
		case "/api/chat/messages":
			rows := []any{}
			if saved.Load() {
				rows = append(rows, row)
			}
			response = map[string]any{"messages": rows, "next_cursor": len(rows), "truncated": false}
		case "/api/ui/preferences", "/api/sessions", "/api/agents":
			response = map[string]any{}
		default:
			static.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	defer finishReply()
	ctx := context.Background()
	window, err := webkitprobe.New(ctx, 960, 640)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(window.Close)
	if err := window.Load(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, window, `!!document.querySelector('input[type="file"][multiple]')`, 10*time.Second)
	if _, err := window.Eval(ctx, `(() => {
		const files = new DataTransfer();
		files.items.add(new File(['WebKit bytes'], 'native notes.txt', {type: 'text/plain'}));
		document.querySelector('.transcript').dispatchEvent(new DragEvent('drop', {bubbles: true, cancelable: true, dataTransfer: files}));
	})()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, window, `document.querySelector('[aria-label="Draft attachments"]')?.textContent.includes('native notes.txt') && !document.querySelector('button[aria-label="Send message"]').disabled`, 10*time.Second)
	waitForJS(t, ctx, window, `!document.querySelector('.composer-run-border')`, 2*time.Second)
	if _, err := window.Eval(ctx, `document.querySelector('button[aria-label="Send message"]').click()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, window, `(() => {
		const ray = document.querySelector('.composer-run-ray');
		if (!ray || getComputedStyle(ray).animationDuration !== '4.6s') return false;
		const stroke = ray.querySelector('rect');
		const style = getComputedStyle(stroke);
		return stroke.getBBox().width > 100 && style.stroke !== 'none' &&
			parseFloat(style.strokeDashoffset) < -8 &&
			getComputedStyle(ray.parentElement).pointerEvents === 'none';
	})()`, 3*time.Second)
	waitForJS(t, ctx, window, `(() => {
		const ray = document.querySelector('.composer-run-ray');
		return ray?.getAnimations()[0]?.effect?.getComputedTiming().currentIteration >= 1;
	})()`, 6*time.Second)
	if _, err := window.Eval(ctx, `document.querySelector('button[aria-label="Working display options"]').click()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, window, `document.querySelector('[aria-label="Animation controls"] button')?.textContent.includes('Pause composer animation')`, 2*time.Second)
	if _, err := window.Eval(ctx, `document.querySelector('[aria-label="Animation controls"] button').click()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, window, `getComputedStyle(document.querySelector('.composer-run-ray')).animationPlayState === 'paused'`, 2*time.Second)
	finishReply()
	waitForJS(t, ctx, window, `(() => {
		const link = document.querySelector('article[aria-label="Your message"] [aria-label="Message attachments"] a');
		return link?.textContent.trim() === 'native notes.txt' && link.download === 'native notes.txt' &&
			!document.querySelector('[aria-label="Draft attachments"]') &&
			!document.querySelector('.composer-run-border') &&
			document.documentElement.scrollWidth === document.documentElement.clientWidth;
	})()`, 15*time.Second)
}
