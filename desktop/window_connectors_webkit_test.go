//go:build webkit && linux

package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"zbot/desktop/webkitprobe"
)

// TestWindowConnectorSources verifies the native engine's popover and input focus.
func TestWindowConnectorSources(t *testing.T) {
	t.Cleanup(ensureDisplay(t))
	ctx := context.Background()
	// This UI-only parity test serves the production bundle with a local
	// connector session fixture, independently of the product's file watchers.
	dist := filepath.Join("..", "agent-jk", "ui", "dist")
	index := filepath.Join(dist, "index.html")
	if _, err := os.Stat(index); err != nil {
		t.Fatalf("build the frontend bundle first: %v", err)
	}
	server := httptest.NewServer(connectorSourcesFixture(dist, index))
	t.Cleanup(server.Close)

	sess, err := webkitprobe.New(ctx, 420, 640)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	if err := sess.Load(ctx, server.URL+"/connectors#karta-connector=connector-source-menu-test-ticket"); err != nil {
		t.Fatal(err)
	}
	const trigger = `button[aria-controls="connector-source-menu"]`
	waitForJS(t, ctx, sess, `!!document.querySelector('`+trigger+`')`, 30*time.Second)
	if _, err := sess.Eval(ctx, `document.querySelector('`+trigger+`').click(); 'opened'`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `(() => {
		const menu = document.getElementById('connector-source-menu');
		if (!menu?.matches(':popover-open')) return false;
		const r = menu.getBoundingClientRect();
		return r.left >= 0 && r.right <= innerWidth && r.top >= 0 && r.bottom <= innerHeight &&
			r.height <= 176 && document.activeElement === menu.querySelector('button');
	})()`, 10*time.Second)
	if png, err := sess.Snapshot(ctx); err == nil {
		shot := filepath.Join("bin", "parity", "connector-sources-webkitgtk.png")
		if err := os.MkdirAll(filepath.Dir(shot), 0o755); err == nil {
			if err := os.WriteFile(shot, png, 0o644); err == nil {
				t.Logf("snapshot: %s", shot)
			}
		}
	}

	if _, err := sess.Eval(ctx, `document.querySelector('#connector-source-menu button').click(); 'selected'`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `document.activeElement?.type === 'url'`, 10*time.Second)
	if _, err := sess.Eval(ctx, `Array.from(document.querySelectorAll('button')).find(b => b.textContent.trim() === 'Cancel').click(); 'cancelled'`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `document.activeElement === document.querySelector('`+trigger+`')`, 10*time.Second)
	if _, err := sess.Eval(ctx, `document.querySelector('`+trigger+`').click(); 'opened'`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `document.querySelector('#connector-source-menu')?.matches(':popover-open')`, 10*time.Second)
	if _, err := sess.Eval(ctx, `document.querySelectorAll('#connector-source-menu button')[1].click(); 'selected'`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `document.activeElement?.type === 'file'`, 10*time.Second)
}

func connectorSourcesFixture(dist, index string) http.Handler {
	assets := http.FileServer(http.Dir(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/connectors" {
			http.ServeFile(w, r, index)
			return
		}
		var body string
		switch r.URL.Path {
		case "/api/admin/connectors/desktop-session":
			body = `{"session":"webkit-connector-fixture"}`
		case "/api/admin/connectors":
			if r.Header.Get("X-Karta-Connector-Session") != "webkit-connector-fixture" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			body = `{"apps":[]}`
		case "/api/ui/preferences", "/api/ui/preferences/appearance", "/api/ui/preferences/layout":
			body = `{}`
		case "/api/chat/messages":
			body = `{"messages":[],"next_cursor":0,"truncated":false}`
		default:
			assets.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, body); err != nil {
			return
		}
	})
}
