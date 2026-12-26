---
id: docs.architecture.boundaries
title: Boundaries
type: narrative
area: architecture
status: active
summary: The five kinds of unit and what each may import, the tree as it stands, how code enters it, and why wards are a seam rather than an import.
tags: [architecture, boundaries, rules]
updated: 2026-12-23
---
# Boundaries

The repository map of the [constitution](../../AGENTS.md), in full: the annotated tree, the paragraphs behind it, and the table of units. The rules it cites are one per file under [rules/](rules/), indexed by number in the [rules index](../rules-index.md). The ratified target is the [repository layout](design/repository-layout.md); [technical architecture](technical.md) has the runtime view.

## The tree

The tree IS the shape below — one tree since 10 (the donor was deleted when both binaries passed the conformance suite; the nine changes that built it are recorded in Git history). `docs/architecture/design/repository-layout.md` is the ratified target.

```
contracts/openapi.yaml   # API source of truth
zh/                      # THE HARNESS — module zbot/zh, stdlib-only by constitution, zero third-party deps. Knows no product, no shard.
  compose/               #   the plate: Slot · Scope · Piece · Mount/Unmount (rule 6.1)
  domain/                #   pure contracts: tool, memory, engine seams (incl. the WardHost seam), the timeline envelope
  eventbus/              #   the bus every step emits to (constitution rule 4)
  progress/              #   the run progress tracker
shards/                  # CAPABILITIES — each its own module, imports zh + itself (rule 6.2, ENFORCED: tools, memory). A package that needs a third-party import lives HERE or in engines/einohand/lib — never in zh.
  tools/                 #   builtins + MCP executor (child processes owned, killed at Off)
  memory/                #   alaya + pieces + distiller + textutil/typeref (shared common memory across all agents)
engines/                # THE ENGINE — module zbot/engine/einohand (rule 6.6, ENFORCED). Imports zh + shards + itself — never daemon or product — and is the ONLY code that imports Eino (rule 5.1).
  einohand/              #   THE ENGINE (engines/einohand): lean driver on Eino, detected `bash` / `powershell` tools, `karta …` capabilities, `$<agent>` definitions with per-agent ward/folder & shared Alaya memory, root-run preparation (`run_prepare.go`; legacy `intent`/`intentpiece` retired), organized into:
                         #     bashtool/ · agents/ · delegation/ · skills/ · mcp/ · compaction/ (Eino bridge)
                         #     lib/ — EINO-FREE shared runtime libraries (enforced by `lib/boundary_test.go` + rule 5.1):
                         #       store (SQLite), registry, registrypiece, config, providers, modelsdev, modelrouting,
                         #       sysprompt, hooks, compaction (framework-free policy), resourceindex, noclobber, seams, wardtest, memtest
daemon/                  # THE DAEMON — module zbot/daemon (rule 6.4): the contract's HTTP/SSE handlers (chi + oapi-codegen),
                         #   the harness services they name (chat, scheduler, skillhub, mcpimport, uiprefs), the MCP probe,
                         #   boot/ — THE COMPOSITION RECIPE as a library (08): boot.Run(ctx, Config{Home, Wards, UI});
                         #   cmd/zbotd is a ~10-line main with no vault (07's headless daemon). server.MountUI serves the
                         #   product's embedded SPA after the API routes (09). apiclient + apiconformance
                         #   (drives the REAL binary; `task test:conformance`) live beside it. boot/ is the one code outside engines/
                         #   that names an engine's concrete type (asserted once per recipe). Nothing imports daemon but
                         #   a product's main. Ward routes mount only when a domain.WardVault is bound.
agent-jk/                 # THE PRODUCT — module zbot/agent-jk (rule 6.3): the ward vault (wards/) + the ward host/tools
                         #   (wardtools/) — the seam's (05/06) first real implementation; ui/ (the Svelte SPA, embedded
                         #   with -tags embedui — 09); cmd/zbot/ (the terminal client, contract-only — gate 5.5);
                         #   and a ~12-line main that calls the recipe with the vault bound and the UI. Nothing
                         #   below it imports it (gate 6.3, both ways). Karta — one binary with its UI, plus its CLI.
desktop/                 # THE WINDOW — module zbot/desktop (rule 6.5): a Wails v3.1.0 webview (`karta`) that launches the
                         #   product binary beside it, shows "Starting Karta" until GET /healthz answers through the generated
                         #   client, then the UI the product serves, and takes the product down with the window. A CLIENT:
                         #   its closure is exactly itself + zbot/daemon/apiclient; nothing imports it. sidecar/ (the
                         #   process manager, plain Go, tested headless) is the substance; main.go (behind !nogui) is thin.
docs/                    # THE DOCUMENTATION — frontmatter on every file (docs:check), docs/index.md the
                         #   generated map, docs/index.json the search index; product/ · architecture/
                         #   (solution, technical, design/, decisions/adr/) · development/ · ux/ · testing/ ·
                         #   release/ · reference/, each with its rules/rule_NN.md — docs/rules-index.md maps
                         #   every rule citation; openspec/ sits beside it with the same frontmatter
third_party/            # gitignored: the vendored LadybugDB driver + engine + extensions (made by `task setup:alaya`, pinned)
golangci.yml             # the one lint config, every module lints with it
scripts/gates.sh         # the engineering gates (rule 6.x here); scripts/hygiene-gates.sh the ratchet (rule 7)
.agents/skills/  .pi/agents/
```

## zh is stdlib-only, and that boundary decides where a package lives

`textutil`/`typeref` import `golang.org/x/text`, so 04 moved them into the memory shard. 05 first put the engine's kernel (`store`, `registry`, `providers`, `config`, `noclobber`) into zh and wrote this paragraph to allow it; the reviewer caught it (P1-3), and 04's precedent was applied: they live in the engine shard. Every zh package carries a `purity_test.go` (plant-falsified) and zh's `go.mod` has no third-party `require`. A boundary that admits "stdlib plus what we need" is not one.

## Wards are a seam, not an import

The product owns the vault (`agent-jk/wards`); the engine runs hosted sessions against `zh/domain.WardHost` and mounts the "wards" slot through `domain.WardProvider`. The seam is asked by ward NAME — the engine never computes a vault path (`LocalOnlyWard(name)`, `LocalOnlyTemplate(arch)`, `OrchestratorModel(name)`), never names the product's tool types (a ward read is identity against the plane captured once per inventory), and `WardView` is `{Name, Dir}` — `Dir` for reading what the ward holds (its skills, 34), never for writing. With no provider bound the slot is off — a goal run completes, no ward tool is offered, the intent prompt omits its ward step, and an unhosted source history re-authorizes without a host. The reference implementation the engine's tests run against is `engines/einohand/lib/wardtest`, faithful where it matters (it refuses what the product refuses).

## Five kinds of unit, six rules

— the whole point of the layout. An engine is not a capability (18): it has its own kind.

| Unit | May import | Enforced by |
|---|---|---|
| `zh/` | stdlib only, within `zh` | `purity_test.go` in EVERY zh package (incl. an explicit guard for intra-zh imports); zero third-party `require` in `zh/go.mod`; gates rule 6.1 |
| `shards/<name>` | `zbot/zh`, itself, third-party — never an engine (`zbot/engine/…`) | `boundary_test.go` per shard (GOWORK=off, full -test closure); gates rule 6.2 — **enforced** for shards in `ENFORCED_SHARDS` |
| `engines/<name>` | `zbot/zh`, every shard (`zbot/shard/*`), itself, third-party — the agent framework (Eino) is an engine's alone; never the daemon, a product, or another engine | `boundary_test.go` per engine (GOWORK=off, full -test closure); gates rule 6.6 — **enforced** for engines in `ENFORCED_ENGINES`; rule 5.1 admits Eino only under `engines/` |
| `daemon/` | zh + shards + engines + third-party (server + apigen, chat, scheduler, skillhub, mcpimport, mcpprobe, uiprefs, warddelete, apiclient, apiconformance, boot, cmd/zbotd); nothing imports it but a product's main | gates rule 6.4 (nothing below reaches `zbot/daemon`; the daemon's closure names only zh, shards, engines and itself) |
| `agent-jk/` | zh + shards + engines + daemon; nothing imports it | gates rule 6.3 — **enforced** both ways: no package in zh/shards/daemon reaches `zbot/agent-jk`; the product's closure names only zh, shards, engines, daemon and itself |
| `desktop/` | zbot/daemon/apiclient + third-party (Wails); nothing imports it | gates rule 6.5 — **enforced** both ways: its closure names only itself and the generated client, and no package in zh/shards/engines/daemon/agent-jk reaches `zbot/desktop` |

## How code enters the tree

A declaration is copied from the donor only when a unit's code names it or a copied declaration references it. The compiler is the oracle for what is referenced; `deadcode` over the whole workspace is the backstop against orphans. Nothing speculative survives: no `Register`/`Boot`/ `Wire` until a shard needs them, no kernel package until a shard imports it.
