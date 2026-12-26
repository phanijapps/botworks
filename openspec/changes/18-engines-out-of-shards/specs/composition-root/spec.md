# composition-root

## MODIFIED Requirements

### Requirement: The root is the only composer
`daemon/cmd/zbotd` SHALL be the daemon's only `package main`. It MAY
import `zbot/zh`, `zbot/shard/*`, `zbot/engine/*`, `zbot/daemon` and
third-party libraries, and nothing else (no product). It and the product's
root (`agent-jk/main.go`) — both over the one recipe, `daemon/boot` — SHALL
be the only places that name shards, engines and the daemon (go-rules 6).
Every other `package main` is a tool or a client: the vendoring tool under
`shards/memory/tools/`, the product's CLI `agent-jk/cmd/zbot`. Outside
`engines/`, only `daemon/boot` SHALL name an engine's concrete type; it
mounts an engine by publishing it on the plate's `domain.AgentEngine` slot.

#### Scenario: Builds standalone, closure clean

- **WHEN** `GOWORK=off go build ./cmd/zbotd` is run in `daemon/`
- **THEN** it builds, and `go list -deps -test` of the daemon names only
  `zbot/zh`, `zbot/shard/*`, `zbot/engine/*`, `zbot/daemon` under `zbot/`

#### Scenario: Exactly one main

- **WHEN** every `.go` file under `zh/`, `shards/`, `engines/`, `daemon/`
  and `agent-jk/` is searched for `^package main$` and the hits are grouped
  by directory
- **THEN** the directories are exactly `daemon/cmd/zbotd`,
  `shards/memory/tools/lbug-setup`, `shards/tools/mcp/testdata/echoServer`
  (a test fixture), the root of `agent-jk`, and `agent-jk/cmd/zbot` —
  one root per binary, one tool, one fixture, one client — and nothing
  under `zh/` or `engines/`

### Requirement: The allowlist promise is kept

The harness entry points 04 and 05 allowlisted by name SHALL be reachable
from the root. The workspace-measured `deadcode` over the rebuilt tree
SHALL report only the names deadcode cannot see by construction — the
`.Def` methods that satisfy `domain.Tool` by delegation — and
`scripts/hygiene-gates.sh`'s `newtree_allow` SHALL list exactly those.

#### Scenario: The fourteen names become reachable

- **WHEN** `deadcode -test` is run from the workspace root over
  `zbot/zh/... zbot/shard/... zbot/engine/... zbot/daemon/... zbot/agent-jk/...`
  (no donor root exists)
- **THEN** the tree's unreachable names are exactly the dispatch-only
  `.Def` methods (one today: `readFileTool.Def`, in `engines/eino` since 18) and `newtree_allow`
  matches
