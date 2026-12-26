// Command karta is the Karta window: a Wails v3 webview that runs the
// product binary (agent-jk) beside it, shows "Starting Karta" until the
// product answers GET /healthz, then shows the UI the product serves, and
// takes the product down when the window closes. A client of the daemon —
// it imports the generated client and nothing else of the tree.
//
// Build (Linux, GTK3/WebKitGTK 4.1 stack): go build -tags gtk3 .
// -tags nogui builds a stub so tests can run without the WebKit headers.
//go:build !nogui

package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"zbot/desktop/sidecar"
)

//go:embed icon-512.png
var icon []byte // a copy of agent-jk/ui/public/icon-512.png — the product's icon, as the window's

const (
	defaultAddress  = sidecar.DefaultAddress
	workspaceWidth  = 1280
	workspaceHeight = 740
)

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

	home := flag.String("home", defaultHome(), productName+" home root (default ~/.zbot; ZBOT_HOME also honored) — passed to the product")
	daemon := flag.String("daemon", "", "path to the product binary (default: agent-jk beside this executable)")
	address := flag.String("address", envOr("ZBOT_ADDRESS", defaultAddress), "host:port to wait for the product on — must match server.address in <home>/config.yaml (default 127.0.0.1:8787); this does not configure the product")
	timeout := flag.Duration("timeout", sidecar.DefaultTimeout, "how long to wait for the product before the window says why it did not start")
	flag.Parse()

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("cannot locate my own executable to find the product beside it: %w", err)
	}
	bin := sidecar.Resolve(*daemon, exe)
	ticket := ""
	host, _, addressErr := net.SplitHostPort(*address)
	if addressErr == nil && (strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()) {
		ticket = rand.Text()
	}
	spec := sidecar.Spec{ConnectorTicket: ticket, Bin: bin, Home: *home, Address: *address, Timeout: *timeout, Output: os.Stderr}

	app := application.New(application.Options{
		Name:        productName,
		Description: productDescription,
		Icon:        icon,
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		Linux:       application.LinuxOptions{ApplicationID: "org.wails.karta"},
	})
	windowToken := rand.Text()
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                 "botworks-main",
		Title:                productName,
		Frameless:            true,
		AllowSimpleEventEmit: true,
		Width:                workspaceWidth,
		Height:               workspaceHeight,
		MinWidth:             320,
		MinHeight:            100,
		InitialPosition:      application.WindowCentered,
		Hidden:               true,
		EnableFileDrop:       nativeAttachmentDropEnabled,
		Linux:                application.LinuxWindow{Icon: icon},
	})
	var productAddr atomic.Pointer[string]
	registerWindowModes(app, window, windowToken, func() string {
		if a := productAddr.Load(); a != nil {
			return *a
		}
		return ""
	})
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
		if screen := app.Screen.GetPrimary(); screen != nil && screen.WorkArea.Width > 0 && screen.WorkArea.Height > 0 {
			// Leave room for the platform's decorations on smaller displays.
			width := min(workspaceWidth, max(1, screen.WorkArea.Width-24))
			height := min(workspaceHeight, max(1, screen.WorkArea.Height-48))
			window.SetMinSize(min(320, width), min(100, height))
			window.SetSize(width, height)
			window.Center()
		}
		window.Show()
		addr, err := sh.launch(ctx, spec)
		if errors.Is(err, errClosed) {
			return // the window is gone; the product was stopped
		}
		if err != nil {
			window.SetHTML(failedPage(err, bin))
			return
		}
		productAddr.Store(&addr)
		page := "http://" + addr + "/#botworks-window=" + windowToken
		if ticket != "" {
			page += "&karta-connector=" + ticket
		}
		window.SetURL(page)
		installNativeAttachmentDrop(ctx, window, addr)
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
