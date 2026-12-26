//go:build !nogui && (!linux || !gtk3 || !cgo)

package main

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const nativeAttachmentDropEnabled = false

func installNativeAttachmentDrop(context.Context, *application.WebviewWindow, string) {}
