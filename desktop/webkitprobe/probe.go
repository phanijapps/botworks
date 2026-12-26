//go:build webkit

// Package webkitprobe drives the system WebKitGTK engine — the one the Karta
// window runs — from Go: open a page, evaluate JavaScript, take a snapshot.
// It exists for one reason: the UI's Playwright suite runs Chromium, and the
// engine the operator uses every day was in no test (13). Built only with the
// `webkit` tag, so nothing else in the tree needs the webkit headers.
//
// Threading: GTK owns one thread. New() starts it (once per process) and runs
// the main loop there; every call is marshalled onto it with
// g_main_context_invoke, and results come back on channels from C callbacks
// that GTK makes on that thread.
package webkitprobe

/*
#cgo pkg-config: webkit2gtk-4.1
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <jsc/jsc.h>
#include <cairo.h>
#include <stdlib.h>
#include <string.h>

extern void goEvalDone(unsigned long long id, char *value, char *err);
extern void goSnapDone(unsigned long long id, void *png, int len, char *err);
extern void goLoaded(unsigned long long id);
extern void goInvoke(unsigned long long id);
extern void goCreated(unsigned long long id, void *view, void *window);

static void on_eval(GObject *src, GAsyncResult *res, gpointer u) {
	GError *e = NULL;
	JSCValue *v = webkit_web_view_evaluate_javascript_finish(WEBKIT_WEB_VIEW(src), res, &e);
	if (v) {
		char *s = jsc_value_to_string(v);
		goEvalDone((unsigned long long)u, s, NULL);
		g_free(s);
		g_object_unref(v); // (transfer full)
	} else {
		char *m = g_strdup(e ? e->message : "evaluate failed");
		goEvalDone((unsigned long long)u, NULL, m);
		g_free(m);
	}
	if (e) g_error_free(e);
}

static void wk_eval(WebKitWebView *v, const char *js, unsigned long long id) {
	webkit_web_view_evaluate_javascript(v, js, -1, NULL, NULL, NULL, on_eval, (gpointer)id);
}

typedef struct { char *buf; int len, cap; } pngbuf;

static cairo_status_t png_write(void *closure, const unsigned char *data, unsigned int length) {
	pngbuf *b = closure;
	if (b->len + (int)length > b->cap) {
		b->cap = (b->len + (int)length) * 2 + 1024;
		b->buf = realloc(b->buf, b->cap);
		if (!b->buf) return CAIRO_STATUS_NO_MEMORY;
	}
	memcpy(b->buf + b->len, data, length);
	b->len += (int)length;
	return CAIRO_STATUS_SUCCESS;
}

static void on_snap(GObject *src, GAsyncResult *res, gpointer u) {
	GError *e = NULL;
	cairo_surface_t *sf = webkit_web_view_get_snapshot_finish(WEBKIT_WEB_VIEW(src), res, &e);
	if (!sf) {
		char *m = g_strdup(e ? e->message : "snapshot failed");
		goSnapDone((unsigned long long)u, NULL, 0, m);
		g_free(m);
		if (e) g_error_free(e);
		return;
	}
	pngbuf b = {0};
	cairo_status_t st = cairo_surface_write_to_png_stream(sf, png_write, &b);
	cairo_surface_destroy(sf);
	if (st != CAIRO_STATUS_SUCCESS) {
		free(b.buf);
		goSnapDone((unsigned long long)u, NULL, 0, "png stream failed");
		return;
	}
	goSnapDone((unsigned long long)u, b.buf, b.len, NULL);
	free(b.buf);
}

static void wk_snapshot(WebKitWebView *v, unsigned long long id) {
	webkit_web_view_get_snapshot(v, WEBKIT_SNAPSHOT_REGION_VISIBLE, WEBKIT_SNAPSHOT_OPTIONS_NONE, NULL, on_snap, (gpointer)id);
}

static void on_load_changed(WebKitWebView *v, WebKitLoadEvent ev, gpointer u) {
	if (ev == WEBKIT_LOAD_FINISHED) goLoaded((unsigned long long)u);
}

// wk_new creates the window and view on the GTK thread and reports both.
static void wk_new(unsigned long long id, int w, int h) {
	GtkWidget *win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	gtk_window_set_default_size(GTK_WINDOW(win), w, h);
	GtkWidget *view = webkit_web_view_new();
	g_signal_connect(view, "load-changed", G_CALLBACK(on_load_changed), (gpointer)id);
	gtk_container_add(GTK_CONTAINER(win), view);
	gtk_widget_show_all(win);
	goCreated(id, view, win);
}

static void wk_load(WebKitWebView *v, const char *url) { webkit_web_view_load_uri(v, url); }
static void wk_destroy(GtkWidget *w) { gtk_widget_destroy(w); }

static gboolean invoke_cb(gpointer u) { goInvoke((unsigned long long)u); return FALSE; }
static void wk_invoke(unsigned long long id) { g_main_context_invoke(NULL, invoke_cb, (gpointer)id); }

// wk_init opens the display WITHOUT exit(1) on failure (gtk_init would kill
// the process before a test could report); 0 = ok, otherwise the display
// could not be opened.
static int wk_init(void) {
	if (!gtk_init_check(NULL, NULL)) return 0;
	g_object_set(gtk_settings_get_default(), "gtk-application-prefer-dark-theme", TRUE, NULL);
	return 1;
}

static gboolean quit_cb(gpointer u) { gtk_main_quit(); return FALSE; }
static void wk_quit(void) { g_idle_add(quit_cb, NULL); }
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// Session is one WebKitGTK window. `view` and `window` are written on the GTK
// thread and published by closing `created`; read them only after that.
type Session struct {
	id      uint64
	view    *C.WebKitWebView
	window  *C.GtkWidget
	created chan struct{}
	loaded  chan struct{}
}

var (
	gtkOnce    sync.Once
	gtkErr     error
	gtkDone    chan struct{} // closed when gtk_main has returned
	gtkStarted atomic.Bool   // set before the GTK goroutine launches; Quit is a no-op before that (a nil gtkDone would wait forever)
	invMu      sync.Mutex    // guards invokes and the id counter
	invNext    uint64
	invokes    map[uint64]func()
	pendMu     sync.Mutex // guards pend
	pend       map[uint64]chan callResult
	sessions   sync.Map // id → *Session
)

type callResult struct {
	val    string
	png    []byte
	err    error
	loaded bool
}

// New starts GTK (once per process) and opens a window of the given size.
// The DISPLAY (or WAYLAND_DISPLAY) environment variable must already be set.
func New(ctx context.Context, width, height int) (*Session, error) {
	gtkOnce.Do(func() {
		done := make(chan error, 1)
		gtkDone = make(chan struct{})
		gtkStarted.Store(true)
		go func() {
			runtime.LockOSThread()
			if C.wk_init() == 0 {
				done <- errors.New("webkitprobe: GTK could not open the display (is DISPLAY set, is the X server running?)")
				close(gtkDone)
				return
			}
			done <- nil
			C.gtk_main()
			close(gtkDone)
		}()
		gtkErr = <-done
	})
	if gtkErr != nil {
		return nil, gtkErr
	}
	s := &Session{id: nextID(), created: make(chan struct{}), loaded: make(chan struct{}, 1)}
	sessions.Store(s.id, s)
	invoke(func() { C.wk_new(C.ulonglong(s.id), C.int(width), C.int(height)) })
	select {
	case <-s.created:
		return s, nil
	case <-time.After(10 * time.Second):
		return nil, errors.New("webkitprobe: the window was never created")
	}
}

// Load navigates and returns when the page has finished loading.
func (s *Session) Load(ctx context.Context, url string) error {
	// Drain a stale token (about:blank's load) so Load returns on THIS page.
	select {
	case <-s.loaded:
	default:
	}
	invoke(func() {
		cstr := C.CString(url)
		defer C.free(unsafe.Pointer(cstr))
		C.wk_load(s.view, cstr)
	})
	select {
	case <-s.loaded:
		return nil
	case <-time.After(60 * time.Second):
		return fmt.Errorf("webkitprobe: %s did not finish loading in 60s", url)
	}
}

// Eval runs JavaScript and returns its string result as jsc_value_to_string
// gives it: null and undefined come back as the strings "null" and
// "undefined"; objects must be JSON.stringify'd by the caller. The ctx is
// advisory; the call's own deadline is 60 s.
func (s *Session) Eval(ctx context.Context, js string) (string, error) {
	id, ch := register()
	invoke(func() {
		cjs := C.CString(js)
		defer C.free(unsafe.Pointer(cjs))
		C.wk_eval(s.view, cjs, C.ulonglong(id))
	})
	select {
	case r := <-ch:
		if r.err != nil {
			return "", fmt.Errorf("webkitprobe: evaluate: %w", r.err)
		}
		return r.val, nil
	case <-time.After(60 * time.Second):
		unregister(id)
		return "", errors.New("webkitprobe: evaluate did not answer in 60s")
	}
}

// Snapshot returns a PNG of what the window shows.
func (s *Session) Snapshot(ctx context.Context) ([]byte, error) {
	id, ch := register()
	invoke(func() { C.wk_snapshot(s.view, C.ulonglong(id)) })
	select {
	case r := <-ch:
		if r.err != nil {
			return nil, fmt.Errorf("webkitprobe: snapshot: %w", r.err)
		}
		return r.png, nil
	case <-time.After(30 * time.Second):
		unregister(id)
		return nil, errors.New("webkitprobe: snapshot did not answer in 30s")
	}
}

// Close destroys the window. The GTK thread keeps running for later sessions.
func (s *Session) Close() {
	w := s.window
	if w != nil {
		invoke(func() { C.wk_destroy(w) })
	}
	sessions.Delete(s.id)
}

// Quit stops GTK's main loop and waits for it to return — for a process that
// is done with WebKit and about to take its display away (killing the X
// server under a live GTK connection is a fatal I/O error in GTK).
func Quit(ctx context.Context) error {
	if !gtkStarted.Load() {
		return nil // GTK never started (New was never called, or failed): nothing to stop
	}
	invoke(func() { C.wk_quit() })
	select {
	case <-gtkDone:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("webkitprobe: GTK's main loop did not stop: %w", ctx.Err())
	}
}

func nextID() uint64 { invMu.Lock(); defer invMu.Unlock(); invNext++; return invNext }

// invoke runs f on the GTK thread (asynchronously; f must not be touched
// after this returns).
func invoke(f func()) {
	invMu.Lock() // one critical section: the counter and the registry share it (nextID would re-lock)
	invNext++
	id := invNext
	if invokes == nil {
		invokes = map[uint64]func(){}
	}
	invokes[id] = f
	invMu.Unlock()
	C.wk_invoke(C.ulonglong(id))
}

//export goInvoke
func goInvoke(id C.ulonglong) {
	invMu.Lock()
	f := invokes[uint64(id)]
	delete(invokes, uint64(id))
	invMu.Unlock()
	if f != nil {
		f()
	}
}

func register() (uint64, chan callResult) {
	id := nextID()
	ch := make(chan callResult, 1)
	pendMu.Lock()
	if pend == nil {
		pend = map[uint64]chan callResult{}
	}
	pend[id] = ch
	pendMu.Unlock()
	return id, ch
}

func unregister(id uint64) {
	pendMu.Lock()
	delete(pend, id)
	pendMu.Unlock()
}

func deliver(id uint64, r callResult) {
	pendMu.Lock()
	ch := pend[id]
	delete(pend, id)
	pendMu.Unlock()
	if ch != nil {
		ch <- r
	}
}

//export goEvalDone
func goEvalDone(id C.ulonglong, value, err *C.char) {
	r := callResult{}
	if value != nil {
		r.val = C.GoString(value)
	}
	if err != nil {
		r.err = errors.New(C.GoString(err))
	}
	deliver(uint64(id), r)
}

//export goSnapDone
func goSnapDone(id C.ulonglong, png unsafe.Pointer, length C.int, err *C.char) {
	r := callResult{}
	if png != nil && length > 0 {
		r.png = C.GoBytes(png, length)
	}
	if err != nil {
		r.err = errors.New(C.GoString(err))
	}
	deliver(uint64(id), r)
}

//export goLoaded
func goLoaded(id C.ulonglong) {
	if v, ok := sessions.Load(uint64(id)); ok {
		select {
		case v.(*Session).loaded <- struct{}{}:
		default:
		}
	}
}

//export goCreated
func goCreated(id C.ulonglong, view, window unsafe.Pointer) {
	if v, ok := sessions.Load(uint64(id)); ok {
		s := v.(*Session)
		s.view = (*C.WebKitWebView)(view)
		s.window = (*C.GtkWidget)(window)
		close(s.created) // publishes view/window to New()
	}
}
