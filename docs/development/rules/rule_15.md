---
id: docs.development.rules.rule_15
title: The look and the layout are app-owned
type: rule
area: development
status: active
summary: appearance.svelte.ts and layout.svelte.ts own theme and layout; measure the viewport, never write a measured width back into a preference.
tags: [svelte, rules, frontend]
updated: 2026-12-23
rule_id: "development.6"
---
# The look and the layout are app-owned

The look is app-owned: `app/appearance.svelte.ts` (theme + scheme) writes the registry onto `<html>`; Settings → Appearance is a feature that receives the store's fields as props (features never import app). The shell layout is app-owned: `app/layout.svelte.ts` derives every effective width through `app/layout-rules.ts` (pure TS, unit-tested). Measure the viewport, never write a measured width back into a preference; `shared/ui/SplitHandle.svelte` knows nothing about the store (props + callbacks).

Enforced by the layout unit tests (`tests/unit`) and the reviewer. Source: the UI constitution, "FSD Import Rules".
