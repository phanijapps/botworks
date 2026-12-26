# shard/engine

The engine-capability shard: what an engine runs on and what wraps it —
intent analysis and recovery, synthesis,
hooks, compaction, model routing, the resource index, the system prompt —
AND the kernel it dragged in (`store`, `registry`, `providers`, `config`,
`noclobber`), which live here rather than in zh because they need
third-party imports (fsnotify, go-keyring, x/sys, yaml.v3, uuid, modernc
sqlite) and zh is stdlib-only by constitution (04's precedent, applied by
05 after a reviewer P1). The product imports them through this shard
(rule 6.3 permits it). Its own Go module (`zbot/shard/engine`),
standalone (`CGO_ENABLED=1 GOWORK=off`).

## Boundary (rule 6.2, enforced)

Imports `zbot/zh/...` and itself — never another shard, never an engine
(`zbot/engine/…`; the engine left for `engines/eino` in 18), never the
product (`agent-jk/`). The gate runs `go vet` + a `go list -deps -test` closure
check for every shard in `ENFORCED_SHARDS`; this shard is on that list.

What that forces, in practice:

- **Tools come in through `domain.Provider`.** The engine never names a
  builtin or an MCP tool's Go type. It recognises two engine-owned names
  (`karta_fetch_url` = its own `retrieval.Retrieval`, the `karta_*` goal
  tools it defines) and treats everything else as opaque.
- **Memory comes in through `domain.MemoryStore`.** Intent/recovery/index
  hold the contract; the memory shard implements it.
- **Wards come in through `domain.WardHost`, asked by NAME.** The product
  owns the vault; the engine never computes a vault path
  (`LocalOnlyWard(name)` / `LocalOnlyTemplate(arch)` /
  `OrchestratorModel(name)`), never names the product's tool types, and
  reads only `WardView{Name}`. A ward read is recognised by IDENTITY
  against the plane captured once per inventory build (`runInput.wardTools`)
  — never by name, so a forged tool called "read" is not stamped with the
  ward's identity (`ward_read_origin_test`). The "wards" slot is OPTIONAL:
  with no `WardProvider` bound, a goal run completes, no ward tool is
  offered, the intent prompt omits its ward step, the exported guards
  (`WithWardSourceIdentity`/`Commit`) behave like the product host's nil
  branch, and an unhosted source history re-authorizes without a host
  (`TestAnyCombinationWards`, `TestPromptOmitsWardStepWithoutWardIndex`,
  `TestWardGuardsWithoutHost`, `TestUnhostedHistorySurvivesProviderUnbinding`).
- **Provenance is the store's.** A native fetch or ward read records its
  source identity (`WardSourceIdentity`) — the UNHOSTED identity when no
  ward is bound — and `store` (this shard) validates the shape.
  `WardSourceIdentity.IsUnhosted()` is epoch-insensitive, like the store's
  own classifier: the store does not persist Epoch.

**Harness entry points (deadcode allowlist, by name).** 07 kept 05's
promise: the ten names recorded then (`BindRoutingModel`,
`ResolvedCloudModel`, `RestoreCatalog` + `LoadEntry`/`OnSet`,
`NewMemoryGuard`, `NewWardGuard`, `WardOrchestratorModel`, `KnownMCP`,
`IsUnknown`) are reachable from `daemon/cmd/zbotd`; 08 made
`modelrouting.NewWardGuard` (the chat plane's ward-tool guard) reachable
through the product's chat ward plane. Measured from the workspace root
since 10, the tree's unreachable names are exactly **one**: the `.Def`
method that satisfies `domain.Tool` by delegation (`readFileTool.Def`, in
`engines/eino/contextbudget.go` since 18 — the record lives with it, in
`engines/eino/AGENTS.md`) — deadcode cannot see dispatch — and that is
the whole allowlist (`scripts/hygiene-gates.sh`, which also fails if the
line ever stops appearing). A name nothing calls and no root will call is deleted, never
listed (05 deleted `CompactTrigger` that way).

## Layout

| package | responsibility |
|---|---|
| ~~`eino`~~ | moved to `engines/eino` (18): an engine is not a capability; no shard imports an engine (rules 6.2/6.6). The adapter — ADK + legacy loops, tool seam (PreToolUse → call → row → PostToolUse), approved-projection persistence, delegation + handoff, history policy and re-authorization, ward bridge |
| `intent`, `synthesis`, `hooks`, `compaction`, `sysprompt` | the engine's own capabilities |
| `modelrouting` | cloud/local/ward policy over `providers` + `registry` |
| `modelsdev` | WHAT A MODEL IS: the pinned models.dev snapshot (stdlib-only) — its trimmed bundle and generator, a configured provider's binding to catalog vendors, lookup (bound / cross / unknown), the one explicit refresh and its cache |
| `resourceindex` | mirrors skills/agents/MCP into the memory store for recall |
| `store` | SQLite: sessions, messages, events, approved-source provenance — the Timeline Tree's spine (the largest kernel package; every approved-projection path names it) |
| `registry`, `providers`, `config`, `noclobber` | the config registry (fsnotify + yaml), the provider store + keyring, the seed prompts/config schema, no-clobber file writes (x/sys) |
| `retrieval` | `karta_fetch_url`: bounded GET + per-session `SourceIndex` |
| `intentpiece`, `recoverypiece` | `zh/compose` pieces that mount the above; they consume the engine through the `domain.AgentEngine` slot and name no engine (the engine's own piece lives at `engines/eino/piece`) |
| `seams` | cross-piece contract tests + the `contracttest` suite |
| `wardtest`, `memtest` | reference fakes for `WardProvider`/`MemoryStore` — non-test `.go` because other packages' tests import them |

## Verification

`cd shards/engine && CGO_ENABLED=1 GOWORK=off go vet ./... && go test -race -count=1 ./...`
(cgo: SQLite). The full `-race` suite is a few minutes; the store's tests
dominate. The engine's own suite is `task test:engines` (`engines/eino`).
`boundary_test.go` (package `engine_test`) walks the full `-test` closure
standalone — the same check as the gate, inside `task test:shards`.

**Rosters and prompts derive from the capability registry (15).** With
`SetCapabilities`, the engine's inventory (`engines/eino`) has as its base the registry's research
plane — minus plane-owned capabilities, whose tools the run's own host
supplies (the ward seam; 15's review: the declaration's throwaway tools
once shadowed the guarded plane) — and the MCP capability arrives through
it, live (the separate MCP seam then feeds only MCPToolNames and the
admission). Every run's prompt gets the roster it actually offers:
`prepareRun` makes sure the marker is there (an agent body gets it
appended — children too), each ADK step renders it from plane + extras +
the skill tool right before the tool node, and the legacy loop renders it
where it knows its tools. The roster is rendered per step; the inventory
is re-derived per call, so a mid-run ward entry or MCP death can leave a
step's system message naming a tool the next call no longer offers — the
roster is a snapshot, the offer is live. Tests construct the adapter
without a registry and use the pre-registry path.
