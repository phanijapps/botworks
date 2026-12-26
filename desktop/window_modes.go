//go:build !nogui

package main

import (
	"fmt"
	"net/url"
	"os"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type windowBounds struct{ X, Y, Width, Height int }

type windowModes struct {
	mu        sync.Mutex
	window    *application.WebviewWindow
	mode      string
	workbench windowBounds
}

func (m *windowModes) bounds() windowBounds {
	x, y := m.window.Position()
	w, h := m.window.Size()
	return windowBounds{x, y, w, h}
}

// change resizes the existing window, preserving the user's workbench bounds.
func (m *windowModes) change(mode string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mode == mode {
		return
	}
	current := m.bounds()
	if m.mode == "workbench" {
		m.workbench = current
	}
	if m.window.IsMaximised() {
		m.window.UnMaximise()
	}
	w, h := workspaceWidth, workspaceHeight
	switch mode {
	case "focus":
		w, h = 560, 680
	case "pocket":
		w, h = 450, 104
	case "monitor":
		w, h = 390, 210
	case "workbench":
		if m.workbench.Width > 0 {
			w, h = m.workbench.Width, m.workbench.Height
		}
	default:
		return
	}
	x, y := current.X+(current.Width-w)/2, current.Y+(current.Height-h)/2
	if mode == "workbench" && m.workbench.Width > 0 {
		x, y = m.workbench.X, m.workbench.Y
	}
	if screen, err := m.window.GetScreen(); err == nil && screen != nil && screen.WorkArea.Width > 0 && screen.WorkArea.Height > 0 {
		area := screen.WorkArea
		w, h = min(w, area.Width), min(h, area.Height)
		x = max(area.X, min(x, area.X+area.Width-w))
		y = max(area.Y, min(y, area.Y+area.Height-h))
	}
	m.window.SetResizable(true)
	m.window.SetMinSize(min(w, 320), min(h, 100))
	m.window.SetSize(w, h)
	m.window.SetPosition(x, y)
	m.window.SetResizable(mode == "workbench" || mode == "focus")
	m.mode = mode
}

func registerWindowModes(app *application.App, window *application.WebviewWindow, token string, address func() string) {
	modes := &windowModes{window: window, mode: "workbench"}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		shortcut := os.Getenv("BOTWORKS_POCKET_SHORTCUT")
		if shortcut == "" {
			shortcut = "Ctrl+Alt+B"
		}
		if err := app.GlobalShortcut.Register(shortcut, func() {
			window.Show()
			window.Focus()
			window.ExecJS(`window.dispatchEvent(new CustomEvent("botworks:native-mode",{detail:"pocket"}))`)
		}); err != nil {
			fmt.Fprintln(os.Stderr, "botworks: pocket shortcut:", err)
		}
	})
	var resultWindow atomic.Pointer[application.WebviewWindow]
	registerArtifactWindow(app, window, token, address)
	registerGraphWindow(app, window, token, address)
	actions := map[string]func(){
		"workbench": func() { modes.change("workbench") },
		"focus":     func() { modes.change("focus") },
		"pocket":    func() { modes.change("pocket") },
		"monitor":   func() { modes.change("monitor") },
		"pin":       func() { window.SetAlwaysOnTop(true) },
		"unpin":     func() { window.SetAlwaysOnTop(false) },
		"minimize":  func() { window.Minimise() },
		"maximize":  func() { window.ToggleMaximise() },
		"close":     window.Close,
	}
	actions["float"] = func() {
		addr := address()
		if addr == "" {
			return
		}
		if existing := resultWindow.Load(); existing != nil {
			existing.Show()
			existing.Focus()
			return
		}
		target := url.URL{Scheme: "http", Host: addr, Path: "/", Fragment: "botworks-result=" + token}
		child := app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name: "botworks-result", Title: productName + " · Result", Width: 420, Height: 360, Frameless: true,
			URL: target.String(), AllowSimpleEventEmit: true, InitialPosition: application.WindowCentered,
		})
		resultWindow.Store(child)
		child.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { resultWindow.CompareAndSwap(child, nil) })
		child.Show()
	}
	app.Event.On("botworks:"+token+":close-result", func(event *application.CustomEvent) {
		if child := resultWindow.Load(); event.Sender == "botworks-result" && child != nil {
			child.Close()
		}
	})

	app.Event.On("botworks:"+token+":return-result", func(event *application.CustomEvent) {
		if child := resultWindow.Load(); event.Sender == "botworks-result" && child != nil {
			child.Close()
			window.Show()
			window.Focus()
		}
	})

	for action, fn := range actions {
		app.Event.On("botworks:"+token+":"+action, func(event *application.CustomEvent) {
			if event.Sender == window.Name() {
				fn()
			}
		})
	}
}
