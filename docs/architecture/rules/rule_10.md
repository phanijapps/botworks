---
id: docs.architecture.rules.rule_10
title: An engine imports zh, every shard, itself and third-party packages — and only an engine imports Eino
type: rule
area: architecture
status: active
summary: Engines are chess engines behind one protocol (zh/domain.AgentEngine): different inner workings, the same moves.
tags: [boundaries, rules, architecture]
updated: 2026-12-23
rule_id: "6.6"
legacy_path: docs/architecture/design/repository-layout.md
---
# An engine imports zh, every shard, itself and third-party packages — and only an engine imports Eino

Engines are chess engines behind one protocol (`zh/domain.AgentEngine`): different inner workings, the same moves. Each is its own module under `engines/`, imports `zbot/zh`, every shard (`zbot/shard/*`), itself and third-party packages, and never the daemon, a product, or another engine. Only code under `engines/` imports Eino (rule 5.1 names the path, `^engines/`); no shard imports an engine.

Enforced by each engine's `boundary_test.go` and by `task gates` rule 6.6 for every engine in `ENFORCED_ENGINES` (default: `einohand`) — the same two plant-falsified lines as 6.2 — plus the daemon's dependency closure carrying exactly one engine, `zbot/engine/einohand`, with a positive control.
