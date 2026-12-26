// Command karta is the Karta window: a Wails v3 webview that runs the
// product binary (agent-jk) beside it, shows "Starting Karta" until the
// product answers GET /healthz, then shows the UI the product serves, and
// takes the product down when the window closes. A client of the daemon —
// it imports the generated client and nothing else of the tree.
//
// Build (Linux, GTK3/WebKitGTK 4.1 stack): go build -tags gtk3 .
// The Wails import is confined to this file; -tags nogui builds a stub
// instead, so vet/test/lint run on machines without the webkit headers.
//go:build !nogui

package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"zbot/desktop/sidecar"
)

//go:embed icon-512.png
var icon []byte // a copy of agent-jk/ui/public/icon-512.png — the product's icon, as the window's

const defaultAddress = sidecar.DefaultAddress

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "karta:", err)
		os.Exit(1)
	}
}

func run() error {
	// The window's one root context: everything the shell starts waits on
	// it, and it is cancelled when the window goes.
	ctx, cancel := context.WithCancel(context.Background()) // ctx-ok: karta-root — the root; see scripts/gates.sh CTX_ALLOWLIST
	defer cancel()

	home := flag.String("home", defaultHome(), "Karta home root (default ~/.zbot; ZBOT_HOME also honored) — passed to the product")
	daemon := flag.String("daemon", "", "path to the product binary (default: agent-jk beside this executable)")
	address := flag.String("address", envOr("ZBOT_ADDRESS", defaultAddress), "host:port to wait for the product on — must match server.address in <home>/config.yaml (default 127.0.0.1:8787); this does not configure the product")
	timeout := flag.Duration("timeout", sidecar.DefaultTimeout, "how long to wait for the product before the window says why it did not start")
	flag.Parse()

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("cannot locate my own executable to find the product beside it: %w", err)
	}
	bin := sidecar.Resolve(*daemon, exe)
	spec := sidecar.Spec{Bin: bin, Home: *home, Address: *address, Timeout: *timeout, Output: os.Stderr}

	app := application.New(application.Options{
		Name:        "Karta",
		Description: "A local-first agent workspace",
		Icon:        icon,
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Karta",
		Width:     1440,
		Height:    900,
		MinWidth:  1024,
		MinHeight: 700,
		Linux:     application.LinuxWindow{Icon: icon},
	})
	// Maximized: the product's layout matches a maximized browser tab's on
	// first run (13). The minimum stays 1024×700 for when the operator
	// un-maximizes.
	window.Maximise()
	window.SetHTML(startingPage(*home, *address, *timeout))

	// The product's lifetime, owned from here (lifecycle.go): started when
	// the app is up, stopped when the window closes or the shell is
	// signalled — including the window closing while the product starts.
	var sh shell
	defer func() {
		sh.close()
		if err := sh.stopError(); err != nil {
			fmt.Fprintln(os.Stderr, "karta: stopping the product:", err)
		}
	}()

	// One window: closing it ends the shell (Linux has no "quit after the
	// last window" switch — the window says so itself).
	window.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { app.Quit() })

	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		addr, err := sh.launch(ctx, spec)
		if errors.Is(err, errClosed) {
			return // the window is gone; the product was stopped
		}
		if err != nil {
			window.SetHTML(failedPage(err, bin))
			return
		}
		window.SetURL("http://" + addr)
	})
	watchSignals(sh.close, app.Quit)

	if err := app.Run(); err != nil {
		return fmt.Errorf("window: %w", err)
	}
	return nil
}

func defaultHome() string {
	if h, ok := os.LookupEnv("ZBOT_HOME"); ok && h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".zbot"
	}
	return filepath.Join(home, ".zbot")
}

func envOr(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

// watchSignals turns SIGINT/SIGTERM (a logout, a supervisor, Ctrl-C in a
// terminal) into an orderly exit: the product is stopped first, then the
// window goes — never the other way round, never an orphan.
func watchSignals(stop func(), quit func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ch
		stop()
		quit()
	}()
}
