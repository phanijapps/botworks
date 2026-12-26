//go:build linux && gtk3 && cgo && !nogui

package main

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>

extern void kartaGTKAttachmentDrop(char **uris, char *address);

static GtkWidget *kartaDropWindow;
static GtkWidget *kartaDropWebView;

typedef struct { gint x; gint y; } KartaDropPosition;
typedef struct {
	gchar **uris;
	gchar *address;
} KartaDropFiles;

static void karta_drop_target_checked(GObject *source, GAsyncResult *result, gpointer data) {
	KartaDropFiles *drop = data;
	WebKitWebView *view = WEBKIT_WEB_VIEW(source);
	JSCValue *allowed = webkit_web_view_evaluate_javascript_finish(view, result, NULL);
	if (allowed && jsc_value_is_boolean(allowed) && jsc_value_to_boolean(allowed) &&
			g_strcmp0(webkit_web_view_get_uri(view), drop->address) == 0) {
		kartaGTKAttachmentDrop(drop->uris, drop->address);
	}
	if (allowed) g_object_unref(allowed);
	g_strfreev(drop->uris);
	g_free(drop->address);
	g_free(drop);
}

static gboolean karta_drop_hook(GSignalInvocationHint *hint, guint n, const GValue *values, gpointer user_data) {
	GtkWidget *widget = GTK_WIDGET(g_value_get_object(values));
	if (!WEBKIT_IS_WEB_VIEW(widget) || gtk_widget_get_toplevel(widget) != kartaDropWindow)
		return TRUE;

	GdkDragContext *context = GDK_DRAG_CONTEXT(g_value_get_object(values + 1));
	if (n == 5) {
		// This signal is emitted when the user releases the mouse, unlike
		// transient selection requests during drag motion.
		KartaDropPosition *position = g_new(KartaDropPosition, 1);
		position->x = g_value_get_int(values + 2);
		position->y = g_value_get_int(values + 3);
		g_object_set_data_full(G_OBJECT(context), "karta-native-drop", position, g_free);
	} else if (n == 7) {
		KartaDropPosition *position = g_object_steal_data(G_OBJECT(context), "karta-native-drop");
		if (!position) return TRUE;
		GtkSelectionData *selection = g_value_get_boxed(values + 4);
		gchar **uris = gtk_selection_data_get_uris(selection);
		const char *address = webkit_web_view_get_uri(WEBKIT_WEB_VIEW(widget));
		if (uris && address) {
			if (!kartaDropWebView) {
				kartaDropWebView = widget;
				g_object_add_weak_pointer(G_OBJECT(widget), (gpointer*)&kartaDropWebView);
			}
			KartaDropFiles *drop = g_new(KartaDropFiles, 1);
			drop->uris = uris;
			drop->address = g_strdup(address);
			// The hit test receives coordinates only. Native paths remain here
			// and are opened only after the current UI accepts this target.
			gchar *test = g_strdup_printf("(() => { const hit=document.elementFromPoint(%d,%d); return !!hit && !hit.closest('[inert]') && !!hit.closest('[data-karta-native-drop]'); })()", position->x, position->y);
			webkit_web_view_evaluate_javascript(WEBKIT_WEB_VIEW(widget), test, -1, NULL, NULL, NULL, karta_drop_target_checked, drop);
			g_free(test);
			uris = NULL;
		}
		g_strfreev(uris);
		g_free(position);
	}
	return TRUE;
}

static void karta_install_drop(GtkWidget *window) {
	kartaDropWindow = window;
	g_signal_add_emission_hook(g_signal_lookup("drag-drop", GTK_TYPE_WIDGET), 0, karta_drop_hook, NULL, NULL);
	g_signal_add_emission_hook(g_signal_lookup("drag-data-received", GTK_TYPE_WIDGET), 0, karta_drop_hook, NULL, NULL);
}

static const char *karta_drop_address(void) {
	return kartaDropWebView ? webkit_web_view_get_uri(WEBKIT_WEB_VIEW(kartaDropWebView)) : NULL;
}

static void karta_publish_drop(const char *js) {
	if (kartaDropWebView) {
		webkit_web_view_evaluate_javascript(WEBKIT_WEB_VIEW(kartaDropWebView), js, -1, NULL, NULL, NULL, NULL, NULL);
	}
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"zbot/daemon/apiclient"
)

const nativeAttachmentDropEnabled = true

type gtkAttachmentDrop struct {
	ctx  context.Context
	addr string
	busy atomic.Bool
}

type nativeUploadFailure struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (f nativeUploadFailure) Error() string { return "could not stage file" }

// The shell has a single window. Only GTK emits native file paths into this
// adapter. The webview never has a binding accepting paths from JavaScript.
var gtkDrop atomic.Pointer[gtkAttachmentDrop]

func installNativeAttachmentDrop(ctx context.Context, window *application.WebviewWindow, addr string) {
	gtkDrop.Store(&gtkAttachmentDrop{ctx: ctx, addr: addr})
	application.InvokeSync(func() {
		if native := window.NativeWindow(); native != nil {
			C.karta_install_drop((*C.GtkWidget)(native))
		}
	})
}

func nativeDropPage(address, daemon string) *url.URL {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || u.Host != daemon {
		return nil
	}
	return u
}

func nativeDropSession(address, daemon string) string {
	u := nativeDropPage(address, daemon)
	if u == nil {
		return ""
	}
	if u.Path == "/" || u.Path == "/chat" {
		return "default"
	}
	session, ok := strings.CutPrefix(u.Path, "/research/")
	if ok && session != "" && !strings.Contains(session, "/") {
		return session
	}
	return ""
}

//export kartaGTKAttachmentDrop
func kartaGTKAttachmentDrop(uris **C.char, address *C.char) {
	bridge := gtkDrop.Load()
	if bridge == nil {
		return
	}
	session := nativeDropSession(C.GoString(address), bridge.addr)
	if session == "" || !bridge.busy.CompareAndSwap(false, true) {
		return
	}
	var paths []string
	for i := uintptr(0); i < 9; i++ {
		raw := *(**C.char)(unsafe.Add(unsafe.Pointer(uris), i*unsafe.Sizeof(uris)))
		if raw == nil {
			break
		}
		u, err := url.Parse(C.GoString(raw))
		if err == nil && u.Scheme == "file" && (u.Host == "" || u.Host == "localhost") && filepath.IsAbs(u.Path) {
			paths = append(paths, u.Path)
		}
	}
	go bridge.stage(session, paths)
}

func (d *gtkAttachmentDrop) stage(session string, paths []string) {
	defer d.busy.Store(false)
	ctx, cancel := context.WithTimeout(d.ctx, 2*time.Minute)
	defer cancel()
	result := struct {
		Session string                     `json:"session"`
		Files   []apiclient.ChatAttachment `json:"files"`
		Failed  []nativeUploadFailure      `json:"failed"`
		Errors  []string                   `json:"errors"`
	}{Session: session}
	client, err := apiclient.NewClientWithResponses("http://" + d.addr)
	if err != nil {
		return
	}
	response, err := client.GetChatAttachmentLimitsWithResponse(ctx)
	if err != nil || response.JSON200 == nil {
		result.Errors = append(result.Errors, "Could not load attachment limits.")
	} else {
		limits := *response.JSON200
		var size int64
		for _, path := range paths {
			file, err := stageNativeFile(ctx, client, session, path, limits, len(result.Files), size)
			if err != nil {
				var failed nativeUploadFailure
				if errors.As(err, &failed) {
					result.Failed = append(result.Failed, failed)
				}
				result.Errors = append(result.Errors, fmt.Sprintf("%s: %s", filepath.Base(path), err))
				continue
			}
			result.Files = append(result.Files, file)
			size += file.Size
		}
	}
	if len(result.Files) == 0 && len(result.Errors) == 0 {
		result.Errors = append(result.Errors, "Choose a regular local file.")
	}
	payload, err := json.Marshal(result)
	if err == nil && d.ctx.Err() == nil {
		application.InvokeSync(func() {
			address := C.karta_drop_address()
			if address == nil || nativeDropPage(C.GoString(address), d.addr) == nil {
				return
			}
			// The daemon-hosted SPA does not boot the Wails JS runtime.
			// Deliver only scoped daemon references directly to our WebKit view.
			js := C.CString(fmt.Sprintf("if (location.origin === %q) window.dispatchEvent(new CustomEvent('karta:native-attachment-drop',{detail:%s}));", "http://"+d.addr, payload))
			defer C.free(unsafe.Pointer(js))
			C.karta_publish_drop(js)
		})
	}
}

func stageNativeFile(ctx context.Context, client *apiclient.ClientWithResponses, session, path string, limits apiclient.ChatAttachmentLimits, count int, used int64) (apiclient.ChatAttachment, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return apiclient.ChatAttachment{}, errors.New("could not open file")
	}
	file := os.NewFile(uintptr(fd), path)
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return apiclient.ChatAttachment{}, errors.New("choose a regular file")
	}
	if count >= limits.MaxFiles || info.Size() > limits.MaxFileBytes || info.Size() > limits.MaxMessageBytes-used {
		return apiclient.ChatAttachment{}, errors.New("exceeds the attachment limit")
	}
	upload, err := client.StageChatAttachmentWithBodyWithResponse(ctx, session,
		&apiclient.StageChatAttachmentParams{Name: filepath.Base(path)}, "application/octet-stream", file)
	if err != nil || upload.JSON201 == nil || upload.StatusCode() != http.StatusCreated {
		return apiclient.ChatAttachment{}, nativeUploadFailure{Name: filepath.Base(path), Size: info.Size()}
	}
	return *upload.JSON201, nil
}
