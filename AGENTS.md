# Botworks — Repository Constitution

This file is the root constitution for every coding agent working in this
repository. Scoped constitutions — `agent-jk/ui/AGENTS.md` and a short
per-package `AGENTS.md` under zh/, shards/, daemon/, agent-jk/ — add
rules for their subtrees. Product truth lives in
[`docs/product-specs/product-context.md`](docs/product-specs/product-context.md); the
founding record in [`docs/design-docs/founding-brief.md`](docs/design-docs/founding-brief.md). The ratified repository
layout — `zh/` (harness), `shards/` (capabilities), `agent-jk/` (product,
UI embedded), no donor tree, no top-level `internal/` (a package tree's
own Go `internal/` is fine) — and the hygiene ratchet that
guards it live in
[`docs/design-docs/repository-layout.md`](docs/design-docs/repository-layout.md);
[`docs/ENGINEERING_RULES.md`](docs/ENGINEERING_RULES.md) rules 6–7
are their mechanical enforcement.

## Product Identity

The current display brand is **Botworks**, generated from [the brand manifest](branding/brand.json). Use the generated name and presentation assets in user-facing code. See [the rebrand workflow](branding/README.md). Existing `zbot` code identifiers, daemon/CLI names,
`zbot-reviewer`, and `~/.zbot/` storage paths remain unchanged for compatibility;
the rebrand does not authorize an API or data migration.

## Global Rules

1. **Local-first storage.** All persistent state lives under `~/.zbot/`: the
   SQLite database at `~/.zbot/data/zbot.db` (sessions, Timeline Tree,
   compactions — conversations only) and the alaya database at
   `~/.zbot/data/alaya/` (ONE LadybugDB holding both alaya domains:
   memory records and the knowledge graph, with their cross-domain
   links), plus the configuration tree `~/.zbot/{agents,skills,hooks}/**`
   (skills and hooks are TOP-LEVEL user content, relocated from
   config/ — migrateLegacySkillsHooks moves classic installs once),
   `~/.zbot/runs/<session>/` (per-session run directories: the shell's
   working directory when no ward is entered, the `karta` bridge's socket
   and shim — disposable, 20),
   `~/.zbot/config/{prompts,mcps,providers,schedules}/**` — the system
   prompts are **prompt kinds**: one YAML array per kind under
   `config/prompts/kinds/`, each entry rendered as a tag (27) — and the
   daemon-owned shell preferences `~/.zbot/ui/{appearance.yaml,layout.yaml,ui.epoch}`
   (behind `GET/PUT /api/ui/preferences` and its section endpoints; written only by the daemon, read
   by every client through the contract, never by the agent — go-rules
   5.5a). The daemon-owned result layout drafts and revisions live in
   `~/.zbot/config/ui-components/catalog.json` behind the component catalog API.
   Also under the home: `data/indexes/skills.json` — the
  derived skill index, rewritten at boot (34). Storage and egress
   exceptions: (a) model provider credential values and connector setup secrets,
   OAuth token bundles, and pending PKCE verifiers
   live in the platform keyring (Linux Secret Service, macOS Keychain,
   Windows Credential Manager), namespaced per home root with separate model-provider and connector namespaces — never under
   `~/.zbot/`, never in files, responses, or logs, and never a plaintext
   fallback; (b) the **ward vault** — user-chosen local data — lives
   OUTSIDE `~/.zbot` (default OS-aware `~/Documents/wards`, overridable
   via `wards.vault_root` in config.yaml; absolute paths only, and the
   resolver REJECTS roots inside `~/.zbot` — wards are documented
   knowledge the user owns, not daemon state). The daemon reads and lints the vault. User-confirmed adoption, creation,
   relocation, deletion, explicit replacement of a ward’s runtime directory, and an explicit save of a stored result card may modify ward folders through the daemon API. Result saves use the product vault writer, with immutable ward-relative output names and no overwrite. Setup recovery records live in `~/.zbot/config/ward-setup/`. A confirmed replacement preserves the ward identity and known model policy.
   `~/.zbot/config/wards.yaml` maps stable ward IDs and existing session-facing
   names to registered locations outside the daemon home. Ward metadata may
   carry the portable ID, shared SYSTEM_INSTRUCTIONS.md and MEMORY.md,
   ward-owned skills under .zbot/skills/, and a
   local daily history derived from completed executions. Deletion removes
   the ward and its sessions. Bootstrap creates the vault and seeds the archetype
   templates plus a `.gitignore` starter write-once, never overwriting
   user files. (c) the **model-metadata catalog refresh** — an explicit
   operator action (a Settings control, or the API) issuing ONE GET of the
   public models.dev catalog URL (`model_catalog.url` in config.yaml;
   empty disables the operation), over https, following no redirect,
   carrying no user data, never at startup, on a timer, or within a run;
   its trimmed result is a derived cache under `~/.zbot/data/cache/` with
   its provenance, active only if fetched later than the pinned snapshot
   the binary ships (engines/einohand/lib/modelsdev/bundle — nothing leaves or
   is stored for it). Enforced by
   `TestNoSnapshotRequestThroughBootListProviderRefreshAndRun`. (d) **connector package import** — an explicit operator review request
   fetches the supplied HTTPS Git repository without provider credentials,
   session data, or interactive Git authentication. The other source is a ZIP
   selected by the operator and read by the loopback daemon. Temporary import
   data stays local. An approved package is installed at
   `~/.zbot/connectors/<connector-id>/<commit-or-sha256>/` and registered without
   worker authority. Review never runs the package. The desktop install confirmation
   can explicitly approve immediate activation of an eligible package with an
   agent and scope. Other activation from the desktop or a desktop-approved mobile browser approves
   trusted local read-action package execution
   under the operator's OS account and provisions a generation-scoped worker
   credential. The managed worker listener uses a loopback-only ephemeral
   port when no address was configured. The first managed profile has no
   provider setup or external data flow. The daemon owns the worker process
   group and stops it at cutoff or shutdown. A locally approved automatic-start
   preference persists the exact managed package, runtime and agent/scope binding
   in the connector lifecycle ledger. Each automatic start revalidates that binding,
   takes exclusive ownership, and issues a fresh generation-scoped credential.
   Durable disable, app pause, retirement and changed approval fence resumption.
   Mobile approval authorizes current-lifetime starts and cannot create persistent
   execution approval. The exposed daemon may return
   connector app summaries to ordinary browser clients and temporary mobile
   activation credentials and offers to a browser through the same daemon
   transport. Desktop approval grants one peer-and-origin-bound mobile
   browser activation access for up to eight hours. The daemon keeps only a
   credential verifier in memory. Revocation prevents new activation
   admissions, and restart clears approval. Imports, configuration, and
   lifecycle operations remain loopback operator actions. No cloud storage,
   no remote state, and no other data leaving the device.
   (e) **local speech model provisioning and playback.** An explicit operator setup may retrieve a pinned public speech runtime and model archive from its reviewed distribution source, carrying no conversation or credential data. Model files and an isolated runtime live in `~/.zbot/models/speech/`, with daemon-owned immutable model profiles and the default selection in `~/.zbot/config/speech.json`. Imported files are fingerprinted. Synthesis runs in a local child process or a configured loopback speech endpoint. Audio is bounded ephemeral memory, returned only on capability-authorized same-origin job requests over the existing daemon transport. No background downloads, cloud synthesis or durable audio recording.
   (f) **published artifacts.** The daemon owns immutable artifact bytes, revision manifests and feature settings under `~/.zbot/data/artifacts/`. An explicit approved agent publication snapshots one bounded file through the active ward or run source authority. The daemon serves published bytes over its existing transport; disabled or unpublished artifacts deny new content requests and preserve committed revisions. Optional Office and interactive HTML previews run in bounded, network-disabled local processes. Office runtime installation is an explicit local package download. External sharing is disabled by default and requires operator configuration of a dedicated loopback guest listener and optional HTTPS reverse proxy. Guest access is confined to an expiring, revocable immutable revision grant; local-only sources cannot be shared. No remote storage.
   (g) **ChatGPT plan
   provider authorization** — the reserved `chatgpt-plan` connection kind is
   unavailable until the account runtime and inference admission are ready.
   Once enabled, nonsecret registration references, a stable opaque host ID,
   and generation metadata live under `~/.zbot/config/model-accounts/chatgpt/`.
   OAuth access, refresh and ID tokens are stored in protected platform
   keyring entries in a separate per-home model-account namespace. Pending
   state, nonce and PKCE values are bounded to the local authorization
   attempt in daemon memory. Reuse the daemon home lock for renewal ownership.
   Account enrollment, reauthorization, enable/disable and disconnect require
   a direct loopback operator, strict same-origin browser requests, and the
   configured operator bearer when one exists. Remote clients cannot perform
   account management. An explicit host-local authorization opens the
   system browser to OpenAI; the daemon's dedicated loopback callback
   exchanges the code, verifies the ID token using the official JWKS and
   renews or revokes tokens only against the documented OpenAI auth endpoints.
   An admitted account connection may use the official public
   `https://api.openai.com/v1/models` and `/v1/responses` endpoints for
   discovery and stateless inference under its granted plan scope. Respect
   local-only routing and do not substitute a billed API-key connection on
   account or quota failure. No credentials,
   authorization URLs containing token hints, or callback codes cross the
   ordinary API, logs or WebView. No account egress happens on boot or passive
   status reads. Generic provider CRUD and hand-authored provider configuration
   cannot enroll, alter or activate account-backed providers.
   (h) **shared Agent Skills.** The ordinary OS user's `~/.agents/skills/` is an optional read-only discovery source, enabled for the standard daemon home and disabled by default for isolated homes. The daemon stores its operator toggle in `~/.zbot/config/skill-sources.json`. The registry and agent runtime may read enabled shared skill manifests and their authorized resources in place. Managed and active ward skills retain precedence. Shared content is excluded from background semantic enrichment. Existing run and provider authority govern explicit skill use; skill management cannot modify or delete these external packages.

2. **Contract-first API.** `contracts/openapi.yaml` is the single source of
   truth for the daemon HTTP/SSE API. Endpoint changes update the contract
   first, then regenerate clients (`task codegen`), then implement handlers.
   No handler-first changes, no hand-rolled client bindings.
3. **Channel-agnostic core.** No package under `zh/` or `shards/` may import
   UI, CLI, Wails, or messaging-plugin code. Clients (`agent-jk/ui/`,
   `desktop/`, `cmd/zbot`) consume the daemon over the contract; core packages
   never know them.
4. **Eventbus emission.** Every agent step, delegation, tool call, hook
   decision, and compaction event emits to `zh/eventbus` so it persists
   to the Timeline Tree and streams to all clients via SSE. Silent work is a
   bug.

## Repository Map

The tree IS the shape below — one tree since 10 (the donor was deleted
when both binaries passed the conformance suite; the nine changes that
built it are recorded in Git history).
`docs/design-docs/repository-layout.md` is the ratified target.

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
docs/product-specs/      # product context and contract index
docs/design-docs/        # founding brief, design rationale and layout
third_party/            # gitignored: the vendored LadybugDB driver + engine + extensions (made by `task setup:alaya`, pinned)
golangci.yml             # the one lint config, every module lints with it
scripts/gates.sh         # the engineering gates (rule 6.x here); scripts/hygiene-gates.sh the ratchet (rule 7)
.agents/skills/  .pi/agents/
```

**zh is stdlib-only, and that boundary decides where a package lives —
no exceptions, not even "pure Go, cgo-free" ones.** `textutil`/`typeref`
import `golang.org/x/text`, so 04 moved them into the memory shard. 05
first put the engine's kernel (`store`, `registry`, `providers`, `config`,
`noclobber`) into zh and wrote this paragraph to allow it; the reviewer
caught it (P1-3), and 04's precedent was applied: they live in the engine
shard. Every zh package carries a `purity_test.go` (plant-falsified) and
zh's `go.mod` has no third-party `require`. A boundary that admits
"stdlib plus what we need" is not one.

**Wards are a seam, not an import.** The product owns the vault
(`agent-jk/wards`); the engine runs hosted sessions against
`zh/domain.WardHost` and mounts the "wards" slot through
`domain.WardProvider`. The seam is asked by ward NAME — the engine never
computes a vault path (`LocalOnlyWard(name)`, `LocalOnlyTemplate(arch)`,
`OrchestratorModel(name)`), never names the product's tool types (a ward
read is identity against the plane captured once per inventory), and
`WardView` is `{Name, Dir}` — `Dir` for reading what the ward holds (its
skills, 34), never for writing. With no provider bound the slot is off — a goal
run completes, no ward tool is offered, the intent prompt omits its ward
step, and an unhosted source history re-authorizes without a host. The
reference implementation the engine's tests run against is
`engines/einohand/lib/wardtest`, faithful where it matters (it refuses what the
product refuses).

**Five kinds of unit, six rules** — the whole point of the layout. An engine
is not a capability (18): it has its own kind.

| Unit | May import | Enforced by |
|---|---|---|
| `zh/` | stdlib only, within `zh` | `purity_test.go` in EVERY zh package (incl. an explicit guard for intra-zh imports); zero third-party `require` in `zh/go.mod`; gates rule 6.1 |
| `shards/<name>` | `zbot/zh`, itself, third-party — never an engine (`zbot/engine/…`) | `boundary_test.go` per shard (GOWORK=off, full -test closure); gates rule 6.2 — **enforced** for shards in `ENFORCED_SHARDS` |
| `engines/<name>` | `zbot/zh`, every shard (`zbot/shard/*`), itself, third-party — the agent framework (Eino) is an engine's alone; never the daemon, a product, or another engine | `boundary_test.go` per engine (GOWORK=off, full -test closure); gates rule 6.6 — **enforced** for engines in `ENFORCED_ENGINES`; rule 5.1 admits Eino only under `engines/` |
| `daemon/` | zh + shards + engines + third-party (server + apigen, chat, scheduler, skillhub, mcpimport, mcpprobe, uiprefs, warddelete, apiclient, apiconformance, boot, cmd/zbotd); nothing imports it but a product's main | gates rule 6.4 (nothing below reaches `zbot/daemon`; the daemon's closure names only zh, shards, engines and itself) |
| `agent-jk/` | zh + shards + engines + daemon; nothing imports it | gates rule 6.3 — **enforced** both ways: no package in zh/shards/daemon reaches `zbot/agent-jk`; the product's closure names only zh, shards, engines, daemon and itself |
| `desktop/` | zbot/daemon/apiclient + third-party (Wails); nothing imports it | gates rule 6.5 — **enforced** both ways: its closure names only itself and the generated client, and no package in zh/shards/engines/daemon/agent-jk reaches `zbot/desktop` |

**How code enters the new tree — copied by reference, never by weight.**
A declaration is copied from the donor only when a unit's code names it
or a copied declaration references it. The compiler is the oracle for
what is referenced; `deadcode` over the whole workspace is the backstop
against orphans. Nothing speculative survives: no `Register`/`Boot`/
`Wire` until a shard needs them, no kernel package until a shard
imports it.

## Working Rules

- Record proposed cross-cutting work in [PLANS.md](PLANS.md) and durable design
  decisions in [docs/design-docs/](docs/design-docs/). Update the relevant
  product documentation, contract and tests when behavior changes.
- This constitution is the authoritative statement of the brief's rules. A
  change that alters any rule encoded here updates the corresponding AGENTS.md
  file in the same change.
- No god classes. Keep it simple; Keep it modular; Keep it explainable.
- Don't boil the ocean - Simple comments so that the next agent can understand the crap you spat out.

### Backend Rules
- Add a simple AGENTS.md explaining in each package


## Verification

Run the checks relevant to what you touched. Never claim a task is complete based on reading code alone—run the commands and inspect the output.

- **Contracts (if `contracts/openapi.yaml` or handlers changed):**
  - `task codegen` — regenerate Go server types and TS client; verify zero uncommitted drift.
- **The new tree — `zh/` and `shards/` (any change there):**
  - `task test:zh` — every zh package, standalone (`GOWORK=off`), `-race`. The
    purity test in each package fails the build on a non-stdlib import,
    including an intra-`zh` one that the stdlib rule cannot see. zh has
    exactly four packages (`compose domain eventbus progress`); a fifth
    needs a constitution decision, not a `git mv`.
  - `task test:shards` — every shard module, standalone (`CGO_ENABLED=1
    GOWORK=off`; cgo: SQLite), `-race`. Each shard's `boundary_test.go`
    walks the full `-test` closure; a module that cannot resolve its own
    imports is a failure, never an empty pass.
  - `task test:engines` — every engine under `engines/` (18; today
    `einohand`, the one engine since 30), standalone (`CGO_ENABLED=1 GOWORK=off`; cgo: the Eino JSON
    library), `-race`: the engine's suite and its own `boundary_test.go` —
    closure `zbot/zh`, `zbot/shard/*` and itself.
  - `task test:daemon` — the daemon, standalone (`CGO_ENABLED=1 GOWORK=off`),
    `-race`: the daemon's own tests (server, chat, scheduler, skill hub, the
    probe, ward deletion) with the reference ward host; the root's own
    tests. `task lint:daemon` lints it (0).
  - `task build:daemon` — builds `daemon/bin/zbotd`, the headless daemon (no vault).
  - `task build:agent-jk` — builds `agent-jk/bin/agent-jk`, THE PRODUCT (the vault bound, the UI embedded via `-tags embedui` after `build:ui`). The task also builds the run bridge's client, `agent-jk/bin/karta-bridge`, beside the product, and checks the binary's strings (einohand in). `task build:cli` → `agent-jk/bin/zbot`.
  - `task test:conformance:product` — the suite against the PRODUCT binary: the vault scenarios run and pass; `wards.unwired` skips (the inverse of the daemon's run); `research.one-schema-run` and `chat.one-schema-run` (24) prove a scripted loopback model is offered exactly the detected shell tool definitions and its `karta help` round is a tool row — on a research run and on a Quick Chat exchange (the suite builds the `karta` client beside the product).
  - `task test:conformance` — THE ORACLE: builds `daemon/cmd/zbotd` FRESH,
    starts it in a throwaway home, drives every scenario in
    `contracts/conformance-scenarios.json` through the generated client +
    SSE. The definition of "same behavior" — and `task test:conformance:product`
    runs the same scenarios against the product. Ward scenarios skip with a recorded reason on a wards-less
    daemon; a mounted-but-unvaulted ward route is a FAILURE, never a skip.
  - `task build:desktop` — builds `desktop/bin/karta` (Wails v3.1.0,
    `-tags gtk3` on Linux — the GTK3/WebKitGTK-4.1 stack; `DESKTOP_TAGS`)
    with the product and `karta-bridge` binaries beside it; `desktop/bin/karta -h` works
    headless (flags parse before any window).
  - `task test:desktop` — the window, headless, three layers: the sidecar's
    tests against a fake product (`-tags nogui`, `-race`); the REAL product
    started through it in a throwaway home (`KARTA_DESKTOP_CONFORMANCE=1`):
    `/healthz` → address, `GET /` serves the embedded shell, `Stop` → the
    port is closed; and the REAL webview engine (`-tags webkit`,
    `TestWindowParity`): WebKitGTK on an Xvfb the test starts, driving the
    product's UI — the removal dialog must be the compact, centered card with
    the ring on its default action; `KARTA_PARITY_PLANT=1` plants the
    regression and asserts the check sees it. Skips, saying so, where no Xvfb
    exists; never uses the operator's screen. The window itself is the
    operator's check: `task build:desktop && ./desktop/bin/karta`.
  - `task lint` — gofmt over the tree, then `golangci-lint` with the repo's
    config over every module (`lint:zh` / `lint:shards` / `lint:engines` / `lint:daemon` /
    `lint:agent-jk` / `lint:desktop` — the last with the production and
    parity tags, so the GUI file and the WebKitGTK probe are checked): zero
    findings since 10 (the 93-finding exported-comment
    debt in `zh/domain` was paid then; the ratchet's `lint` baseline is 0).
  - the engine's own test (`TestBootMountsEinohand`) rides in `task
    test:daemon` (30 — no second build to check).
  - `task gates` — rule 6.3 is enforced for the product (nothing
    below reaches `zbot/agent-jk`; its closure names only zh, shards, the
    daemon and itself — both plant-falsified), rule 6.4 for the daemon
    (nothing below reaches `zbot/daemon`) and rule 6.5 for the window (its
    closure is exactly itself + `zbot/daemon/apiclient`; nothing reaches
    `zbot/desktop` — both plant-falsified). Rule 5.8 guards the index itself
    (no tracked symlinks — a worktree's convenience link once replaced the
    operator's node_modules via a merge). Rule 6.2 is **enforced** for every shard in
    `ENFORCED_SHARDS` (default: `tools memory engine`): the gate runs `go vet`
    standalone (a shard that cannot resolve its own imports fails) and
    walks the `go list -deps -test` closure (a resolving cross-shard import
    fails by name). Both lines are plant-falsified. Rule 6.6 is **enforced**
    for every engine in `ENFORCED_ENGINES` (default: `einohand`) the same two
    ways, its closure allowed `zbot/zh`, `zbot/shard/*` and itself; and rule
    5.1 admits an Eino import only under `engines/` — each plant-falsified
    (18), and since 30 the daemon's dependency closure carries ONE engine —
    `zbot/engine/einohand`, never the retired `zbot/engine/eino` — with a
    positive control.
  - `task hygiene` — the ratchet (go-rules rule 7): deadcode, over-budget
    files, nolint, markers, panics, `any` fields, lint — EVERY row measures
    the whole tree (`zh/`, `shards/`, `engines/`, `daemon/`, `agent-jk/`, `desktop/`);
    numbers may only go down. A measurement that cannot run (a missing
    module, a missing linter, a tool that did not run) FAILS the gate
    rather than counting zero. `deadcode` is measured from the WORKSPACE
    root for the tree (inside one module, callers in other modules are
    invisible — 72 false hits in zh alone) and from its own module for the
    window; its output is FILE paths, and the row asserts its allowlisted
    roots resolve (30 — the old floor, an allowlisted unreachable symbol in
    the retired eino engine, is gone). **Harness entry points** — the
    dispatch-only `.Def` methods deadcode cannot see — are allowlisted BY
    NAME in `scripts/hygiene-gates.sh` (none today); a name nothing calls
    and no root will call
is deleted, not allowlisted.
- **The engineering rules these enforce live in [`docs/ENGINEERING_RULES.md`](docs/ENGINEERING_RULES.md) — every rule states its rationale and enforcement; a rule without enforcement does not belong there.

## Definition of Done

A task is **not** done until every applicable box is true:

1. **Scope & Constitution Aligned:** Implementation matches the agreed scope and current [product documentation](docs/product-specs/index.md). If any architectural rule changed, the corresponding `AGENTS.md` was updated in the same change.
2. **Contract Synced:** Any API/SSE change started in `contracts/openapi.yaml`, regenerated via `task codegen`, and has matching handler + client usage.
3. **Observable:** New agent steps, tool calls, delegations, hook decisions, or compaction runs emit structured events to `zh/eventbus` and have test coverage proving emission.
4. **Package Docs Updated:** Every new Go package under zh/, shards/, engines/, daemon/ or agent-jk/ has a short, plain-English `AGENTS.md` explaining its responsibility, boundaries, and key entrypoints.
5. **Verified Locally:** All relevant Verification commands ran and passed **after** the final edit—no skipped tests, no `TODO` stubs left in critical paths, no live network calls in unit tests.
6. **Clean Diff:** No unrelated refactors, debug logs, or leftover generated junk. Ready for the next agent to read cold.
7. **Reviewed:** The `zbot-reviewer` subagent ran read-only over the change; every P0/P1 finding is fixed; `task verify` is green after the final edit. P2s are fixed or the reason is recorded in the change summary.

> For additional agent configs use `AGENTS.local.md`.
