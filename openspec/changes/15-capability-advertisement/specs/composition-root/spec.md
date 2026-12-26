# composition-root

## MODIFIED Requirements

### Requirement: The root is the only composer

`daemon/cmd/zbotd` SHALL be the daemon's only `package main`. It MAY
import `zbot/zh`, `zbot/shard/*`, `zbot/daemon` and third-party
libraries, and nothing else (no product). It and the product's root
(`agent-jk/main.go`) — both over the one recipe, `daemon/boot` — SHALL be
the only places that name shards and the daemon (go-rules 6). Every other
`package main` is a tool or a client: the vendoring tool under
`shards/memory/tools/`, the product's CLI `agent-jk/cmd/zbot`. The root
mounts pieces and wires their slots; it names no plane's tool roster — the
planes derive their rosters and their prompts from the capability registry
the pieces publish into.

#### Scenario: Builds standalone, closure clean

- **WHEN** `GOWORK=off go build ./cmd/zbotd` is run in `daemon/`
- **THEN** it builds, and `go list -deps -test` of the daemon names only
  `zbot/zh`, `zbot/shard/*`, `zbot/daemon` under `zbot/`

#### Scenario: Exactly one main

- **WHEN** every `.go` file under `zh/`, `shards/`, `daemon/` and
  `agent-jk/` is searched for `^package main$` and the hits are grouped
  by directory
- **THEN** the directories are exactly `daemon/cmd/zbotd`,
  `shards/memory/tools/lbug-setup`, `shards/tools/mcp/testdata/echoServer`
  (a test fixture), the root of `agent-jk`, and `agent-jk/cmd/zbot` —
  one root per binary, one tool, one fixture, one client — and nothing
  under `zh/`
