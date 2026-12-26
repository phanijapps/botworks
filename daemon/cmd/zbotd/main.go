// zbotd is Karta's headless daemon: the composition recipe over zh, the
// shards and the daemon, with NO ward vault bound (07's decision — the
// vault is the product's; agent-jk binds it). Everything lives in
// daemon/boot; this file is the whole binary.
package main

import "zbot/daemon/boot"

func main() {
	boot.Main(boot.Config{Name: "zbotd"})
}
