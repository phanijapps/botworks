---
id: docs.development.rules.rule_08
title: Whoever creates a channel closes it once
type: rule
area: development
status: active
summary: Whoever creates a channel closes it exactly once, in the owner goroutine.
tags: [rules, concurrency]
updated: 2026-12-23
rule_id: "3.3"
legacy_path: docs/ENGINEERING_RULES.md
---
# Whoever creates a channel closes it once

Whoever creates a channel closes it exactly once, in the owner goroutine.
   **[test]** (engine event STREAMS are pinned by `contracttest`
   close-exactly-once on done/error/cancel; other channels are
   **[reviewer]**)
