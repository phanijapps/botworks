# Karta

A local-first agent workspace. A daemon owns `~/.zbot/` (SQLite sessions
with the Timeline Tree, the LadybugDB memory + knowledge graph, the config
tree) and exposes one HTTP/SSE contract; every client — the embedded web
UI, the terminal client — talks to it through the generated client and
nothing else. Nothing leaves the device.

## The tree

One tree, four kinds of unit plus the product (the repository constitution
is [`AGENTS.md`](AGENTS.md); the ratified layout is
[`docs/architecture/goal-repository-layout.md](docs/architecture/goal-repository-layout.md)):

| path | module | what it is |
|---|---|---|
| `zh/` | `zbot/zh` | the harness: `compose` (the plate), `domain` (pure contracts), `eventbus`, `progress`. Stdlib-only by constitution. |
| `shards/tools`, `shards/memory`, `shards/engine` | `zbot/shard/*` | capabilities, each its own module: builtins + MCP executor; alaya (memory + graph) + distiller; the (engine's) Eino engine adapter and the kernel (store, registry, providers, config). A package that needs a third-party import lives in the shard that names it. |
| `engines/eino` | `zbot/engine/eino` | the engine — not a capability: the CloudWeGo Eino adapter behind the `domain.AgentEngine` seam, its own module; only engines import Eino (18) |
| `daemon/` | `zbot/daemon` | the composer above zh + shards + engines: the contract's handlers (`server/`), chat, scheduler, skill hub, UI preferences, ward deletion, the generated client (`apiclient/`), the conformance suite, and `boot/` — the one recipe both binaries run. |
| `agent-jk/` | `zbot/agent-jk` | the product: wards (documented knowledge the user owns, in `~/Documents/wards`), ward tools, the Svelte 5 web UI (`ui/`, embedded), the terminal client (`cmd/zbot`). Nothing imports it. |
| `contracts/openapi.yaml` | — | the single source of truth for the HTTP/SSE API; `task codegen` regenerates the Go server types and every client from it. |

## Run it

Prerequisites: Go 1.26+, [Task](https://taskfile.dev/installation/),
golangci-lint v2, Node.js 22.12+ and pnpm 9.15.9 for the UI (Vite 8 —
Rolldown — builds it), and, on
Linux, the window's webkit stack (`libgtk-3-dev`, `libwebkit2gtk-4.1-dev` —
`task verify` lints and builds the GUI code with `-tags gtk3`) and a C
compiler; `Xvfb` if you want `task verify` to also drive the window's real
engine (the parity test skips, saying so, without it); plus a few free inotify instances: the engine shard's hot-reload tests
open a handful of watchers, and a desktop that keeps chrome, an IDE and a
chat app open can leave fewer than that of the kernel's default 128
(`couldn't initialize inotify: too many open files`). The standard fix is
`sudo sysctl fs.inotify.max_user_instances=512` (make it persistent in
`/etc/sysctl.d/` if your desktop needs it daily). Then, once:

```sh
task setup:alaya      # once per machine, needs the network: the LadybugDB driver
                      # (pinned checkout) + its engine library + the fts/vector
                      # extensions into gitignored third_party/ (and ~/.lbdb),
                      # then the ONNX runtime + embedding model under ~/.zbot.
                      # Re-run it after upgrading the memory shard's deps (a new
                      # onnxruntime binding needs a new runtime; a test says so)
task build:agent-jk   # builds the UI and embeds it → agent-jk/bin/agent-jk
./agent-jk/bin/agent-jk -home ~/.zbot
```

Or as a window — the same product, launched for you:

```sh
task build:desktop     # karta (Wails v3.1.0, -tags gtk3 on Linux) beside the product
./desktop/bin/karta    # opens maximized: "Starting Karta" until the product answers, then the UI; closing the window stops the product
```

Open http://127.0.0.1:8787/. The product binds the ward vault
(`wards.vault_root` in `config.yaml`, else `~/Documents/wards`) and serves
its UI from the daemon. Two more binaries come from the same recipe:

- `task build:daemon` → `daemon/bin/zbotd` — the headless daemon, no ward
  vault (ward routes are simply absent, 404).
- `task build:cli` → `agent-jk/bin/zbot` — the terminal client, talking to
  either daemon over the contract (`zbot daemon start --home ~/.zbot --daemon
  <path>`; see [`docs/development/cli.md](docs/development/cli.md)).

All take `-home <dir>`. The first run bootstraps `~/.zbot/` and the vault.

## Verify the repository

```sh
cd agent-jk/ui && pnpm exec playwright install chromium && cd ../..
task verify
```

`task verify` runs the engineering gates (`scripts/gates.sh`), codegen with
a drift check, lint, every module's tests with `-race` (including the real
LadybugDB driver suite), the UI checks and build, all three binaries, both
conformance runs (each binary is built fresh and driven through the
generated client), and the hygiene ratchet. Package installation and code
generation need the network once; nothing else does. See
[`docs/development/go-rules.md`](docs/development/go-rules.md) for the
rules and what enforces each.

## Repository guide

- [Product context](docs/product/product-context.md): vision, concepts, and current delivery status.
- [Founding architecture](docs/architecture/architecture-brief.md): daemon/client boundaries and locked stack.
- [Goal layout](docs/architecture/goal-repository-layout.md) and [the slice plan](docs/architecture/research-zh-shards.md): why the tree is shaped this way.
- [Go engineering rules](docs/development/go-rules.md); [CLI](docs/development/cli.md); [UI preferences contract](docs/development/ui-preferences.md).
- `openspec/specs/`: the behavior specs; `openspec/changes/`: active and archived changes (01–10 built this tree).
- `AGENTS.md`: repository constitution; each Go package has its own short `AGENTS.md`.

Karta is the user-facing product name. Internal `zbot` identifiers, daemon
and CLI names, and the `~/.zbot/` storage layout are retained for
compatibility.
