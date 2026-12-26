---
id: docs.architecture.rules.rule_14
title: One go.mod per unit, tied for development by go.work
type: rule
area: architecture
status: active
summary: zh, each shard, each engine, the daemon and the product each carry their own go.mod; go.work ties them for development.
tags: [boundaries, rules, go]
updated: 2026-12-23
rule_id: "layout.1"
legacy_path: docs/architecture/design/repository-layout.md
---
# One go.mod per unit, tied for development by go.work

zh, each shard, each engine, the daemon and the product each carry their own `go.mod`; `go.work` ties them for development. The window is the one unit outside `go.work` — its Wails dependency graph breaks the workspace's version selection; `go.work` says why.

A unit is tested standalone with `GOWORK=off`, which is what `task test:zh`, `test:shards`, `test:engines` and `test:daemon` do.
