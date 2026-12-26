---
id: docs.development.rules.rule_06
title: Wrap errors with %w and a package prefix
type: rule
area: development
status: active
summary: Wrap errors with %w and a package prefix (fmt.Errorf("pkg: ...: %w", err)) when callers may inspect the cause.
tags: [rules, errors]
updated: 2026-12-23
rule_id: "2.3"
legacy_path: docs/ENGINEERING_RULES.md
---
# Wrap errors with %w and a package prefix

Wrap errors with `%w` and a package prefix (`fmt.Errorf("pkg: ...: %w", err)`)
   when callers may inspect the cause. **[lint]** (`errorlint`) **+[reviewer]**
   (sampling for prefix style).
