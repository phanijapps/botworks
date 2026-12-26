//go:build webkit && linux

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"zbot/desktop/webkitprobe"
)

func TestWindowResultCards(t *testing.T) {
	t.Cleanup(ensureDisplay(t))
	dist := filepath.Join("..", "agent-jk", "ui", "dist")
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		t.Fatal(err)
	}
	static := http.FileServer(http.Dir(dist))
	api := surfaceFixture()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if payload, ok := api[r.URL.Path]; ok {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(payload); err != nil {
				t.Error(err)
			}
		} else if r.URL.Path == "/api/chat/surface-images/msg-visual/block-2" || r.URL.Path == "/api/chat/surface-images/msg-visual/block-3" {
			http.ServeFile(w, r, filepath.Join(dist, "icon-192.png"))
		} else if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
		} else if r.URL.Path == "/research/cards" {
			http.ServeFile(w, r, filepath.Join(dist, "index.html"))
		} else {
			static.ServeHTTP(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	sess, err := webkitprobe.New(ctx, 960, 640)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	if err := sess.Load(ctx, srv.URL+"/research/cards"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if t.Failed() {
			body, err := sess.Eval(ctx, `document.body.innerText`)
			t.Logf("body: %s (%v)", body, err)
		}
	}()
	waitForJS(t, ctx, sess, `document.querySelectorAll('[aria-label="Generated result"]').length === 5`, 30*time.Second)
	waitForJS(t, ctx, sess, `(() => {
		const detail = document.querySelector('.result-card details');
		detail.open = true;
		const region = detail.querySelector('[tabindex="0"]');
		region.focus();
		const text = document.body.innerText;
		const box = region.getBoundingClientRect();
		const card = detail.closest('.result-card').getBoundingClientRect();
		return document.activeElement === region && box.width > 0 &&
			box.left >= card.left && box.right <= card.right &&
			document.documentElement.scrollWidth === document.documentElement.clientWidth &&
			['Report A', 'USD 4,200', '19:00 UTC', 'Follow up tomorrow.', 'Written fallback 5'].every(line => text.includes(line)) &&
			!text.includes('Untrusted widget');
	})()`, 20*time.Second)
	waitForJS(t, ctx, sess, `(() => {
		const chart = document.querySelector('[aria-label="Visual comparison"]');
		const picture = document.querySelector('img[alt="Reference image"]');
		if (!chart || !picture) return false;
		chart.querySelector('details').open = true;
		// The image is lazy-loaded, so bring the result into the transcript viewport.
		picture.scrollIntoView({ block: 'nearest' });
		return chart.querySelectorAll('rect').length === 2 && chart.querySelector('table').innerText.includes('42') &&
			picture.complete && picture.naturalWidth > 0 && !!document.querySelector('[aria-label="Celebrate"]') &&
			!!document.querySelector('[aria-label="Image gallery"]');
	})()`, 20*time.Second)
	if _, err := sess.Eval(ctx, `document.querySelector('button[aria-label="Next image"]').click()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `!!document.querySelector('img[alt="Second reference image"]')`, 10*time.Second)
	if _, err := sess.Eval(ctx, `(() => {
		const gallery = document.querySelector('[aria-label="Image gallery"]');
		window.themeCheck = {
			gallery, columns: getComputedStyle(document.querySelector('.workspace')).gridTemplateColumns,
			band: document.querySelector('.workspace-brand'),
		};
		document.querySelector('button[aria-label="Settings"]').click();
	})()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `!!document.querySelector('[role="radio"][aria-describedby="theme-warm-paper-desc"]')`, 10*time.Second)
	if _, err := sess.Eval(ctx, `document.querySelector('[role="radio"][aria-describedby="theme-warm-paper-desc"]').click()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `document.documentElement.dataset.theme === 'warm-paper'`, 10*time.Second)
	if _, err := sess.Eval(ctx, `document.querySelector('button[aria-label="Close Settings"]').click()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `(() => {
		const saved = window.themeCheck;
		return saved.band?.isConnected && saved.gallery.isConnected &&
			saved.columns === getComputedStyle(document.querySelector('.workspace')).gridTemplateColumns &&
			!!saved.gallery.querySelector('img[alt="Second reference image"]') &&
			document.documentElement.scrollWidth === document.documentElement.clientWidth;
	})()`, 10*time.Second)
}

func surfaceFixture() map[string]any {
	const stamp = "2026-12-15T00:00:00Z"
	session := map[string]any{"id": "cards", "agent": "research", "ward": "fixture", "title": "Cards",
		"type": "research", "status": "completed", "is_warden": false, "created_at": stamp, "updated_at": stamp}
	blocks := []map[string]any{
		{"component": "Sources", "title": "Evidence",
			"columns": []string{"Source", "Status", "Accountability", "Date", "Wider implications", "Verification"},
			"rows":    [][]string{{"Report A", "Recorded", "Independent analysis", "15 Dec UTC", "Further context", "Pending"}}},
		{"component": "Metrics", "title": "Portfolio", "columns": []string{"Amount", "As of"}, "rows": [][]string{{"USD 4,200", "15 Dec UTC"}}},
		{"component": "Timeline", "title": "Match recap", "columns": []string{"Time", "Event"}, "rows": [][]string{{"19:00 UTC", "Final"}}},
		{"component": "Summary", "title": "WhatsApp draft", "text": "Follow up tomorrow."},
		{"component": "ExternalWidget", "title": "Untrusted widget"},
	}
	messages := []map[string]any{{"id": "question", "seq": 1, "role": "user", "content": "Show results", "created_at": stamp}}
	for i, block := range blocks {
		id := "msg-" + strconv.Itoa(i+1)
		block["id"] = "block-1"
		create := map[string]any{"surfaceId": id, "catalogId": "https://karta.local/ui/catalog/v1",
			"components": []map[string]any{{"id": "root", "component": "Column", "children": []string{"block-1"}}, block}}
		card := map[string]any{"message": map[string]any{"version": "1.0", "createSurface": create}}
		content := "Written answer"
		if i == len(blocks)-1 {
			content = "Written fallback 5"
		}
		messages = append(messages, map[string]any{"id": id, "seq": i + 2, "role": "assistant",
			"agent": "research", "content": content, "surface": card, "created_at": stamp})
	}
	const visualID = "msg-visual"
	visual := map[string]any{"surfaceId": visualID, "catalogId": "https://karta.local/ui/catalog/v2",
		"components": []map[string]any{
			{"id": "root", "component": "Column", "children": []string{"block-1", "block-2", "block-3", "block-4"}},
			{"id": "block-1", "component": "Chart", "title": "Visual comparison", "chart": map[string]any{
				"kind": "bar", "unit": "runs", "labels": []string{"First", "Second"},
				"series": []map[string]any{{"name": "Runs", "values": []int{42, 65}}}}},
			{"id": "block-2", "component": "Image", "title": "Reference", "image": map[string]any{"alt": "Reference image"}},
			{"id": "block-3", "component": "Image", "title": "Second reference", "image": map[string]any{"alt": "Second reference image"}},
			{"id": "block-4", "component": "Sticker", "title": "Suggested reaction", "sticker": "celebrate"},
		}}
	messages = append(messages, map[string]any{"id": visualID, "seq": len(messages) + 1, "role": "assistant",
		"agent": "research", "content": "Written visual answer", "created_at": stamp,
		"surface": map[string]any{"message": map[string]any{"version": "1.0", "createSurface": visual}}})
	return map[string]any{
		"/api/models":               map[string]any{"models": []any{}},
		"/api/agents":               map[string]any{"agents": []any{map[string]string{"name": "research", "type": "ward", "ward": "fixture"}}},
		"/api/sessions":             map[string]any{"sessions": []any{session}, "truncated": false},
		"/api/sessions/cards/state": map[string]any{"session": session},
		"/api/chat/messages":        map[string]any{"messages": messages, "next_cursor": len(messages), "truncated": false},
	}
}
