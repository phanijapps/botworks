//go:build webkit && linux

package main

// The window's engine, for real: the product binary started through the
// sidecar in a throwaway home, its UI in a WebKitGTK session, driven to
// Settings → Providers, where the Model metadata block must render the
// bundled snapshot's provenance — the counts of the pin, its origin, and
// no Refresh control when the fixture disables the URL. Skips where no
// display can be had, like TestWindowParity.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zbot/desktop/sidecar"
	"zbot/desktop/webkitprobe"
)

func TestWindowModelMetadata(t *testing.T) {
	t.Cleanup(ensureDisplay(t))
	bin := productBinary(t)
	home, vault := t.TempDir(), filepath.Join(t.TempDir(), "wards")
	addr := freePort(t)
	// One configured provider so Providers has a list to show (a throwaway
	// local endpoint — the block dials nothing), and no catalog URL, so the
	// refresh must be absent.
	cfg := fmt.Sprintf("server:\n  address: %s\nwards:\n  vault_root: %s\nproviders:\n  - name: ollama\n    type: openai-compatible\n    base_url: http://localhost:11434/v1\nmodel_catalog:\n  url: \"\"\n", addr, vault)
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	repo, _ := filepath.Abs("..")
	sc, err := sidecar.Start(sidecar.Spec{Bin: bin, Home: home, Address: addr, Dir: repo, Timeout: 180 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sc.Stop() })
	if _, err := sc.WaitReady(context.Background()); err != nil {
		t.Fatalf("the product never became ready: %v", err)
	}

	ctx := context.Background()
	sess, err := webkitprobe.New(ctx, 1440, 900)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	if err := sess.Load(ctx, "http://"+addr+"/"); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `!!document.querySelector('button[aria-label="Settings"]')`, 30*time.Second)
	if _, err := sess.Eval(ctx, `(function(){document.querySelector('button[aria-label="Settings"]').click(); return 'opened';})()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `(function(){var d=document.querySelector('dialog[aria-label="Settings"]'); if(!d) return false; return Array.from(d.querySelectorAll('button')).some(function(b){return b.textContent.trim()==='Providers';});})()`, 15*time.Second)
	if _, err := sess.Eval(ctx, `(function(){var d=document.querySelector('dialog[aria-label="Settings"]'); Array.from(d.querySelectorAll('button')).filter(function(b){return b.textContent.trim()==='Providers';})[0].click(); return 'providers';})()`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `!!document.querySelector('.catalog-status summary small')`, 30*time.Second)
	if _, err := sess.Eval(ctx, `document.querySelector('.catalog-status summary').click(); 'expanded'`); err != nil {
		t.Fatal(err)
	}
	text, err := sess.Eval(ctx, `(function(){var b=document.querySelector('.catalog-status'); return b ? b.innerText : '';})()`)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("model metadata block in WebKitGTK:\n%s", text)
	// Format the pinned counts with the same locale WebKit uses for the UI.
	counts, err := sess.Eval(ctx, `(9915).toLocaleString() + ' models from ' + (328).toLocaleString() + ' vendors'`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Model metadata", counts, "bundled with this version", "https://models.dev/api.json", "Refresh is off"} {
		if !strings.Contains(text, want) {
			t.Errorf("the block lacks %q", want)
		}
	}
	buttons, err := sess.Eval(ctx, `(function(){return Array.from(document.querySelectorAll('.catalog-status button')).map(function(b){return b.textContent.trim();}).join('|');})()`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buttons, "Refresh catalog") {
		t.Errorf("no refresh control may be shown when the daemon reports the refresh disabled; buttons: %q", buttons)
	}
	// The provider's catalog vendor reads as "by address" for an undeclared one.
	if _, err := sess.Eval(ctx, `document.querySelector('button[aria-label="View ollama"]').click(); 'viewed'`); err != nil {
		t.Fatal(err)
	}
	waitForJS(t, ctx, sess, `!!document.querySelector('dialog[aria-label="View ollama"] input[readonly]')`, 15*time.Second)
	field, err := sess.Eval(ctx, `(function(){var inputs=Array.from(document.querySelectorAll('dialog[aria-label="View ollama"] input[readonly]')); var i=inputs.find(function(x){return x.closest('label') && x.closest('label').textContent.indexOf('Catalog vendor')===0;}); return i ? i.value : '(no field)';})()`)
	if err != nil {
		t.Fatal(err)
	}
	if field != "by address" {
		t.Errorf("the catalog vendor field reads %q; want \"by address\"", field)
	}
	png, _ := sess.Snapshot(ctx)
	_ = os.WriteFile(filepath.Join(os.TempDir(), "wk-model-metadata.png"), png, 0o644)
}
