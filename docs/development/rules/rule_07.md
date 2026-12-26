---
id: docs.development.rules.rule_07
title: Shared mutable state has one owner
type: rule
area: development
status: active
summary: Shared mutable state (maps, counters) has one named owner and mechanism (mutex or atomics) declared at the field; no lock is held across external I/O or callbacks.
tags: [rules, concurrency]
updated: 2026-12-23
rule_id: "3.2"
legacy_path: docs/ENGINEERING_RULES.md
---
# Shared mutable state has one owner

Shared mutable state (maps, counters) has one named owner and mechanism
   (mutex or atomics) declared at the field; no lock is held across external
   I/O or callbacks. **[reviewer]** (every new shared field) **+[test]** (the
   `contracttest` suite exercises concurrency under `-race` for engine seams)
   *Why:* names and comments do not establish atomicity — `atomicAdd` proved it.
