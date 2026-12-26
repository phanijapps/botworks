---
id: docs.testing.verification
title: Verification — what each check proves
type: narrative
area: testing
status: active
summary: Every command the constitution names, with exactly what each proves, how it fails on a planted defect, and the incidents that made it what it is.
tags: [quality, reliability, rules, release]
updated: 2026-12-23
---
# Verification — what each check proves

The Verification section of the [constitution](../../AGENTS.md), in full. Run the checks relevant to what you touched; never claim a task is complete from reading code alone. [Testing](testing.md) says how the guards are built to fail on their plant; [reliability](reliability.md) how the backend is verified as a whole.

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
  - `task check:frontend` — the UI's fast checks, inside `task verify`
    since the knowledge-graph work: `svelte-check`, the unit suite
    (`tests/unit/*.test.ts` — the literal-colour, theme-independence,
    tokens-fallback, FSD-import and conformance-coverage guards) and the
    static build. Before this, no run of `task verify` had ever executed a
    UI unit test: a broken theme guard and a false "web coverage" claim in
    the conformance manifest both survived a week of green verifies. The
    Playwright suite (`task test:frontend`) and the window stay explicit.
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

The engineering rules these enforce are one per file under `docs/` — [indexed by number](../rules-index.md). Every rule states its rationale and its enforcement; a rule without enforcement does not belong there.
