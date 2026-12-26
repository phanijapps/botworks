// agent-jk is Karta: the daemon WITH wards — the composition recipe over
// zh, the shards and the daemon, with the product's ward vault bound, so
// the ward seams come alive (engine slot, ward routes, the chat ward
// plane, restart recovery, staged-deletion recovery) and serves its web
// UI when built with it (-tags embedui, 09). The recipe lives in daemon/boot; this binary is one call.
package main

import "zbot/daemon/boot"

func main() {
	boot.Main(boot.Config{Name: "agent-jk", Wards: openWards, UI: embeddedUI()})
}
