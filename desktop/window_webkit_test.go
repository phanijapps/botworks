//go:build webkit && linux

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"zbot/desktop/sidecar"
	"zbot/desktop/webkitprobe"
)

// TestWindowParity drives the engine the Karta window actually runs
// (WebKitGTK, through the system webkit2gtk-4.1) against the REAL product and
// holds the removal dialog to its design: a compact card, centered, the ring
// on its default action. It is the check that would have caught 13's bug —
// the card rendered as a full-height sheet in the window and nothing ran
// this engine.
//
// Display: uses DISPLAY/WAYLAND_DISPLAY when set; else starts Xvfb when it is
// installed; else skips, saying so — unless KARTA_WEBKIT_REQUIRED=1, when an
// absent way to show a window is a FAILURE (the acceptance insists).
//
// KARTA_PARITY_PLANT=1 stretches the dialog on purpose (the exact regression)
// and asserts the check SEES a tall card — a parity test that cannot fail is
// a silent pass, so the test proves it can.
//
// Not under -race: ThreadSanitizer and WebKitGTK's signal-based GC abort
// each other in one process (measured in 13 and 15 — the binary died inside
// WebKit's own main loop in 2 of 3 race runs). The probe's Go side is a
// mutex and two channels; the thread that would race is C.
func TestWindowParity(t *testing.T) {
	t.Cleanup(ensureDisplay(t))
	bin := productBinary(t)
	home, vault := t.TempDir(), filepath.Join(t.TempDir(), "wards")
	addr := freePort(t)
	writeFixtureConfig(t, home, addr, vault)
	if err := os.MkdirAll(filepath.Join(vault, "release"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "agents", "legacy-review.yaml"), []byte("name: legacy-review\ndisplay_name: Legacy Reviewer\ndescription: Reviews a release\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo, _ := filepath.Abs("..")
	sc, err := sidecar.Start(sidecar.Spec{Bin: bin, Home: home, Address: addr, Dir: repo, Timeout: 180 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sc.Stop() })
	if got, err := sc.WaitReady(context.Background()); err != nil {
		t.Fatalf("the product never became ready: %v", err)
	} else if got != addr {
		t.Fatalf("ready on %s, configured %s", got, addr)
	}

	ctx := context.Background()
	sess, err := webkitprobe.New(ctx, 960, 640)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	if err := sess.Load(ctx, "http://"+addr+"/"); err != nil {
		t.Fatal(err)
	}
	const removeButton = `.header-actions .chat-action`
	waitForJS(t, ctx, sess, fmt.Sprintf(`!!document.querySelector(%q)`, removeButton), 30*time.Second)
	waitForJS(t, ctx, sess, `(() => {
		const chrome = document.querySelector('.workspace-brand');
		const chats = document.querySelector('.conversation-sidebar');
		const main = document.querySelector('.main-column');
		if (!chrome || !chats || !main) return false;
		const c = chrome.getBoundingClientRect();
		const left = chats.getBoundingClientRect();
		const center = main.getBoundingClientRect();
		const right = document.querySelector('.right-panel')?.getBoundingClientRect();
		return c.height === 45 && c.width === innerWidth &&
			left.top === c.bottom && left.right === center.left &&
			Math.abs(center.right - (right ? right.left : innerWidth)) < 1;
	})()`, 10*time.Second)

	plant := os.Getenv("KARTA_PARITY_PLANT") == "1"
	if plant {
		_, _ = sess.Eval(ctx, `(function(){var s=document.createElement('style'); s.textContent='.confirm-card[open]{align-content:stretch !important}'; document.head.appendChild(s); return 'planted';})()`)
	}
	clicked, err := sess.Eval(ctx, fmt.Sprintf(`(function(){var b=document.querySelector(%q); if(!b) return 'no button'; b.closest("details").open = true; b.click(); return b.getAttribute('aria-label');})()`, removeButton))
	if err != nil || clicked == "no button" {
		t.Fatalf("clicking the removal button: %v %q", err, clicked)
	}
	waitForJS(t, ctx, sess, `!!document.querySelector('dialog.confirm-card[open]')`, 10*time.Second)
	time.Sleep(400 * time.Millisecond) // let focus and layout settle

	raw, err := sess.Eval(ctx, `(function(){var d=document.querySelector('dialog.confirm-card'); var r=d.getBoundingClientRect(); var c=d.querySelector('button.cancel'); var cs=c?getComputedStyle(c):null; return JSON.stringify({ua:navigator.userAgent, rect:{x:r.x,y:r.y,w:r.width,h:r.height}, vw:innerWidth, vh:innerHeight, cancel:cs&&{outlineStyle:cs.outlineStyle,outlineWidth:cs.outlineWidth,outlineOffset:cs.outlineOffset,focused:document.activeElement===c}});})()`)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		UA     string                       `json:"ua"`
		Rect   struct{ X, Y, W, H float64 } `json:"rect"`
		VW     float64                      `json:"vw"`
		VH     float64                      `json:"vh"`
		Cancel *struct {
			OutlineStyle, OutlineWidth, OutlineOffset string
			Focused                                   bool
		} `json:"cancel"`
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("probe result %q: %v", raw, err)
	}
	cx, cy := m.Rect.X+m.Rect.W/2, m.Rect.Y+m.Rect.H/2
	t.Logf("%s: dialog %.0f×%.0f at center (%.1f, %.1f) in %.0f×%.0f; cancel %s %s %s focused=%v", m.UA, m.Rect.W, m.Rect.H, cx, cy, m.VW, m.VH, m.Cancel.OutlineStyle, m.Cancel.OutlineWidth, m.Cancel.OutlineOffset, m.Cancel.Focused)

	// The snapshot outlives the test (t.TempDir() is gone before anyone looks):
	// desktop/bin/ is gitignored and already the build's output home.
	if png, err := sess.Snapshot(ctx); err == nil {
		_ = os.MkdirAll(filepath.Join("bin", "parity"), 0o755)
		if shot := filepath.Join("bin", "parity", "removal-dialog-webkitgtk.png"); os.WriteFile(shot, png, 0o644) == nil {
			if abs, err := filepath.Abs(shot); err == nil {
				shot = abs
			}
			t.Logf("snapshot: %s", shot)
		}
	}

	if plant {
		if m.Rect.H < 600 {
			t.Fatalf("PLANTED regression not seen: the dialog is only %.0f px tall with align-content: stretch forced — the parity check cannot detect the bug it exists for", m.Rect.H)
		}
		t.Logf("the planted regression is seen: %.0f px tall (the check can fail)", m.Rect.H)
		return
	}
	if m.Rect.H >= 400 {
		t.Errorf("the removal card is %.0f px tall — a full-height sheet, not a card (the WebKitGTK grid-dialog regression)", m.Rect.H)
	}
	if d := cx - m.VW/2; d > 2 || d < -2 {
		t.Errorf("the card is not centered horizontally: center %.1f, viewport middle %.1f", cx, m.VW/2)
	}
	if d := cy - m.VH/2; d > 2 || d < -2 {
		t.Errorf("the card is not centered vertically: center %.1f, viewport middle %.1f", cy, m.VH/2)
	}
	if m.Cancel == nil {
		t.Fatal("the card has no default action")
	}
	if !m.Cancel.Focused {
		t.Errorf("focus does not land on the default action (the least destructive one)")
	}
	if m.Cancel.OutlineStyle != "solid" || m.Cancel.OutlineWidth != "2px" || m.Cancel.OutlineOffset != "3px" {
		t.Errorf("the default action's ring is %s %s %s, want the app's: solid 2px 3px", m.Cancel.OutlineStyle, m.Cancel.OutlineWidth, m.Cancel.OutlineOffset)
	}
	t.Run("agent creation controls are visible", func(t *testing.T) {
		if err := sess.Load(ctx, "http://"+addr+"/agents"); err != nil {
			t.Fatal(err)
		}
		const opener = `.workspace-page-head button.primary`
		waitForJS(t, ctx, sess, fmt.Sprintf(`!!document.querySelector(%q)`, opener), 10*time.Second)
		if _, err := sess.Eval(ctx, fmt.Sprintf(`document.querySelector(%q).click()`, opener)); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `!!document.getElementById('agent-display-name')`, 5*time.Second)
		if _, err := sess.Eval(ctx, `document.getElementById('agent-display-name').focus()`); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if t.Failed() {
				state, err := sess.Eval(ctx, `JSON.stringify(Array.from(document.querySelectorAll('.authoring-body > h3, #agent-display-name, .authoring-wizard button[type="submit"]'), e => {
					const r = e.getBoundingClientRect();
					const hit = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
					return { element: e.textContent || e.id, focused: e === document.activeElement, box: r.toJSON(), hit: hit?.outerHTML.slice(0, 100) };
				}))`)
				t.Logf("authoring controls: %s (%v)", state, err)
			}
		}()
		// The focused name input and footer action must both be hit-testable.
		waitForJS(t, ctx, sess, `(() => {
			const dialog = document.querySelector('form[aria-label="Create agent"]');
			const name = dialog?.querySelector('#agent-display-name');
			const submit = dialog?.querySelector('button[type="submit"]');
			return name && document.activeElement === name && [name, submit].every((element) => {
				const box = element.getBoundingClientRect();
				const hit = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
				return element.contains(hit);
			});
		})()`, 5*time.Second)
		if _, err := sess.Eval(ctx, `(() => {
			document.documentElement.dataset.fontSize = 'extra-large';
			return true;
		})()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `(() => {
			const dialog = document.querySelector('form[aria-label="Create agent"]');
			const submit = dialog.querySelector('button[type="submit"]');
			const box = submit.getBoundingClientRect();
			return dialog.scrollWidth <= dialog.clientWidth &&
				submit.contains(document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2));
		})()`, 5*time.Second)
		if _, err := sess.Eval(ctx, `(() => {
			const dialog = document.querySelector('form[aria-label="Create agent"]');
			const name = dialog.querySelector('#agent-display-name');
			const goal = dialog.querySelector('textarea[placeholder="Describe what you want this agent to help with."]');
			name.value = 'Window Keeper';
			name.dispatchEvent(new Event('input', { bubbles: true }));
			goal.value = 'Keep the window controls usable.';
			goal.dispatchEvent(new Event('input', { bubbles: true }));
			return true;
		})()`); err != nil {
			t.Fatal(err)
		}
		if _, err := sess.Eval(ctx, `document.querySelector('form[aria-label="Create agent"] button[type="submit"]').click()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `!!document.querySelector('form[aria-label="Create agent"] input[placeholder="project-notes"]')`, 5*time.Second)
		if _, err := sess.Eval(ctx, `(() => {
			const dialog = document.querySelector('form[aria-label="Create agent"]');
			const ward = dialog.querySelector('input[placeholder="project-notes"]');
			ward.value = 'window-work';
			ward.dispatchEvent(new Event('input', { bubbles: true }));
			dialog.querySelector('button[type="submit"]').click();
		})()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `document.querySelector('.authoring-body > h3')?.textContent === 'Review your agent' && !document.querySelector('form[aria-label="Create agent"] button[type="submit"]').disabled`, 10*time.Second)
		if _, err := sess.Eval(ctx, `document.querySelector('form[aria-label="Create agent"] button[type="submit"]').click()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `document.querySelector('#agent-details-title')?.textContent === 'Window Keeper'`, 10*time.Second)
		if _, err := sess.Eval(ctx, `Array.from(document.querySelectorAll('.workspace-header button')).find(button => button.textContent.trim() === 'Configure').click()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `document.querySelector('#configure-settings-tab')?.getAttribute('aria-selected') === 'true'`, 5*time.Second)
		if _, err := sess.Eval(ctx, `(() => {
			document.getElementById('configure-instructions-tab').click();
			Array.from(document.querySelectorAll('.configure-index button')).find(button => button.textContent === 'Procedure').click();
		})()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `!!document.getElementById('authoring-procedure')`, 5*time.Second)
		if _, err := sess.Eval(ctx, `(() => {
			const editor = document.getElementById('authoring-procedure');
			editor.value = 'Check that controls remain reachable.';
			editor.dispatchEvent(new Event('input', {bubbles: true}));
		})()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `(() => {
			const form = document.querySelector('form[aria-label="Configure window-keeper"]');
			const preview = form.querySelector('[aria-label="Read-only compiled prompt"]');
			const button = form.querySelector('button[type="submit"]');
			const rect = button.getBoundingClientRect();
			return preview.textContent.includes('Check that controls remain reachable.') &&
				button.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2));
		})()`, 5*time.Second)
		if _, err := sess.Eval(ctx, `document.querySelector('form[aria-label="Configure window-keeper"] button[type="submit"]').click()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `document.querySelector('#agent-details-title')?.textContent === 'Window Keeper'`, 10*time.Second)
		if err := sess.Load(ctx, "http://"+addr+"/"); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `!!document.querySelector('.new-chat-button') && !!document.querySelector('[aria-label="Chats with Window Keeper"]')`, 10*time.Second)
		waitForJS(t, ctx, sess, `(() => {
			const buttons = document.querySelectorAll('.chat-shortcuts > button, .chat-shortcuts .new-chat-button');
			if (buttons.length !== 2) return false;
			const [a, b] = Array.from(buttons, button => button.getBoundingClientRect());
			const transcript = document.querySelector('.transcript');
			return a.width === b.width && a.height === b.height && !!transcript &&
				transcript.scrollWidth <= transcript.clientWidth;
		})()`, 5*time.Second)
		if _, err := sess.Eval(ctx, `document.querySelector('.new-chat-button').click()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `(() => {
			const options = document.querySelector('[aria-label="Choose an agent"]');
			return !!options?.textContent.includes('Window Keeper') && !options.textContent.includes('Legacy Reviewer');
		})()`, 5*time.Second)
		if _, err := sess.Eval(ctx, `Array.from(document.querySelectorAll('[aria-label="Choose an agent"] button')).find((button) => button.textContent.includes('Window Keeper')).click()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `location.pathname.startsWith('/research/') && !!document.querySelector('ul[aria-label="Chats with Window Keeper"] button[aria-current="true"]')`, 10*time.Second)
		firstChat, err := sess.Eval(ctx, `location.pathname`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sess.Eval(ctx, `(() => {
			const row = document.querySelector('button[aria-label="Chats with Window Keeper"]');
			row.click();
			row.focus();
		})()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, `(() => {
			const button = document.querySelector('button[aria-label="New chat with Window Keeper"]');
			const row = button.previousElementSibling;
			const box = button.getBoundingClientRect();
			const group = button.parentElement;
			return row.getAttribute('aria-expanded') === 'false' &&
				!row.querySelector('svg') &&
				row.getBoundingClientRect().right <= box.left &&
				box.right < group.getBoundingClientRect().right &&
				getComputedStyle(group).backgroundColor !== 'rgba(0, 0, 0, 0)' &&
				getComputedStyle(button).opacity === '1' &&
				button.contains(document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2));
		})()`, 5*time.Second)
		if _, err := sess.Eval(ctx, `document.querySelector('button[aria-label="New chat with Window Keeper"]').click()`); err != nil {
			t.Fatal(err)
		}
		waitForJS(t, ctx, sess, fmt.Sprintf(`location.pathname !== %q && location.pathname.startsWith('/research/') &&
			document.querySelectorAll('ul[aria-label="Chats with Window Keeper"] button').length === 2 &&
			!!document.querySelector('ul[aria-label="Chats with Window Keeper"] button[aria-current="true"]')`, firstChat), 10*time.Second)
	})
}

// ensureDisplay makes sure GTK has a screen: an existing one, or Xvfb started
// here. Returns a cleanup func. Skips (saying so) when neither is possible,
// unless KARTA_WEBKIT_REQUIRED=1 makes that a failure.
//
// Xvfb picks its own display and reports it on a pipe (-displayfd): no
// probing /tmp/.X*-lock (a SIGKILLed server leaves its lock behind, and the
// probe races another test process), and the number arrives only once the
// server accepts connections. The cleanup stops it with SIGTERM and waits.
func ensureDisplay(t *testing.T) func() {
	t.Helper()
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		t.Logf("using the existing display %q (a window will be shown)", os.Getenv("DISPLAY"))
		return func() {}
	}
	xvfb, err := exec.LookPath("Xvfb")
	if err != nil {
		if os.Getenv("KARTA_WEBKIT_REQUIRED") == "1" {
			t.Fatal("KARTA_WEBKIT_REQUIRED=1 but there is no display and no Xvfb — the window's engine cannot be driven here")
		}
		t.Skip("no display and no Xvfb: the window's engine cannot be driven here (install Xvfb, or set DISPLAY)")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(xvfb, "-displayfd", "3", "-screen", "0", "1440x900x24", "-nolisten", "tcp")
	cmd.ExtraFiles = []*os.File{w} // fd 3 in the child
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting Xvfb: %v", err)
	}
	_ = w.Close()
	numCh := make(chan string, 1)
	go func() {
		b := make([]byte, 16)
		n, _ := r.Read(b)
		numCh <- strings.TrimSpace(string(b[:n]))
		_ = r.Close()
	}()
	var num string
	select {
	case num = <-numCh:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("Xvfb started but never reported its display on -displayfd")
	}
	if num == "" {
		_ = cmd.Process.Kill()
		t.Fatal("Xvfb reported an empty display number")
	}
	t.Setenv("DISPLAY", ":"+num)
	t.Setenv("GDK_BACKEND", "x11")
	t.Logf("Xvfb on :%s (pid %d)", num, cmd.Process.Pid)
	// The display number arrives before the server necessarily accepts
	// connections, and GTK initialising against a half-ready X aborts inside
	// WebKit — a crash no retry can catch (measured in 16's full verify, under
	// load: the first session died in wk_new). Wait for the socket.
	deadline := time.Now().Add(10 * time.Second)
	for {
		c, derr := net.Dial("unix", filepath.Join("/tmp/.X11-unix", "X"+num))
		if derr == nil {
			_ = c.Close()
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("Xvfb chose display :%s but never accepted a connection", num)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return func() {
		// GTK first, then the screen: a live connection to a dying X server is a
		// fatal I/O error that kills the test binary before it can report.
		if err := webkitprobe.Quit(context.Background()); err != nil {
			t.Logf("%v", err)
		}
		_ = cmd.Process.Signal(syscall.SIGTERM) // a clean exit removes its lock
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}
}

func productBinary(t *testing.T) string {
	t.Helper()
	bin, err := filepath.Abs(filepath.Join("..", "agent-jk", "bin", "agent-jk"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("the product binary %s is missing — build it with `task build:agent-jk`: %v", bin, err)
	}
	return bin
}

func writeFixtureConfig(t *testing.T, home, addr, vault string) {
	t.Helper()
	cfg := fmt.Sprintf("server:\n  address: %s\nwards:\n  vault_root: %s\n", addr, vault)
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

// waitFor polls a JS truthiness expression until it is true.
func waitForJS(t *testing.T, ctx context.Context, s *webkitprobe.Session, js string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		v, err := s.Eval(ctx, js)
		if err == nil && strings.TrimSpace(v) == "true" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("never became true within %s: %s (last: %q %v)", timeout, js, v, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
