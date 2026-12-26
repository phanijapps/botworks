---
id: docs.architecture.rules.rule_09
title: A shard imports zh and itself — never another shard, never a product, never an engine
type: rule
area: architecture
status: active
summary: Each shard is its own module and may import zbot/zh, itself and third-party packages.
tags: [boundaries, rules]
updated: 2026-12-23
rule_id: "6.2"
legacy_path: docs/architecture/design/repository-layout.md
---
# A shard imports zh and itself — never another shard, never a product, never an engine

Each shard is its own module and may import `zbot/zh`, itself and third-party packages. Never another shard, never `zbot/agent-jk`, never `zbot/engine/…`; a cross-shard need is a slot and a `Wire` topic, not an import.

Enforced by each shard's `boundary_test.go` (GOWORK=off over the full `-test` closure) and by `task gates` rule 6.2 for every shard in `ENFORCED_SHARDS` (default: `tools memory engine`): the gate runs `go vet` standalone — a shard that cannot resolve its own imports fails, never an empty pass — and walks the `go list -deps -test` closure. Both lines are plant-falsified.
