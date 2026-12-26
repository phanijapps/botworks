---
id: docs.architecture.rules.rule_13
title: The window is a client
type: rule
area: architecture
status: active
summary: desktop/ — the Wails window — launches the product beside it and reaches the daemon only through the generated client, zbot/daemon/apiclient.
tags: [boundaries, rules, desktop, wails]
updated: 2026-12-23
rule_id: "6.5"
legacy_path: docs/architecture/design/repository-layout.md
---
# The window is a client

`desktop/` — the Wails window — launches the product beside it and reaches the daemon only through the generated client, `zbot/daemon/apiclient`. Its closure is exactly itself and that client; nothing imports it.

Enforced by `task gates` rule 6.5 in both directions: the window's closure names only itself and the generated client, and no package in zh, shards, engines, daemon or agent-jk reaches `zbot/desktop`. Both are plant-falsified.
