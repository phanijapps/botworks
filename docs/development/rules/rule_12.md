---
id: docs.development.rules.rule_12
title: Colours are tokens, never literals
type: rule
area: development
status: active
summary: A three-tier token system; components reference semantic roles or component tokens, and a new colour is a new role in the registry, not a value in a component.
tags: [svelte, rules, frontend]
updated: 2026-12-23
rule_id: "development.3"
---
# Colours are tokens, never literals

Colours are a three-tier token system. Primitives (OKLCH ramps) live ONLY in `shared/styles/themes.ts` — the registry; a unit test measures every theme × scheme against WCAG AA (High Contrast 7:1) and `tokens.css` is the static Graphite fallback kept equal to it. Components reference semantic roles (`--ds-color-*`) or component tokens that reference roles; never primitives, never literals — `tests/unit/no-literal-colours.test.ts` fails the suite on one. A new colour is a new ROLE in the registry, not a value in a component.

Enforced by the literal-colour and theme-independence unit guards. Source: the UI constitution, "FSD Import Rules".
