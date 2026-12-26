//go:build webkit && linux

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"zbot/desktop/webkitprobe"
)

func TestWindowArtifactMarkdown(t *testing.T) {
	t.Cleanup(ensureDisplay(t))
	dist := filepath.Join("..", "agent-jk", "ui", "dist")
	static := http.FileServer(http.Dir(dist))
	const markdown = "# Artifact report\n\n| Metric | Value |\n| --- | --- |\n| Revenue | 42 |\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var response any
		switch r.URL.Path {
		case "/a/fixture":
			http.ServeFile(w, r, filepath.Join(dist, "index.html"))
			return
		case "/api/artifacts/settings":
			response = map[string]any{"enabled": true, "rich_previews": true}
		case "/api/artifacts":
			response = []any{map[string]any{"id": "fixture", "title": "Report", "published": true,
				"current_revision": "v1", "revisions": []any{map[string]any{
					"id": "v1", "filename": "report.md", "mime": "text/markdown; charset=utf-8", "size": len(markdown),
				}}}}
		case "/api/artifacts/fixture/revisions/v1/content":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte(markdown))
			return
		case "/api/ui/preferences":
			response = map[string]any{"epoch": 1, "appearance": map[string]any{}, "layout": map[string]any{}}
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
	ctx := context.Background()
	window, err := webkitprobe.New(ctx, 390, 844)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(window.Close)
	if err := window.Load(ctx, srv.URL+"/a/fixture"); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, window, `document.querySelector('[aria-label="Rendered Markdown"] h1')?.textContent === 'Artifact report' &&
		document.querySelector('[aria-label="Rendered Markdown"] td:last-child')?.textContent === '42' &&
		document.documentElement.scrollWidth === document.documentElement.clientWidth`, 10*time.Second)
	if _, err := window.Eval(ctx, `Array.from(document.querySelectorAll('[aria-label="Markdown view"] button')).find(b=>b.textContent==='Source').click()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, window, `document.querySelector('[aria-label="Markdown source"] pre')?.textContent.startsWith('# Artifact report')`, 3*time.Second)
}
