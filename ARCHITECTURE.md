# Architecture

This is the map of Karta’s current runtime and repository boundaries.

```text
Browser SPA · zbot CLI · Wails window
           │ local HTTP / SSE (generated bindings)
           ▼
daemon/boot → daemon/server → daemon services + domain.AgentEngine
           │                       │                   │
           │                       │                   └─ engines/einohand
           │                       │                       (run loop, bash, karta verbs)
           │                       └─ runtime store → SQLite (conversations + Timeline)
           └─ mounts domain capabilities ┬─ tools / MCP
                                         └─ Alaya → LadybugDB
```

The product binary in [`agent-jk/`](agent-jk/) binds the ward vault and embeds
its SPA; the headless [`zbotd`](daemon/cmd/zbotd/) invokes the shared
[`boot.Run`](daemon/boot/boot.go) recipe without those product bindings. Wails
launches the product as a sidecar and opens the UI it serves; it does not host
another agent runtime. [`contracts/openapi.yaml`](contracts/openapi.yaml) is the
HTTP/SSE contract.

## Dependency boundaries

These are allowances for **project imports**; see the full rules and enforcement
in [Engineering Rules](docs/ENGINEERING_RULES.md). The first five rows are the
server/product layers; the desktop is a separate client-only module.

| Unit | Responsibility and allowed dependency direction |
| --- | --- |
| [`zh/`](zh/) | Stdlib-only harness: `compose`, `domain`, `eventbus`, `progress`. No other project module. |
| [`shards/`](shards/) | Tools/MCP and memory/Alaya, separate modules. A shard can use `zh` and itself, never another shard or the engine. |
| [`engines/einohand/`](engines/einohand/) | Sole agent engine; may use `zh` and shards, never daemon or product. Only the engine imports Eino directly; `lib/` does not. |
| [`daemon/`](daemon/) | Composition, transport and services. May use `zh`, shards and engine, never product or desktop. |
| [`agent-jk/`](agent-jk/) | Product, wards, ward tools, embedded UI, `cmd/zbot` client and `cmd/karta` run-bridge client. May depend down the stack, never on desktop. |
| [`desktop/`](desktop/) | Desktop process manager and Wails window. The only other project package in its closure is `daemon/apiclient`. |

The engine root prepares and drives runs, budgets model work, handles steering,
and dispatches model-visible `bash` calls. [`bashtool`](engines/einohand/bashtool/)
defines that schema; [`agents`](engines/einohand/agents/),
[`delegation`](engines/einohand/delegation/), [`skills`](engines/einohand/skills/) and
[`mcp`](engines/einohand/mcp/) organize run commands. The
[`compaction` bridge](engines/einohand/compaction/) connects Eino to the policy in
[`lib/compaction`](engines/einohand/lib/compaction/).
[`lib/`](engines/einohand/lib/) contains framework-free runtime packages for
storage, configuration, registry, provider/model routing, prompts, hooks,
resource indexing and shared seams. There is no `shards/engine` module.

## Sessions and local state

A session is a conversation (`chat` or `research`, with an optional ward).
Its executions can have parent/child relationships; messages have a
per-session sequence, and Timeline events carry execution and parent IDs where
applicable. The [session event endpoint](daemon/server/events_handlers.go)
subscribes to live events before replaying durable ones, sends a `replay_done`
boundary, then streams the live tail. The [schema inventory](docs/generated/db-schema.md)
is generated from a fresh SQLite store.

| Path under `~/.zbot/` | Contents |
| --- | --- |
| `data/zbot.db` | Sessions, executions, messages, compactions, durable Timeline and supporting records |
| `data/alaya/` | One LadybugDB containing memory records and the knowledge graph |
| `agents/`, `skills/`, `hooks/` | User-owned control-plane files |
| `config/` | Prompt kinds, providers, MCPs, schedules, daemon-owned UI preferences |
| `runs/<session>/` | Disposable run workspace and bridge state |

The ward vault is user data outside the Karta home; provider credential values
live in the OS keyring. See [Security](SECURITY.md) for the trust boundary.
