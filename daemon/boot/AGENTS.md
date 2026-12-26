# daemon/boot

THE COMPOSITION RECIPE (07 wrote it as cmd/zbotd; 08 made it a library) —
package `boot`, the one place that names every shard and the daemon
(go-rules 6). The mains are `daemon/cmd/zbotd` and `agent-jk`. Copied whole
from the donor's composition root (zhd): a recipe, not a contract. Two
binaries call it — `daemon/cmd/zbotd` (no wards: `boot.Main(Config{Name:
"zbotd"})`) and `agent-jk` (the vault bound: `Wards: openWards`) — each a
handful of lines. `Config.Wards` is a FACTORY the recipe calls once the
home is resolved and the config is loaded (the vault root is a config
key); nil = every ward seam unbound. `Config.UI` (09) is the product's
embedded SPA — `daemonSrv.MountUI` when set, nil = headless (zbotd). Proven by `task test:conformance`
(daemon) and `task test:conformance:product` (agent-jk): the suite builds
each FRESH and drives it through the generated client.

**Wards (08):** bound iff `Config.Wards` is set. With a provider the
recipe wires every ward seam — the engine's `SetWardProvider`, the
server's vault (the ward routes mount), the intent wrapper's ward index,
the chat plane's sticky host + guarded ward tools (`NewWardGuard`) +
ward events on the Timeline + the active-ward section, restart recovery
(`wardsBound`), session eviction's vault, and the staged-deletion
recovery at startup. Without one (`zbotd`): exactly 07's daemon — the
routes are not mounted (404), nothing else changes.
- **The donor's separate MCP piece.** 03's tools piece mounts MCP
  (`mountTools`); the engine's MCP admission adapts the executor's
  `WithCapabilities(snap.MCPs, …)`; the chat plane's extra tools are the
  executor's MCP tools (no builtins — operator direction), shared-memory
  writes guarded.

**Seams 03/04 left for the composer, closed here:** the tools piece's
`ExecutorSlot` and the memory piece's `StoreSlot` (optional secondary
slots — same object, the contract type — lifecycle unchanged), and a
root-local `mcpSpecsPiece` bridging the registry into the
`map[string]MCPSpec` the tools piece may read without importing the
engine shard (rule 6.2).

## What `Run` does

Wiring only — all behavior lives in the shards + daemon. `Run` resolves the home (`--home` flag > `ZBOT_HOME` > `~/.zbot`),
bootstraps the control plane, strictly loads `config.yaml`, and serves
the contract on `cfg.Server.Address` (loopback is the default and
recommended bind — the daemon is unauthenticated; a wildcard/LAN bind
is an explicit operator choice that adapts the request guard, see
daemon/server/guard.go) with graceful SIGINT/SIGTERM shutdown. Provider
changes: managed files under `config/providers/` (create/edit/delete,
watched) apply immediately; `config.yaml` provider entries apply on
restart. Control-plane registry is a compose piece mounted through `mount.go` (the
mount list — the daemon's one front door): `shards/engine/registrypiece` loads
config/{prompts,skills,hooks,mcps} and ~/.zbot/agents, starts the
hot-reload watcher, and publishes the live registry on a typed slot;
`boot.go` reads it through that slot and every downstream consumer is
unchanged. Shutdown unmounts in reverse order (the watcher closes there).
Settings MCP/skill management mutates through the registry's write paths,
and the MCP connection probe is wired to `mcpprobe.GoSDKProber`.

Memory (`shards/memory/memorypiece`) and the engine (`engines/eino/piece`, the one
code that names the concrete adapter besides this package's assertions) are
pieces on the same plate. `mount.go` also owns the three process-level
facts a piece must not (because it cannot undo them): `alaya.SetExtensionDir`
(the LadybugDB extension directory, a package global), `alaya.DataDir` (the
one-time rename — the ONLY sanctioned resolver) and the `--seed-memory`
fresh-home check. The engine's ordered setter recipe stays in `boot.go`
(wiring belongs to the root) and runs inside the piece's Configure
callback. Further capabilities become pieces under their shard and
get one line in `mount.go`; see `openspec/changes/add-composition-runtime`. `version` is stamped via `-ldflags "-X zbot/daemon/boot.version=..."` (no Taskfile task does yet).

## `--setup` (setup.go)

`zbotd --setup [--home]` is the one-time setup (memory-recall-embeddings
D-MR3): fetch the ONNX runtime (Microsoft's NuGet package, digest-pinned)
and the embedding model (Hugging Face, a digest per file) under the
home, smoke-embed, print paths and sizes, exit. `zbot daemon setup` runs
it as a child; the daemon itself never downloads.

## Memory wiring (main.go)

The memory + knowledge capability (`alaya`) is opened through
`alaya.DataDir(paths.DataDir)` — the ONLY sanctioned resolver of the
database directory: it performs the one-time rename of the most recent
legacy directory (`khosha/`, else `chitta/`) to `alaya/` and never joins
the path by hand. Every legacy directory left next to `alaya/` is logged
by name with its database file's date — never removed, never advised to
be removed ("check which holds your data"). The embedding producer
attaches only when the runtime is installed AND the model artifact is
complete AND a smoke embedding succeeds — otherwise health says `off`
with the contract's reason code (`cold_cache`, `init_failed`,
`no_model`) through `SetMemoryStatus`; the pending count is cached 5 s.

## Agent tool plane

Not composed here any more (15 — see the paragraph at the end of this file): the pieces publish capabilities into the plate's registry and the planes derive their rosters from it. Before 15, `main.go` composed the tool surface with `tools.Multi(tools.BuiltinProvider{}, alayaSys.ToolProvider(...))` — the builtins (clock, echo) plus the seven alaya memory/knowledge tools — and passes it to both the chat service and the engine. Duplicate tool names panic at composition (startup), never mid-run.

## Session model wiring (researchpath.go)

`researchpath.go` holds the add-chat-modes wiring: the ward binder
(every engine ward enter updates the session row), the research path
(research sessions run the wrapped engine pipeline in their own
transcript, completing as units), and the lean-chat composition (persona
without custom sections + alaya recall as ## Context). Quick chat is
lean (no intent pipeline, no delegation) but carries the WARD plane —
`chatplane.go` mounts `ward_use/ward_create/read/write/list/shell` +
the live MCP tools on one sticky host for the default session, composes
`## Active Ward` after the persona when hosted, and emits
`ward_entered`/`ward_created` (attempted-durable-first) for that
session. Research sessions run the engine's own sticky hosts.

## Intent middleware wiring (intentwiring.go)

`wireIntentMiddleware` (intent-analyst-agent S1) builds the wrapped
engine every goal run uses: the intent-analyst agent's decision with
its execution row (`store.CreateAnalysisExecution` / `FinishExecution`),
the durable-first `analysis_*` event emission, the per-run Settings
read (`intent.ReadSettings`), and the model-derived limits seam
(`analysisWindow`: `catalog.ModelOrID` → `providers.ResolveWindow`).
  `wireCatalogFacts` installs the store's enricher on the catalog (the
  snapshot's facts ride every catalog read; nothing routes on them), and
  `catalogBindingWarnings` reports a `catalog:` declaration that names
  no catalog vendor — a warning, never an error.
  `watchAgentEffort` (analyst.go) does the same for an agent's
  `reasoning_effort` its pinned model does not list — at mount and on
  every agent entry change, each warning once. Both warnings are LOG
  LINES (the daemon's log), like every other load warning here; nothing
  else surfaces them. `reportCatalogBindings` and the effort report run
  again when the active snapshot changes (`Store.SetOnSnapshotChange`),
  and `Store.CatalogError()` is logged at mount so a broken pin is never
  silent. `analysisEffortLevels` and `analysisOutputLimit` are the
  analyst's seams into the snapshot (bound matches only). The catalog's
  HTTP client is the store's own (`providers.NewCatalogClient`), swapped
  by the boot traffic test before any store exists.
`catalog.go` restores/persists the model catalog (ids + context
windows) around the wrapper. The wrapper is ALWAYS installed: the
config.yaml kill-switch only disables analysis (`analysis_bypassed`
still fires; the ward orchestrator model still applies).

## Tests

Wiring only, but tested where it has logic of its own: the donor's five
helper tests (07) and the MCP-wiring test (07's review: the engine offers
the executor's tools; Shutdown offs the tools piece — against a real
stdio MCP server). Every behavior it composes lives in and is tested
under the shards + daemon. If logic ever grows here (argument parsing
beyond flags, startup heuristics), move it to a package and test it there.

**The root mounts pieces, not tool lists (15).** Every piece that provides
tools publishes a `domain.Capability` — its provider, its planes, the text
the model reads — into the plate's capability registry at its mount: the
tools piece (builtins, the live MCP roster), the memory piece (memory,
knowledge), and the product's ward host through the `CapabilityPublisher`
relay. The planes derive from it: the engine's research inventory reads
`ProviderFor(research)` and renders its prompt's roster from what it
offered; the chat exchange reads the chat plane the same way (the ward
tools bound to its sticky host, the guards applied as today). `boot.go`
names no tool provider; the prompt seed file (`tools.md`) carries discipline
only — the roster is rendered per exchange. A prompt composed with
`sysprompt.WithToolRoster()` carries the marker a plane fills; one without
it (a child's agent body) is left alone — delegation is follow-up B.

## The engine switch (23): one wiring file per engine, chosen at build time

`boot.go`, `mount.go`, `researchpath.go`, `intentwiring.go`, `catalog.go`
and `engine_mount.go` speak only the seam — `domain.AgentEngine` on the
plate's engine slot — and the `engineKit` (the optional machinery an engine
hands back: catalog and budget always; ward binding, the model-proposal
validator, the MCP executor's adoption, the recovery recipe and the
droppers only where the engine has them). The one place the concrete eino
type is asserted is `recoveryRecipe` (`session_eviction.go`), off the seam
slot. Every line that names an engine's
package lives in files that only that engine's build compiles:

- `engine_eino.go` (`//go:build !einohand`, the default build) and the three
  files tagged with it — `session_state_wiring.go`, `session_eviction.go`,
  `evidence_review.go` — mount eino through its piece with the Configure
  sequence whole and fill the kit.
- `engine_einohand.go` (`//go:build einohand`) constructs `einohand.New`,
  publishes it on the slot from the root scope (no piece: nothing to
  withdraw), and leaves the eino-only members nil; the routes that depend on
  them (evidence review, synthesis retry) answer the contract's
  `unavailable`; a session's ward stays bound while its runs proceed
  unhosted (ward hosting arrives with change 20), ward deletion and
  eviction answer `unavailable`, the intent prompt carries no ward step,
  `engine_loop` and `skills.injection` are ignored, and an unresolvable
  input budget fails runs closed (a one-byte ceiling, said once).

Builds: `task build:agent-jk` / `build:daemon` (eino only) and
`build:agent-jk-hand` / `build:daemon-hand` (`-tags einohand`, no eino code
— the build task checks the binary's strings). The oracle:
`check:daemon-hand` vets, lints and tests the daemon under the tag and
requires the hand build's own engine test; `test:conformance:product-hand`
drives the suite against the hand product, including
`research.one-schema-run` (a scripted loopback model sees exactly one tool
definition). Never a runtime switch; never both engines in one binary.
