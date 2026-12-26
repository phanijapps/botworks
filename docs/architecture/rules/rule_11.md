---
id: docs.architecture.rules.rule_11
title: Nothing below the product reaches it
type: rule
area: architecture
status: active
summary: A product (agent-jk/) composes: it may import zh, shards, engines and the daemon — and nothing imports it.
tags: [boundaries, rules]
updated: 2026-12-23
rule_id: "6.3"
legacy_path: docs/architecture/design/repository-layout.md
---
# Nothing below the product reaches it

A product (`agent-jk/`) composes: it may import zh, shards, engines and the daemon — and nothing imports it. `task gates` rule 6.3 checks both directions: no package in zh, shards or daemon reaches `zbot/agent-jk`, and the product's own closure names only zh, shards, engines, the daemon and itself. Both are plant-falsified.
