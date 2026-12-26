//go:build embedui

package main

import (
	"embed"
	"io/fs"
)

// uiDist is the product's web UI, embedded at build time — only when the
// binary is built with -tags embedui (task build:agent-jk, after task
// build:ui). A fresh checkout's go test compiles without a UI build; the
// shipped binary carries it.
//
//go:embed all:ui/dist
var uiDist embed.FS

// embeddedUI is the SPA's build root (the directory holding index.html)
// as the daemon's MountUI takes it. //go:embed keeps the directive's
// ui/dist prefix; fs.Sub strips it (and maps "." to the sub's root). The
// error is impossible by construction — the directive names the directory.
func embeddedUI() fs.FS {
	sub, err := fs.Sub(uiDist, "ui/dist")
	if err != nil {
		panic(err)
	}
	return sub
}
