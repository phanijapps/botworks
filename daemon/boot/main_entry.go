package boot

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"zbot/daemon/connectorworker"
	"zbot/daemon/kartaclient"
)

// Main is the binary entry both products share: flags, the one context
// root, the one-time setup, then Run. A product's main is one line:
// boot.Main(boot.Config{Name: "zbotd"}) — or with a vault and a UI.
func Main(cfg Config) {
	// The run bridge's client (20): a script's `karta` call is `exec
	// "$KARTA_BIN" __karta "$@"` — answered here, before any flag parses.
	if len(os.Args) > 1 && os.Args[1] == "__karta" {
		os.Exit(kartaclient.Run(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "__connector_supervisor" {
		os.Exit(connectorworker.RunManagedSupervisor(os.Args[2:]))
	}
	cfg.desktopConnectorTicket = takeDesktopConnectorTicket(cfg.UI != nil)
	homeFlag := flag.String("home", cfg.Home, "z-Bot home root (default ~/.zbot; ZBOT_HOME also honored)")
	seedFlag := flag.String("seed-memory", "", "write a fixture seed (JSON: sessions with observations, entities, relationships) through the real distillation path into a FRESH home's alaya and exit — conformance fixtures only")
	setupFlag := flag.Bool("setup", false, "run the one-time setup (the embedding runtime and model under the home) and exit — the daemon itself never downloads")
	recovery := flag.Bool("connector-recovery", false, "revoke saved automatic connector approvals after a home restore")
	flag.Parse()
	cfg.connectorRecovery = *recovery

	// The one context root (go-rules 2.2: Background only in main). It
	// is created before any wiring so bootstrap-era work is cancellable.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	watchDesktopParent(stop)
	if *setupFlag { // the one-time setup, then exit — never the daemon
		if err := runSetup(ctx, os.Stdout, flag.CommandLine); err != nil {
			fmt.Fprintln(os.Stderr, cfg.Name+" --setup:", err)
			os.Exit(1)
		}
		return
	}

	if err := Run(ctx, cfg, *homeFlag, *seedFlag); err != nil {
		log.Fatalf("%s: %v", cfg.Name, err)
	}
}
