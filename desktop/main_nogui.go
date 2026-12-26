// Command karta's stub for machines without the webview headers: -tags nogui
// builds a binary that says how to build the real one, so vet, test and
// lint run everywhere while the window itself is built where it can run.
//go:build nogui

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "karta: built without the window (-tags nogui). Build with -tags gtk3 on Linux (see desktop/AGENTS.md); this stub only exists so the module vets, tests and lints anywhere.")
	os.Exit(1)
}
