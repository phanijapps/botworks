//go:build !nogui

package main

import (
	"net/url"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// registerArtifactWindow owns the content-only native viewer.
func registerArtifactWindow(app *application.App, parent *application.WebviewWindow, token string, address func() string) {
	var viewer atomic.Pointer[application.WebviewWindow]
	app.Event.On("botworks:"+token+":artifact", func(event *application.CustomEvent) {
		if event.Sender != parent.Name() || address() == "" {
			return
		}
		if child := viewer.Load(); child != nil {
			child.Show()
			child.Focus()
			return
		}
		target := url.URL{Scheme: "http", Host: address(), Path: "/", Fragment: "botworks-artifact=" + token}
		child := app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name: "botworks-artifact", Title: productName + " · Artifact", Width: 1000, Height: 760, MinWidth: 320, MinHeight: 240,
			Frameless: true, URL: target.String(), AllowSimpleEventEmit: true, InitialPosition: application.WindowCentered,
		})
		viewer.Store(child)
		child.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { viewer.CompareAndSwap(child, nil) })
		child.Show()
	})
	app.Event.On("botworks:"+token+":close-artifact", func(event *application.CustomEvent) {
		if child := viewer.Load(); event.Sender == "botworks-artifact" && child != nil {
			child.Close()
		}
	})
	app.Event.On("botworks:"+token+":return-artifact", func(event *application.CustomEvent) {
		if child := viewer.Load(); event.Sender == "botworks-artifact" && child != nil {
			child.Close()
			parent.Show()
			parent.Focus()
		}
	})
}
