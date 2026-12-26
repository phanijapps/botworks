---
id: docs.development.go_lang
title: Go in this repository
type: narrative
area: development
status: active
summary: How the Go code is organised — a module per unit, standalone under GOWORK=off — and where each Go rule lives.
tags: [go, rules]
updated: 2026-12-23
---
# Go in this repository

The repository is several Go modules, one per unit — `zh/`, each shard, each engine, `daemon/`, `agent-jk/` — tied together for development by `go.work`. Each is built and tested on its own, with `GOWORK=off`, which is what every `task test:*` does; `CGO_ENABLED=1` where a cgo driver (SQLite, the JSON library) is in the closure. [The technical architecture](../architecture/technical.md) explains what each unit is; [the layout design](../architecture/design/repository-layout.md) why it is that shape.

## What enters the tree

Code is copied by reference, never by weight: a declaration is copied only when a unit's code names it, the compiler is the oracle for what is referenced, and `deadcode` over the whole workspace is the backstop against orphans. Nothing speculative survives — no `Register`, `Boot` or `Wire` until a shard needs them.

## The Go rules

The rules themselves are one per file; each carries the number the constitution cites.

| Rule | File |
|---|---|
| 1.1 | [No hand-written non-test Go file exceeds 500 LOC](rules/rule_01.md) |
| 1.2 | [No util, common, helpers or misc packages](rules/rule_02.md) |
| 1.3 | [Every exported symbol has a doc comment](rules/rule_03.md) |
| 2.1 | [Never blank-discard an error](rules/rule_04.md) |
| 2.2 | [I/O functions take ctx first](rules/rule_05.md) |
| 2.3 | [Wrap errors with %w and a package prefix](rules/rule_06.md) |
| 3.2 | [Shared mutable state has one owner](rules/rule_07.md) |
| 3.3 | [Whoever creates a channel closes it once](rules/rule_08.md) |
| 3.4 | [Every goroutine has a termination owner](rules/rule_09.md) |

The concurrency rule about the test tasks (3.1), the testing floors (4.1, 4.2) and the conformance suite's opt-in (5.6) live under [testing](../testing/rules/); the boundary, gate and hygiene rules (5.1–5.5, 5.7, 5.8, 6.x, 7) under [architecture](../architecture/rules/). Every citation resolves through [the rules index](../rules-index.md).

## How a rule is enforced

Each rule names its check: **[gate]** — a script wired into `task gates`; **[lint]** — a `golangci` rule in `golangci.yml`; **[test]** — pinned by a test; **[reviewer]** — a `zbot-reviewer` checklist item, at most one per section (more reviewer-only rules than that is aspiration). A rule without enforcement does not belong in the rules at all.
