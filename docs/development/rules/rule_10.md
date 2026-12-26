---
id: docs.development.rules.rule_10
title: Svelte 5 runes only
type: rule
area: development
status: active
summary: Components use $state, $derived, $effect and $props — never Svelte 4 reactive syntax; the SSE Timeline Tree store in particular, so fast streams render without jank.
tags: [svelte, rules]
updated: 2026-12-23
rule_id: "development.1"
---
# Svelte 5 runes only

Use `$state`, `$derived`, `$effect`, `$props`. **Never** legacy Svelte 4 reactive syntax (`$:` statements, `export let`). The SSE Timeline Tree store in particular must be runes-based so 100+ tokens/sec streams render without jank.

Enforced by `svelte-check` (in `task check:frontend`) and the reviewer. Source: the UI constitution, "Svelte 5 Runes Only".
