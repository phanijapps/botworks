---
id: docs.development.rules.rule_09
title: Every goroutine has a termination owner
type: rule
area: development
status: active
summary: Every launched goroutine has a termination and completion owner (cancel path, done channel, or bounded lifetime).
tags: [rules, concurrency]
updated: 2026-12-23
rule_id: "3.4"
legacy_path: docs/ENGINEERING_RULES.md
---
# Every goroutine has a termination owner

Every launched goroutine has a termination and completion owner (cancel
   path, done channel, or bounded lifetime). **[reviewer]**
   *Why:* the F-24 orphaned-run bug is a goroutine without an owner.
