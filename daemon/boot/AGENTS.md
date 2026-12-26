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
recipe wires every ward seam — the engine's session hosts, the
server's vault (the ward routes mount), the goal runs' research purpose,
the chat plane's sticky host + guarded ward tools (`NewWardGuard`) +
ward events on the Timeline + the active-ward section, the leave/delete
routes' droppers (30), and the staged-deletion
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
restart. `server.connector_address` enables the separate loopback worker
listener for registration and event dispatch. Boot stops dispatcher intake before closing its ledger. Control-plane registry
is a compose piece mounted through `mount.go` (the
mount list — the daemon's one front door): `shards/engine/registrypiece` loads
config/{prompts,skills,hooks,mcps} and ~/.zbot/agents, starts the
hot-reload watcher, and publishes the live registry on a typed slot;
`boot.go` reads it through that slot and every downstream consumer is
unchanged. Shutdown unmounts in reverse order (the watcher closes there).
Settings MCP/skill management mutates through the registry's write paths,
and the MCP connection probe is wired to `mcpprobe.GoSDKProber`.

Memory (`shards/memory/memorypiece`) is a piece on the same plate; the engine
(`engines/einohand`) is constructed directly on the seam slot (30 — no
piece: nothing to withdraw at shutdown). `mount.go` also owns the three process-level
facts a piece must not (because it cannot undo them): `alaya.SetExtensionDir`
(the LadybugDB extension directory, a package global), `alaya.DataDir` (the
one-time rename — the ONLY sanctioned resolver) and the `--seed-memory`
fresh-home check. Two steps of the recipe live in their own files so
`boot.go` stays the story: `alaya_maintenance.go` (the memory store's
once-per-boot reconciliations — realm backfill, mention counts, index
prune) and `registry_watch.go` (the resource index and the MCP executor's
live tools follow every registry change; returns the stop the recipe
defers). `ward_migration.go` also compiles each ward's default (else only)
agent's definition into its `.zbot/SYSTEM_INSTRUCTIONS.md` — at boot and
on every agent change, so an edit in `~/.zbot/agents` reaches the ward;
never over an operator's own ward rules (`compileWardInstructions`,
`wardInstructionOwners`). The engine's wiring stays in `boot.go` and
`engine_einohand.go` (wiring belongs to the root); the engine has no
piece (30). Further capabilities become pieces under their shard and
get one line in `mount.go`. `version` is stamped via `-ldflags "-X zbot/daemon/boot.version=..."` (no Taskfile task does yet).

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
The distiller worker is kept (`worker.Run`), not thrown away: the health
and re-queue routes read its last pass and wake it through
`distillAdmin` (`distill_admin.go`, A4 — alaya's markers with their
reasons, the worker, and the store's "does this transcript still exist"
in one place), bound with `SetDistillationAdmin`. Its session source
(`distillsource.go`) takes the distiller's terminal-marker skip so a
burst of sessions cannot push an unprocessed one out of the window (A5),
and derives each session's realm from its ward (`Session.Realm`, R1).

Realms (R1): once both stores are open, `alayaSys.BackfillRealms` assigns
every pre-realm memory row — the root alone may read both stores, so it
answers "which ward did this session belong to" through
`db.SessionWard`; a gone session's rows become `legacy` (logged with the
counts). The root run's recall (`alayaRecallFn`) takes the run's WARD and
reads `domain.ScopesForWard` — the user's model, the shared knowledge and
its own ward's; the browse reader forces `operator`. The root recall passes
the same scope to `sysprompt.PrepareRecall` and budgets 6,000 bytes for
escaped evidence and omission notices. Quick Chat keeps its own allowance.

## Agent tool plane

Not composed here any more (15 — see the paragraph at the end of this file): the pieces publish capabilities into the plate's registry and the planes derive their rosters from it. Before 15, `main.go` composed the tool surface with `tools.Multi(tools.BuiltinProvider{}, alayaSys.ToolProvider(...))` — the builtins (clock, echo) plus the seven alaya memory/knowledge tools — and passes it to both the chat service and the engine. Duplicate tool names panic at composition (startup), never mid-run.

## Session model wiring (researchpath.go)

`researchpath.go` holds the add-chat-modes wiring: the ward binder
(every engine ward enter updates the session row), the research path
(research sessions run the wrapped engine pipeline in their own
transcript, completing as units), and the lean-chat composition — the
`quick_chat` kind (27; alaya recall inside it as `<context>`; see
**Prompt kinds (27)** at the end). Quick chat is
lean (no intent pipeline, no delegation) but carries the WARD plane —
`chatplane.go` mounts `ward_use/ward_create/read/write/list/shell` +
the live MCP tools on one sticky host for the default session, composes
`## Active Ward` after the persona when hosted, and emits
`ward_entered`/`ward_created` (attempted-durable-first) for that
session. Research sessions run the engine's own sticky hosts.

## Goal-run wiring (intentwiring.go)

`intentRecipe` builds the wrapped engine every goal run uses (the compose
piece `intentpiece` holds it): the research kind's inputs — the skills
rows (34), the MCP lines (36), the recall (alaya's fused recall, minus
resource records; graph-lane hits double as knowledge) — the run's model
rules (`WardLocalOnly`, `ModelIsLocal`, `BindRoutingModel`, the ward's
orchestrator model), the engine's default step budget told to the model
(`kit.defaultSteps` = einohand's `DefaultMaxSteps`), the session titled
from its goal's first line, and the research-purpose seams
(`PrepareResearchIntent`, `AbortResearchStart`). **38b: the pre-run
analyst's machinery left** — no analyzer, no decision call, no
`analysis_*` event, no settings file; a run starts on its first model
call and the model picks its own ward, plan and tools (28/30).
`catalog.go` restores/persists the model catalog (ids + context
windows). The wrapper is ALWAYS installed; the ward orchestrator model
still applies.
  `wireCatalogFacts` installs the store's enricher on the catalog (the
  snapshot's facts ride every catalog read; nothing routes on them), and
  `catalogBindingWarnings` reports a `catalog:` declaration that names
  no catalog vendor — a warning, never an error.
  `watchAgentEffort` (analyst.go — the effort seam that stays) does the
  same for an agent's `reasoning_effort` its pinned model does not list
  — at mount and on every agent entry change, each warning once. Both
  warnings are LOG LINES (the daemon's log), like every other load
  warning here; nothing else surfaces them. `reportCatalogBindings` and
  the effort report run again when the active snapshot changes
  (`Store.SetOnSnapshotChange`), and `Store.CatalogError()` is logged at
  mount so a broken pin is never silent. `modelEffortLevels` is the seam
  into the snapshot (bound matches only). The catalog's HTTP client is
  the store's own (`providers.NewCatalogClient`), swapped by the boot
  traffic test before any store exists.

## Tests

Wiring only, but tested where it has logic of its own: the donor's five
helper tests (07) and the MCP-wiring test (07's review: the engine offers
the executor's tools; Shutdown offs the tools piece — against a real
stdio MCP server). Every behavior it composes lives in and is tested
under the shards + daemon. If logic ever grows here (argument parsing
beyond flags, startup heuristics), move it to a package and test it there.

**The root mounts pieces, not tool lists (15).** Every piece that provides
tools publishes a `domain.Capability` — its provider and its planes (the
model-facing text fields left in 38d) — into the plate's capability registry at its mount: the
tools piece (builtins, the live MCP roster), the memory piece (memory,
knowledge), and the product's ward host through the `CapabilityPublisher`
relay. The planes derive from it: the engine's research inventory reads
`ProviderFor(research)`; the chat exchange reads the chat plane the same
way (the ward tools bound to its sticky host, the guards applied as
today). `boot.go` names no tool provider. No roster section is rendered
(the model is told what it has by the tool definitions themselves; the
roster went with the eino engine — 30/31); agent-named runs and
delegation are follow-up work.

## One engine (30): einohand, wired in `engine_einohand.go`

`boot.go`, `mount.go`, `researchpath.go`, `intentwiring.go`, `catalog.go`
and `engine_mount.go` speak the seam — `domain.AgentEngine` on the
plate's engine slot — and the `engineKit` (catalog and budget always;
the session hosts — `ensureWard`, and the two droppers that answer
`LeaveWard`/`DeleteWard` (30: the routes answered 204/503 without an
engine behind them since 20) — the chat tool hook, the default step
budget and the run-directory policy). `engine_einohand.go` constructs
`einohand.New` (the one place the concrete type is named), publishes it on
the slot from the root scope, and fills the kit. No build tags, no
second wiring file: the eino engine and its `!einohand` wiring (session
state, eviction, evidence review, the recovery piece) were deleted in 30.
**Session hosts (20, `wardhosts.go`):** one sticky ward host per session
over the product's ward provider, created lazily with the run-directory
policy (`~/.zbot/runs/<session>`); an enter binds the session row and
emits `ward_entered`/`ward_created` durable-first; `ensureWard` re-enters
the bound ward at run start; a run's capabilities are the research
plane's plus the host's tools (the shell, the ward tools and the ward
index `wards` — the model picks its own ward) through `ToolsForSession`;
`ward_use`/`ward_create` carry the local-only policy (`Deps.WardHost` →
the shared guard). The `__karta` client mode (`daemon/kartaclient`,
routed before the flags; the `karta` binary beside the product is the
client) is the run bridge's transport: a script's `karta` call dials the
engine's socket and exits with the reply's code (`--json -` and
`--json @file` resolved there); a session's ward is hosted by its
session host (20 — bound on enter, re-entered at the next run); a
session leaving its ward drops it from its host; deleting a ward
evicts every host sitting in it; the research kind's
`skills.injection` and
`intent_analysis:` are retired (skills arrive as index rows, 34; no
analyst, 38b) — a config that still names them, or `engine:`/`engine_loop:`,
hears it once (`RetiredConfigKeys`, `retiredkeys.go`; an old home's
`agents/intent-analyst.md` likewise), and an
unresolvable input budget fails runs closed (a one-byte ceiling, said
once).

Builds: `task build:agent-jk` (the product, einohand + the `karta`
client beside it — the build task checks the binary's strings) and
`build:daemon`. The oracle: `test:daemon` / `lint:daemon`; the
gate (rule 6.4) checks the daemon's closure carries `zbot/engine/einohand`
and never `zbot/engine/eino`; `test:conformance:product` drives the suite
against the product, including `research.one-schema-run` (a scripted
loopback model sees exactly the detected shell tool definitions). Never a runtime switch.

## The chat plane's shell tools (24)

`engineKit.chatTools` replaces the chat exchange's typed tools:
`wireChatToolPlane` computes the guarded set and hands it to the kit —
`einohand.NewCommandTools` over that set, so Quick Chat reaches the same
guarded capabilities as `karta …` verbs through the detected shell tools. The
guards apply as inner tools; the prompt carries no `<roster>` section
(the roster input and its marker went with eino).

## Prompt kinds (27)

`config/prompts/kinds/<kind>.yaml` — one YAML array per prompt kind, each
entry `key: value` rendered as `<key>…</key>` (`shards/engine/sysprompt`).
Boot validates the kinds once (a broken install never starts) and builds
one `Renderer`; no input is pre-supplied. An engine-prefixed key is a
boot failure (31: the kinds' migration carries the shipped ones first).
Research runs render the `research` kind in the intent wrapper
(`RenderResearch`: dynamic sections only for agent-named runs); Quick Chat
renders `quick_chat` as its ONE system message, the recall inside it as
`<context>` (`wireLeanChat`). The analyst's `intent_analysis` kind is no longer rendered (38b) or seeded (38d). A
non-default retired `system_prompt:` key is translated once by bootstrap
and then noticed at boot.

**Continue reaches the engine (33).** `SetEngineExtender` is the wrapper's `ExtendSteps` — the model decides at the step bound (a tool-free checkpoint), and a person's grant through `POST /api/sessions/{id}/continue` extends the bound before it is judged.

## The skill index (34)

`skillindex.go`: `writeSkillIndex` writes `~/.zbot/data/indexes/skills.json` once at boot — the user's skills and every ward's (`.agents/skills`, entered by nobody: the provider's `WardLocator` seam names the directory, never the vault root in boot's hands), a user skill shadowing a ward skill of the same name (marked, named once in the log). `skillRowsFor` is the wrapper's `SkillRows` and the engine's `SkillsForSession` (`karta skill list`, `karta skill search`): the user's plus the session's active ward's, read fresh per run through the kit's `activeWardView` (read per run: the engine fills it after the closure is built).

**The semantic fields survive a rescan, and reach every run (35).** `writeSkillIndex` reads the previous index first and `registry.CarrySemantic` copies `semantic_meaning`/`usecases` where source, location and content hash match (the shadowed entries too; a broken previous index is logged once); `skillRowsFor` overlays the same carry on every path it returns — a ward session's or a plain one's — so `karta skill search` ranks by what 35b's writer wrote; an edited skill starts empty.

**The semantic fields are written in the background (35b).** `skillsemantic.go` builds the registry's `SemanticWriter`: `Pick` reads `modelrouting.CheapestConfigured` per drain (the catalog is filled by `mountEngine` after the writer is built), `Ask` places one `providers.ChatClient` completion with the credential resolved per call. `boot.go` starts a drain once `mountEngine` has restored the catalog (the pick reads it) and hands the writer to `skillRowsFor`, whose rows call `Ensure` — a skill installed later is described by the next drain, never on a request's path.

**The MCP lines (36).** `mcpsection.go`: `mcpServerLines(snapshot, caps)` — the configured, enabled servers in name order, each with its `description:` or a summary of the tools the research plane's `mcp` capability offers under it (`mcpToolSummary`), else `no tools listed for this run`. `intentRecipe` hands it to the wrapper as `MCPServers` (read per run); `intentDeps.caps` carries the plate's registry. Quick Chat is unchanged — it offers MCP tools as native tool definitions.

**The context policies (37).** `contextpolicy.go`: `contextPoliciesFor(cfg.Compaction, compaction.KnownPolicies(), logf)` is the mapping handed to the engine as `Deps.ContextPolicyFor` through `engineMountInputs.contextPolicies` — the standard policy (`compaction.One` since 39) for every model, a model mapped only when `compaction.freehand_models` names a policy that exists.

**Delegation's record on a restart (40b).** `delegationrecover.go`: `closeDelegationRecords` runs right after the bus exists — the orphan sweep has just closed the previous lifetime's executions; each delegated child among them gets one `delegation_completed` (status `interrupted`), appended then published, nested under its start, once.

**Delegation's hold (40a).** `engineMountInputs.delegation` carries `cfg.Delegation` (`delegation.max_depth`, `max_parallel_children`); `engine_einohand.go` hands it to the engine as `einohand.Delegation` — above 0 a research root may start children through `karta delegate …`, at an explicit 0 (the operator turning it off) the verb is refused and unlisted — only an absent key carries the default of 1 (`config.rawKey` keeps the two apart).

**One context policy on both planes (39).** `chatpolicy.go`: `wireChatContextPolicy` installs the chat's policy (`chat.ClearingPolicy`) and its ceiling (the kit's budget, read per send; unresolvable = nothing cleared); the engine's comes through its `ContextPolicyFor` seam, `compaction.One` the default.

Connector operator management can open an existing connector ledger while its worker port is off. The recovery loop reconciles known outcomes and cutoffs while fresh connector admissions remain queued.

Daemon boot obtains an exclusive home lock before bootstrap or orphan reconciliation. The private managed connector supervisor entrypoint handles worker lifetime ownership independently of the ordinary product startup.

- Model accounts: under the exclusive daemon home lock, open the registration
  manifest and reconcile pending keyring cleanup before initializing providers.
  Durable account names reserve provider identities even while sign-in is fenced.

- ChatGPT runtime: chatgpt.go binds the recovered account store to the
  existing model catalog and provider namespace, instantiates the host
  authorization service, and wires the local-operator API. Startup never
  opens an authorization browser or refreshes an account.

Boot indexes shared skills and reads the active shared root afresh for run discovery. The shared source is the fallback beneath managed and active ward skills and is excluded from semantic enrichment.

On Windows, the desktop-launched daemon watches its private inherited stdin pipe for EOF and cancels the root context for graceful shutdown. Other launches continue to use the ordinary signal and admin API paths.
