---
id: docs.architecture.rules.rule_07
title: No symlink is tracked
type: rule
area: architecture
status: active
summary: No symlink is tracked.
tags: [rules, boundaries]
updated: 2026-12-23
rule_id: "5.8"
legacy_path: docs/ENGINEERING_RULES.md
---
# No symlink is tracked

No symlink is tracked. A directory ignore pattern (`node_modules/`,
   `third_party/`) does not match a symlink of that name, so a worktree's
   convenience link can be swept in by `git add -A` — and a merge then
   replaces the real, ignored directory in the operator's checkout with it
   (13: `agent-jk/ui/node_modules`, the main checkout's install lost to the
   pnpm store's mercy). The repo needs no tracked symlinks. **[gate]**
   (`scripts/gates.sh` rule 5.8 fails on any index entry of mode 120000.)

6. Unit boundaries (see [Repository layout](../design/repository-layout.md)).
   `zh/` imports nothing
   outside itself; a shard imports `zh/` and itself, never another shard,
   never an engine (`zbot/engine/…`), never `agent-jk/`; nothing imports
   `agent-jk/`; an engine is not a capability (18) and lives under
   `engines/`, each its own module. The composition root
   (the composition roots — `agent-jk/main.go` and `daemon/cmd/zbotd`, both
   over `daemon/boot`) is the one place that names shards and the daemon. **[gate]**
   (`scripts/gates.sh` rule 6 walks each unit's `go list -deps`
   closure, so a reach through an intermediary counts. **6.4** (06): the
   daemon (`daemon/`) is a composer — it imports `zh/`, `shards/`,
   `engines/` and third-party libraries, and nothing below it may reach
   `zbot/daemon`; it is neither zh (chi/oapi-codegen are third-party) nor
   a shard (it names the kernel, the shards and — alone outside
   `engines/` — an engine's concrete type, asserted once per recipe). **6.3** (08): the product
   (`agent-jk/`) composes zh, shards, engines and the daemon; nothing
   below it may reach `zbot/agent-jk` (go list closure AND the raw import
   literal), and its own closure names only those five — enforced, plant-falsified
   both ways. **6.5** (11): the window
   (`desktop/`) is a client, never a composer — it launches the product
   binary and talks to the daemon only through the generated client: its
   closure names exactly itself and `zbot/daemon/apiclient`, and nothing
   reaches `zbot/desktop`; measured under the production tag (its `main.go`
   is `!nogui` and imports Wails), enforced both ways, plant-falsified.
   `task build:desktop` builds it beside the product; `task test:desktop`
   proves the process manager against a fake product and the real one.
   **6.6** (18): an engine (`engines/<name>`, each its own module) is a
   chess engine behind one protocol — `zh/domain.AgentEngine`: it imports
   `zh/`, every shard and itself, never the daemon, a product or another
   engine, and only engines import Eino (5.1); no shard imports an engine
   (6.2 refuses it by name). The composition root mounts an engine on the
   plate's `domain.AgentEngine` slot and is the one code outside `engines/`
   that asserts the concrete type. Enforced per engine in `ENFORCED_ENGINES`
   (default `einohand`) by the same two lines as a shard, its closure
   allowed `zh`, `zbot/shard/*` and itself — plant-falsified, as is 5.1's
   path. Since 30 there is ONE engine (the eino engine was retired): the
   gate also checks the daemon's dependency closure carries it and never
   `zbot/engine/eino` — with a positive control (a closure that found no
   engine measured nothing).
   For the REBUILT tree
   the rule is **enforced, not advisory**, per shard in `ENFORCED_SHARDS`
   (`tools memory engine`): two lines — `GOWORK=off go vet` (a shard that
   cannot resolve its own imports fails) and a captured `go list -deps
   -test` that names any `zbot/` path outside `zh` and the shard (so a
   cross-shard import that resolves still fails, by name). Both lines are
   plant-falsified; since 10 every shard is ENFORCED, and since 18 every
   engine.)
   *Why:* the 24-package flat namespace had three kinds of package and no
   rule between them; a piece imported compose from one root and its
   capability from another. The rule is what makes "shard" mean something
   a compiler can check.

7. Hygiene is a ratchet. EVERY row measures the whole tree (`zh/`,
   `shards/`, `engines/`, `daemon/`, `agent-jk/`, `desktop/`) and fails closed — a module it
   cannot find, a tool that did not run, a measurement it cannot take is
   a FAIL, never a zero (10's review found the deadcode row fail-open and
   the lint "debt" was golangci's per-linter cap). These numbers may not
   grow above the baselines recorded in `scripts/hygiene-gates.sh`:
   unreachable functions (`deadcode -test` over the tree, measured from the
   workspace root because a caller in another module is invisible from
   inside one; the window from its own module, without `-test`, because a
   Wails test-only dependency does not type-check here —
   zh alone reports 72 false hits; its output is FILE paths. Allow classes
   by NAME only: test doubles, and the dispatch-only `.Def` methods that
   satisfy `domain.Tool` by delegation — none today (the one floor, a
   `.Def` in the retired eino engine, left with it in 30; the gate's
   positive controls are that the roots resolve and that the tool still
   reports a known dead function from a scratch module). A name nothing
   calls is deleted, never allowlisted), files
   over the LOC budget without a grandfather (the list is rule 1.1's in
   `scripts/gates.sh`, read not copied), `nolint` directives,
   TODO/FIXME/HACK markers, `Deprecated:` markers, `panic(` outside
   main/test/generated (every `package main` by its real path — `*/cmd/*`,
   the product's and the window's root main files — plus the `daemon/boot`
   recipe), named `any` fields (type-erased seams), and
   `golangci-lint` findings over every module (the repo-root config;
   0 since 10 — the 93-finding exported-comment debt in `zh/domain` was
   paid then). **[gate]**
   (`scripts/hygiene-gates.sh`, run by `task hygiene` inside `task verify`.)
   A baseline only moves down, and only in the same commit that pays the
   debt — the diff is the record. A metric that cannot measure is a
   failure, never a zero: a missing linter or a loop over zero modules
   fails the gate (both plant-falsified with 05 — the third fail-open
   gate this repo has had, after 03's `$0` and 04's allowlist regex).
   *Why:* structure rots from the inside. `unused` sees package-level
   dead symbols but not exported ones nothing calls (453 in the engine
   alone); 110 suppressed warnings are 110 debts a reviewer must
   re-justify. Absolute targets go stale; "never worse than today" does
   not.

## Characterization tests as rule enforcement

Where current behavior is buggy but its fix is out of scope (F-15, F-23, F-24,
F-30), the rule is a **characterization test that pins the bug** plus a ledger
entry in the owning follow-up — never a silent comment. When the follow-up
lands, the test flips to assert the fixed semantics. Current pinned-bug tests:
`chat/emit_test.go`,
`recalleval` vector-insensitivity.
