---
id: docs.architecture.rules.rule_01
title: Boundary checks are automated in task gates
type: rule
area: architecture
status: active
summary: Boundary checks are automated in task gates: no Eino import outside engines/ (rule 6.6 — an engine is the only code that may import the agent framework); nothing under zh/, shards/ or engines/ impo…
tags: [rules, boundaries]
updated: 2026-12-23
rule_id: "5.1"
legacy_path: docs/ENGINEERING_RULES.md
---
# Boundary checks are automated in task gates

Boundary checks are automated in `task gates`: no Eino import outside
   `engines/` (rule 6.6 — an engine is the only code that may import the
   agent framework); nothing under `zh/`, `shards/` or `engines/` imports
   `daemon/` or `agent-jk/`, and no shard imports an engine
   (constitution rule 3, rule 6.1/6.2/6.6). Every engine is measured
   standalone like a shard: its closure is `zbot/zh`, `zbot/shard/*` and
   itself. **[gate]**
   *Why:* these constitution boundaries were hand-run greps until 10;
   hand-run checks rot. The engine rule is about engines, not one package,
   since 18 an engine is admissible by living under `engines/`,
   not by widening a path list.
