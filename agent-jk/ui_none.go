//go:build !embedui

package main

import "io/fs"

// embeddedUI is nil without the embedui tag: the product is the daemon
// with wards and no face (the conformance suite's build; a headless
// install).
func embeddedUI() fs.FS { return nil }
