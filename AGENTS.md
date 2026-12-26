# Botworks — Repository Constitution

This file is the root constitution for every coding agent working in this
repository: the rules in short, and the map to where each is stated in full.
Scoped constitutions — `agent-jk/ui/AGENTS.md` and a short per-package
`AGENTS.md` under zh/, shards/, daemon/, agent-jk/ — add rules for their
subtrees. Product truth lives in
[`docs/product/product.md`](docs/product/product.md); the founding record in
[`docs/architecture/design/founding-brief.md`](docs/architecture/design/founding-brief.md).

**The rules are stated once, each in its own file under `docs/`.** The
repository cites them by number ("rule 6.2"); every number resolves through
[`docs/rules-index.md`](docs/rules-index.md). Every document carries a
frontmatter — id, type, area, status, summary, tags — indexed in
[`docs/index.md`](docs/index.md); to find anything, run
`node scripts/docs-guide.mjs search <words>`. Before changing an area, read
its narrative: `docs/{product,architecture,development,ux,testing,release}/`.

## Product Identity

The current display brand is **Botworks**, generated from [the brand manifest](branding/brand.json). Use the generated name and presentation assets in user-facing code. See [the rebrand workflow](branding/README.md). Existing `zbot` code identifiers, daemon/CLI names,
`zbot-reviewer`, and `~/.zbot/` storage paths remain unchanged for compatibility;
the rebrand does not authorize an API or data migration.

## Global Rules

1. **Local-first storage.** Everything the daemon persists lives under its
   home, `~/.zbot/`: the session database (`data/zbot.db`), the memory
   records and the knowledge graph (`data/alaya/`), the configuration tree
   (`agents`, `skills`, `hooks`, `config/{prompts,mcps,providers,schedules}`),
   the per-session run directories (`runs/`), the daemon-owned UI
   preferences (`ui/`) and the derived indexes and caches. Eight exceptions
   are bounded one by one in
   [local-first storage](docs/architecture/local-first-storage.md): (a)
   credentials and tokens live only in the platform keyring; (b) the **ward
   vault** lives outside the home, and only the daemon writes it, on the
   operator's confirmation; (c) the model-metadata catalog refresh is one
   explicit operator request; (d) connector package import; (e) local speech
   models; (f) published artifacts; (g) the ChatGPT plan provider; (h) shared
   Agent Skills. Each says what may leave the device, and when.
2. **Contract-first API.** `contracts/openapi.yaml` is the single source of
   truth for the daemon HTTP/SSE API. Endpoint changes update the contract
   first, then regenerate clients (`task codegen`), then implement handlers.
   No handler-first changes, no hand-rolled client bindings.
3. **Channel-agnostic core.** No package under `zh/` or `shards/` may import
   UI, CLI, Wails, or messaging-plugin code. Clients (`agent-jk/ui/`,
   `desktop/`, `cmd/zbot`) consume the daemon over the contract; core packages
   never know them.
4. **Eventbus emission.** Every agent step, delegation, tool call, hook
   decision, and compaction event emits to `zh/eventbus` so it persists to
   the Timeline Tree and streams to all clients via SSE. Silent work is a
   bug.

## Repository Map

The tree IS the shape below — `zh/` (harness), `shards/` (capabilities),
`agent-jk/` (product, UI embedded) — one tree since 10; the donor was deleted
when both binaries passed the conformance suite. No donor tree, and no
top-level `internal/` (a package tree's own Go `internal/` is fine): the
hygiene ratchet enforces both. The annotated tree, the paragraphs behind
these boundaries and the full table of units are in
[boundaries](docs/architecture/boundaries.md); the ratified target is the
[repository layout](docs/architecture/design/repository-layout.md).

```
contracts/openapi.yaml   # the API's single source of truth (rule 2)
zh/                      # THE HARNESS — module zbot/zh: compose · domain · eventbus · progress. Stdlib only; knows no product, no shard.
shards/                  # CAPABILITIES — tools (builtins + the MCP executor), memory (alaya, the distiller, textutil/typeref). Each its own module: zh + itself + third-party.
engines/einohand/        # THE ENGINE — the only code that imports Eino (rule 5.1): bashtool · agents · delegation · skills · mcp · compaction · lib/ (Eino-free runtime libraries).
daemon/                  # THE DAEMON — the contract's HTTP/SSE handlers, the services they name, boot/ (the composition recipe), apiclient, apiconformance, cmd/zbotd.
agent-jk/                # THE PRODUCT — wards/ (the vault), wardtools/, ui/ (the Svelte SPA, embedded), cmd/zbot/ (the terminal client), and a ~12-line main.
desktop/                 # THE WINDOW — a Wails v3.1.0 webview; sidecar/ (the process manager) is the substance, main.go is thin.
docs/                    # THE DOCUMENTATION — one file per rule, a narrative per area, ADRs, the index; openspec/ sits beside it.
scripts/gates.sh         # the engineering gates (rules 5.x, 6.x); scripts/hygiene-gates.sh the ratchet (rule 7).
third_party/             # gitignored: the vendored LadybugDB driver + engine (made by `task setup:alaya`, pinned).
golangci.yml             # the one lint config, every module lints with it.
```

| Unit | May import | Enforced by |
|---|---|---|
| `zh/` | stdlib only, within `zh` | `purity_test.go` in EVERY zh package (incl. an explicit guard for intra-zh imports); zero third-party `require` in `zh/go.mod`; gates rule 6.1 |
| `shards/<name>` | `zbot/zh`, itself, third-party — never an engine (`zbot/engine/…`) | `boundary_test.go` per shard (GOWORK=off, full -test closure); gates rule 6.2 — **enforced** for shards in `ENFORCED_SHARDS` |
| `engines/<name>` | `zbot/zh`, every shard (`zbot/shard/*`), itself, third-party — the agent framework (Eino) is an engine's alone; never the daemon, a product, or another engine | `boundary_test.go` per engine (GOWORK=off, full -test closure); gates rule 6.6 — **enforced** for engines in `ENFORCED_ENGINES`; rule 5.1 admits Eino only under `engines/` |
| `daemon/` | zh + shards + engines + third-party (server + apigen, chat, scheduler, skillhub, mcpimport, mcpprobe, uiprefs, warddelete, apiclient, apiconformance, boot, cmd/zbotd); nothing imports it but a product's main | gates rule 6.4 (nothing below reaches `zbot/daemon`; the daemon's closure names only zh, shards, engines and itself) |
| `agent-jk/` | zh + shards + engines + daemon; nothing imports it | gates rule 6.3 — **enforced** both ways: no package in zh/shards/daemon reaches `zbot/agent-jk`; the product's closure names only zh, shards, engines, daemon and itself |
| `desktop/` | zbot/daemon/apiclient + third-party (Wails); nothing imports it | gates rule 6.5 — **enforced** both ways: its closure names only itself and the generated client, and no package in zh/shards/engines/daemon/agent-jk reaches `zbot/desktop` |

**zh is stdlib-only, and that boundary decides where a package lives** — no
exceptions, not even "pure Go, cgo-free" ones: a package that needs a
third-party import lives in a shard or in `engines/einohand/lib`, never in zh.
**Wards are a seam, not an import**: the engine asks `zh/domain.WardHost` by
ward name and never computes a vault path. **Code enters the tree copied by
reference, never by weight**: the compiler is the oracle for what is
referenced, `deadcode` the backstop against orphans. Each in full in
[boundaries](docs/architecture/boundaries.md).

## Working Rules

- Record proposed cross-cutting work in [PLANS.md](PLANS.md); durable design
  decisions as an ADR under
  [`docs/architecture/decisions/adr/`](docs/architecture/decisions/adr/),
  living ones under [`docs/architecture/design/`](docs/architecture/design/).
  Update the relevant product documentation, contract and tests when behavior
  changes.
- A change that alters a rule updates the rule's file under `docs/` and the
  `AGENTS.md` that summarises it, in the same change. `task docs:check` keeps
  the documentation's frontmatter, links and index true.
- No god classes. Keep it simple; Keep it modular; Keep it explainable.
- Don't boil the ocean — simple comments, so the next agent understands.
- Every Go package carries a short, plain-English `AGENTS.md`.

## Verification

Run the checks relevant to what you touched. Never claim a task is complete
based on reading code alone — run the commands and inspect the output. What
each proves, and the history that made it, is in
[verification](docs/testing/verification.md).

| If you touched | Run |
|---|---|
| `contracts/openapi.yaml` or a handler | `task codegen` — the regenerated Go server types and TS client; zero uncommitted drift |
| `zh/`, `shards/`, `engines/`, `daemon/` | `task test:zh` · `task test:shards` · `task test:engines` · `task test:daemon` — each unit standalone (`GOWORK=off`), `-race`, its boundary test walking the full closure |
| a binary | `task build:daemon` · `task build:agent-jk` (also `karta-bridge` and the CLI) · `task build:desktop` |
| behavior | `task test:conformance` — THE ORACLE: the real binary in a throwaway home, every scenario through the generated client + SSE — and `task test:conformance:product` against the product |
| the window | `task test:desktop` — the sidecar headless, the real product through it, and the webview on an Xvfb |
| the UI (`agent-jk/ui/`) | `task check:frontend` — `svelte-check`, the unit guards, the static build; `task test:frontend` for Playwright |
| a boundary of the tree | `task gates` — rules 5.x and 6.x, each plant-falsified; `task hygiene` — rule 7, the ratchet: numbers only go down, a measurement that cannot run fails |
| anything at all | `task lint` — gofmt, then `golangci-lint` over every module: zero findings; `task docs:check` — the documentation's frontmatter, links and index |
| before you call it done | `task verify` — all of the above that runs unattended, green |

## Definition of Done

A task is **not** done until every applicable box is true:

1. **Scope & Constitution Aligned:** Implementation matches the agreed scope and current [product documentation](docs/product/product.md). If any architectural rule changed, its rule file and the `AGENTS.md` that summarises it were updated in the same change.
2. **Contract Synced:** Any API/SSE change started in `contracts/openapi.yaml`, regenerated via `task codegen`, and has matching handler + client usage.
3. **Observable:** New agent steps, tool calls, delegations, hook decisions, or compaction runs emit structured events to `zh/eventbus` and have test coverage proving emission.
4. **Package Docs Updated:** Every new Go package under zh/, shards/, engines/, daemon/ or agent-jk/ has a short, plain-English `AGENTS.md` explaining its responsibility, boundaries, and key entrypoints.
5. **Verified Locally:** All relevant Verification commands ran and passed **after** the final edit — no skipped tests, no `TODO` stubs left in critical paths, no live network calls in unit tests.
6. **Clean Diff:** No unrelated refactors, debug logs, or leftover generated junk. Ready for the next agent to read cold.
7. **Reviewed:** The `zbot-reviewer` subagent ran read-only over the change; every P0/P1 finding is fixed; `task verify` is green after the final edit. P2s are fixed or the reason is recorded in the change summary.

> For additional agent configs use `AGENTS.local.md`.
