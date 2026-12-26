//go:build !nogui

package main

import (
	"net/url"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// registerGraphWindow owns the knowledge-map window (knowledge-graph D): a
// view-only pop-out the operator opens from the window controls beside Pin
// and Contract window. Sibling of registerArtifactWindow: the webview emits
// botworks:<token>:graph; a second click focuses the open window instead of
// opening another; close-graph comes from the window's own Close.
func registerGraphWindow(app *application.App, parent *application.WebviewWindow, token string, address func() string) {
	var viewer atomic.Pointer[application.WebviewWindow]
	app.Event.On("botworks:"+token+":graph", func(event *application.CustomEvent) {
		if event.Sender != parent.Name() || address() == "" {
			return
		}
		if child := viewer.Load(); child != nil {
			child.Show()
			child.Focus()
			return
		}
		target := url.URL{Scheme: "http", Host: address(), Path: "/", Fragment: "botworks-graph=" + token}
		child := app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name: "botworks-graph", Title: productName + " · Knowledge graph", Width: 1180, Height: 820, MinWidth: 480, MinHeight: 360,
			Frameless: true, URL: target.String(), AllowSimpleEventEmit: true, InitialPosition: application.WindowCentered,
		})
		viewer.Store(child)
		child.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { viewer.CompareAndSwap(child, nil) })
		child.Show()
	})
	app.Event.On("botworks:"+token+":close-graph", func(event *application.CustomEvent) {
		if child := viewer.Load(); event.Sender == "botworks-graph" && child != nil {
			child.Close()
		}
	})
}
