---
id: docs.architecture.rules.rule_02
title: Every package directory carries an AGENTS.md
type: rule
area: architecture
status: active
summary: Every package directory under zh/, shards/, engines/, daemon/ and agent-jk/ carries an AGENTS.md (responsibility, boundaries, key entrypoints).
tags: [rules, boundaries]
updated: 2026-12-23
rule_id: "5.2"
legacy_path: docs/ENGINEERING_RULES.md
---
# Every package directory carries an AGENTS.md

Every package directory under zh/, shards/, engines/, daemon/ and agent-jk/ carries an `AGENTS.md`
   (responsibility, boundaries, key entrypoints). **[gate]** (existence)
   **+[reviewer]** (content quality — responsibility/boundaries/entrypoints
   actually present)
