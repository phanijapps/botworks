---
id: docs.architecture.solution
title: The solution
type: narrative
area: architecture
status: active
summary: What Botworks is, the parts it is made of, and how they fit — the repository as a set of units with one-way boundaries, one engine behind a seam, and a daemon that composes.
tags: [architecture, product]
updated: 2026-12-23
---
# The solution

Botworks is a **local-first workspace for asking an agent, running a goal, and seeing what happened** ([product](../product/product.md)). Technically it is a daemon that owns conversations, memory and runs; agents that work over the daemon's capabilities; and clients — an embedded web UI, a desktop window, a terminal — that reach it only through one contract.

```
Browser SPA · zbot CLI · Wails window
           │ local HTTP / SSE (generated bindings)
           ▼
daemon/boot → daemon/server → daemon services + domain.AgentEngine
           │                       │                   │
           │                       │                   └─ engines/einohand (the run loop)
           │                       └─ runtime store → SQLite (conversations + Timeline)
           └─ mounts capabilities ┬─ tools / MCP
                                  └─ Alaya → LadybugDB (memory + knowledge graph)
```

## The units

The repository is **five kinds of unit**, each with what it may import:

| Unit | Made of | May import |
|---|---|---|
| `zh/` | the harness: `compose`, `domain`, `eventbus`, `progress` — stdlib only | the standard library, within zh |
| `shards/` | capabilities: `tools` (builtins + MCP), `memory` (Alaya) | zh, itself, third-party — never an engine |
| `engines/einohand` | the one agent engine: the run loop, the shell tool, `karta` verbs, skills, delegation, compaction | zh, every shard, itself, third-party — the only code that imports Eino |
| `daemon/` | the contract's handlers and the services they name; `boot/`, the composition recipe | zh, shards, engines, third-party — never a product |
| `agent-jk/` | the product: the ward vault, ward tools, the embedded UI, the CLI; `desktop/`, the window | everything below it; nothing imports the product, and the window is a client |

The rules behind that table are one per file under [rules](rules/); [the rules index](../rules-index.md) maps every citation. [The technical architecture](technical.md) is the runtime map; [the layout design](design/repository-layout.md) records why the tree is this shape; the [decisions](decisions/) record the choices that shaped it.

## How the parts talk

- **Contract first.** `contracts/openapi.yaml` is the single source of truth for the HTTP/SSE API; clients are generated from it, and every route is proven against the real binary by the conformance suite.
- **Durable before live.** Every agent step, tool call, hook decision and compaction emits to the event bus, which persists it to the Timeline before it streams over SSE. Silent work is a bug; a live frame is never the history.
- **Boundaries are seams, not imports.** The engine runs hosted sessions against `zh/domain` interfaces; the product's wards are reached through the `WardHost` seam by name; the window reaches the daemon only through the generated client.
- **Advertise only what a run can use.** `karta help` derives its verbs from the run's live tool inventory.

## Local-first storage

Everything persistent lives under `~/.zbot/`: the SQLite database for conversations (`data/zbot.db`), the one LadybugDB for memory and the knowledge graph (`data/alaya/`), the configuration tree (`agents/`, `skills/`, `hooks/`, `config/`), disposable run directories (`runs/<session>/`). Two things live outside it by design: provider credentials in the OS keyring, and the **ward vault** — the person's own documented knowledge — in a folder the person chooses. [Security](security.md) has the trust boundary; [privacy](../product/privacy.md) the policy.
