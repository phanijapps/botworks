// karta is the run bridge's client (20): the binary a script's `karta`
// shim executes. It dials the run's socket and exits with the engine's
// reply — nothing more, and nothing of the daemon's or an engine's.
package main

import (
	"os"

	"zbot/daemon/kartaclient"
)

func main() { os.Exit(kartaclient.Run(os.Args[1:])) }
